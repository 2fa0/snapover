package sync

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/2fa0/snapover/internal/clip"
	"github.com/2fa0/snapover/internal/filetransfer"
	"github.com/2fa0/snapover/internal/identity"
	"github.com/2fa0/snapover/internal/wire"
	"github.com/oklog/ulid/v2"
	"github.com/zeebo/blake3"
)

const (
	pingEvery     = 15 * time.Second
	readLimit     = 45 * time.Second
	queueSize     = 8
	queueBytes    = clip.MaxImageBytes
	clipboardWait = 60 * time.Second
)

// imageAssembleWait is independent of connection heartbeats.
var imageAssembleWait = 30 * time.Second

// Session is one live peer connection after Hello has been accepted.
type Session struct {
	conn              *tls.Conn
	ctx               context.Context
	cancel            context.CancelFunc
	clipboardVersion  atomic.Uint64
	fileActive        atomic.Bool
	clipboardSequence func() (uint64, error)
	peerID            string
	sessionID         string
	weDialed          bool
	log               *slog.Logger
	onItem            func(clip.Item) error
	out               chan queuedItem

	mu                       sync.Mutex
	writeMu                  sync.Mutex
	writeCond                *sync.Cond
	writeBusy                bool
	ctrlWaiting              int
	closed                   bool
	queuedBytes              int
	lastRecv                 time.Time
	done                     chan struct{}
	once                     sync.Once
	fileSupported            bool
	fileResumeSupported      bool
	folderSupported          bool
	fileCancelID             atomic.Pointer[string]
	resumeFiles              *resumeFiles
	resumePeer               string
	fileClipboardSupported   bool
	fileCache                *filetransfer.ClipboardCache
	captureFileClipboard     func(uint64, uint64) (func(clip.Item) error, []string, error)
	fileClipboardCheck       func(queuedItem) error
	fileClipboardJobs        chan queuedItem
	receiveDir               func() string
	fileLimit                func() int64
	onFile                   func(Notice)
	fileSendMu               sync.Mutex
	fileResultMu             sync.Mutex
	fileSendID               string
	fileResults              chan wire.FileResult
	responses                chan response
	clipboardResultSupported bool
	clipboardSendMu          sync.Mutex
	clipboardResultMu        sync.Mutex
	clipboardSendID          string
	clipboardResults         chan wire.Ack
	onClipboardResult        func(wire.Ack)
	clipboardPending         map[string]time.Time
	clipboardWake            chan struct{}
	admit                    func(queuedItem) (bool, string)
	inbound                  chan inboundJob
	inboundBytes             int
	fileFrames               chan fileFrame
	fileFrameBytes           int
}

type inboundJob struct {
	n   int
	run func()
}

type queuedItem struct {
	clip.Item
	id        string
	automatic bool
	explicit  bool
}

type response struct {
	typ  byte
	body any
}

func newSession(conn *tls.Conn, peerID string, weDialed bool, log *slog.Logger, onItem func(clip.Item) error) *Session {
	ctx, cancel := context.WithCancel(context.Background())
	return &Session{
		ctx: ctx, cancel: cancel,
		conn:              conn,
		peerID:            peerID,
		sessionID:         ulid.Make().String(),
		clipboardWake:     make(chan struct{}, 1),
		weDialed:          weDialed,
		log:               log,
		onItem:            onItem,
		out:               make(chan queuedItem, queueSize),
		fileClipboardJobs: make(chan queuedItem, 1),
		inbound:           make(chan inboundJob, queueSize),
		fileFrames:        make(chan fileFrame, fileQueueSize),
		responses:         make(chan response, 64),
		lastRecv:          time.Now(),
		done:              make(chan struct{}),
	}
}

func queuedSize(item clip.Item) int {
	return len(item.PNG) + len(item.Text) + filePathsSize(item.Files)
}

func (s *Session) enqueue(item clip.Item) bool {
	return s.enqueueCopy(item, "", true)
}

func (s *Session) enqueueID(item clip.Item, id string) bool {
	return s.enqueueClipboard(item, id, false, true)
}

func (s *Session) enqueueCopy(item clip.Item, id string, automatic bool) bool {
	return s.enqueueClipboard(item, id, automatic, false)
}

func (s *Session) enqueueClipboard(item clip.Item, id string, automatic, explicit bool) bool {
	// The peer needs the original bytes, not our local thumbnail.
	item.Thumbnail = nil
	item.Preview = nil
	item.ReleaseDecoded()
	s.mu.Lock()
	defer s.mu.Unlock()
	n := queuedSize(item)
	if s.closed || n > queueBytes-s.queuedBytes {
		return false
	}
	automatic = automatic && s.clipboardResultSupported && item.Kind != clip.KindFiles
	if automatic {
		if len(s.clipboardPending) >= queueSize+1 {
			return false
		}
		if id == "" {
			id = ulid.Make().String()
		}
	}
	select {
	case s.out <- queuedItem{Item: item, id: id, automatic: automatic, explicit: explicit}:
		s.queuedBytes += n
		if automatic {
			if s.clipboardPending == nil {
				s.clipboardPending = make(map[string]time.Time)
			}
			s.clipboardPending[id] = time.Now().Add(clipboardWait)
			s.wakeClipboard()
		}
		return true
	default:
		return false
	}
}

// cancelUnsentClipboard drops clipboard payloads that have not been written
// yet. keepExplicit leaves a copy-and-sync item queued. Already transmitted
// bytes cannot be recalled.
func (s *Session) cancelUnsentClipboard(keepExplicit bool, reason string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	var dropped, kept []queuedItem
	for {
		select {
		case item := <-s.out:
			s.queuedBytes -= queuedSize(item.Item)
			if keepExplicit && item.explicit {
				kept = append(kept, item)
				continue
			}
			delete(s.clipboardPending, item.id)
			dropped = append(dropped, item)
		default:
			for _, item := range kept {
				s.queuedBytes += queuedSize(item.Item)
				select {
				case s.out <- item:
				default:
					s.queuedBytes -= queuedSize(item.Item)
					delete(s.clipboardPending, item.id)
					dropped = append(dropped, item)
				}
			}
			s.mu.Unlock()
			for _, item := range dropped {
				s.reportClipboardCancel(item, reason)
			}
			return
		}
	}
}

func (s *Session) admitClipboard(item queuedItem) (bool, string) {
	s.mu.Lock()
	fn := s.admit
	s.mu.Unlock()
	if fn == nil {
		return true, ""
	}
	return fn(item)
}

func (s *Session) reportClipboardCancel(item queuedItem, reason string) {
	if item.id == "" {
		return
	}
	result := wire.Ack{ItemID: item.id, State: "error", Message: reason}
	s.deliverClipboardResult(result)
	if s.onClipboardResult != nil {
		s.onClipboardResult(result)
	}
}

func (s *Session) forgetClipboardPending(id string) {
	if id == "" {
		return
	}
	s.mu.Lock()
	delete(s.clipboardPending, id)
	s.mu.Unlock()
	s.wakeClipboard()
}

func (s *Session) releaseQueued(item queuedItem) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.queuedBytes -= queuedSize(item.Item)
	return true
}

func (s *Session) Close() {
	s.once.Do(func() {
		s.mu.Lock()
		s.closed = true
		if s.cancel != nil {
			s.cancel()
		}
		for len(s.fileClipboardJobs) > 0 {
			select {
			case <-s.fileClipboardJobs:
			default:
			}
		}
		// Drop queued payloads immediately, even if an active write is blocked.
		for len(s.out) > 0 {
			select {
			case <-s.out:
			default:
			}
		}
		s.queuedBytes = 0
		for len(s.fileFrames) > 0 {
			select {
			case <-s.fileFrames:
			default:
			}
		}
		s.fileFrameBytes = 0
		s.mu.Unlock()
		close(s.done)
		// Session shutdown also runs while the engine lock is held. Close the
		// transport directly so TLS close-notify cannot wait on an idle peer.
		_ = s.conn.NetConn().Close()
	})
}

func (s *Session) run() {
	var wg sync.WaitGroup
	wg.Add(6)
	go func() {
		defer wg.Done()
		s.readLoop()
	}()
	go func() {
		defer wg.Done()
		s.processLoop()
	}()
	go func() {
		defer wg.Done()
		s.fileLoop()
	}()
	go func() {
		defer wg.Done()
		s.writeLoop()
	}()
	go func() {
		defer wg.Done()
		s.watchClipboard()
	}()
	go func() { defer wg.Done(); s.fileClipboardLoop() }()
	wg.Wait()
}

func (s *Session) readLoop() {
	defer s.Close()
	var asm *assembler
	defer func() {
		if asm != nil {
			asm.stop()
		}
	}()
	for {
		typ, payload, err := wire.ReadFrame(s.conn)
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrClosedPipe) {
				s.log.Debug("读连接结束", "peer", s.peerID, "err", err)
			}
			return
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return
		}
		s.lastRecv = time.Now()
		s.mu.Unlock()
		switch typ {
		case wire.TypeFileBegin, wire.TypeFileChunk, wire.TypeFileEnd, wire.TypeFileCancel,
			wire.TypeFolderBegin, wire.TypeFolderEntry, wire.TypeFolderChunk, wire.TypeFolderEnd:
			if !s.queueFileFrame(typ, payload) {
				s.log.Warn("文件接收队列超出限制，关闭连接", "peer", s.peerID)
				return
			}
		case wire.TypeFileResult:
			var result wire.FileResult
			if wire.Unmarshal(payload, &result) == nil {
				s.fileResultMu.Lock()
				if result.ItemID == s.fileSendID && s.fileResults != nil {
					select {
					case s.fileResults <- result:
					default:
					}
				}
				s.fileResultMu.Unlock()
			}
		case wire.TypePing:
			s.respond(wire.TypePong, nil)
		case wire.TypePong:
		case wire.TypeAck:
			var result wire.Ack
			if wire.Unmarshal(payload, &result) == nil {
				s.completeClipboard(result)
				s.deliverClipboardResult(result)
			}
		case wire.TypeError:
			var msg wire.Error
			_ = wire.Unmarshal(payload, &msg)
			s.log.Warn("对端报错", "peer", s.peerID, "msg", msg.Msg)
			return
		case wire.TypeText:
			id, item, err := textFromWire(payload)
			if err != nil {
				s.log.Warn("丢弃文本", "err", err)
				continue
			}
			s.clipboardVersion.Add(1)
			if !s.queueInbound(len(item.Text), func() { s.deliverItem(id, item) }) {
				s.respond(wire.TypeAck, wire.Ack{ItemID: id, State: "error", Message: "处理队列已满"})
			}
		case wire.TypeImageBegin:
			var begin wire.ImageBegin
			if err := wire.Unmarshal(payload, &begin); err != nil {
				s.log.Warn("图片头无效", "err", err)
				continue
			}
			nextAsm, err := newAssembler(begin)
			if err != nil {
				s.log.Warn("图片头超出限制", "err", err)
				continue
			}
			s.clipboardVersion.Add(1)
			if asm != nil {
				asm.stop()
			}
			asm = nextAsm
			itemID := begin.ItemID
			asm.arm(func() {
				s.log.Warn("图片组装超时", "item", itemID)
				s.respond(wire.TypeAck, wire.Ack{ItemID: itemID, State: "error", Message: "图片接收超时"})
			})
		case wire.TypeImageChunk:
			if asm == nil || asm.failedNow() {
				asm.stop()
				asm = nil
				continue
			}
			var chunk wire.ImageChunk
			if err := wire.Unmarshal(payload, &chunk); err != nil {
				asm.stop()
				asm = nil
				continue
			}
			if err := asm.add(chunk); err != nil {
				s.log.Warn("图片分片无效", "err", err)
				asm.stop()
				asm = nil
			}
		case wire.TypeImageEnd:
			if asm == nil || asm.failedNow() {
				asm.stop()
				asm = nil
				continue
			}
			var end wire.ImageEnd
			if err := wire.Unmarshal(payload, &end); err != nil || end.ItemID != asm.begin.ItemID {
				asm.stop()
				asm = nil
				continue
			}
			asm.stop()
			pending := asm
			asm = nil
			id := end.ItemID
			n := pending.buffered()
			if !s.queueInbound(n, func() {
				item, err := pending.finish()
				if err != nil {
					s.log.Warn("丢弃图片", "err", err)
					s.respond(wire.TypeAck, wire.Ack{ItemID: id, State: "error", Message: err.Error()})
					return
				}
				s.deliverItem(id, item)
			}) {
				s.respond(wire.TypeAck, wire.Ack{ItemID: id, State: "error", Message: "处理队列已满"})
			}
		default:
			s.log.Debug("忽略未知帧", "type", typ)
		}
	}
}

func (s *Session) processLoop() {
	for {
		select {
		case <-s.done:
			s.drainInbound()
			return
		case job := <-s.inbound:
			if job.run != nil {
				job.run()
			}
			s.releaseInbound(job.n)
		}
	}
}

func (s *Session) queueInbound(n int, fn func()) bool {
	if s == nil || s.inbound == nil {
		fn()
		return true
	}
	if n < 0 {
		n = 0
	}
	s.mu.Lock()
	if s.closed || n > queueBytes-s.inboundBytes {
		s.mu.Unlock()
		return false
	}
	s.inboundBytes += n
	s.mu.Unlock()
	select {
	case s.inbound <- inboundJob{n: n, run: fn}:
		return true
	default:
		s.releaseInbound(n)
		return false
	}
}

func (s *Session) releaseInbound(n int) {
	s.mu.Lock()
	s.inboundBytes -= n
	if s.inboundBytes < 0 {
		s.inboundBytes = 0
	}
	s.mu.Unlock()
}

func (s *Session) drainInbound() {
	for {
		select {
		case <-s.inbound:
		default:
			return
		}
	}
}

func (s *Session) writeLoop() {
	defer s.Close()
	tick := time.NewTicker(pingEvery)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case r := <-s.responses:
			if err := s.write(r.typ, r.body); err != nil {
				return
			}
		case item := <-s.out:
			if !s.releaseQueued(item) {
				return
			}
			if ok, msg := s.admitClipboard(item); !ok {
				s.forgetClipboardPending(item.id)
				s.reportClipboardCancel(item, msg)
				continue
			}
			if !s.clipboardSendable(item, time.Now()) {
				continue
			}
			if item.Kind == clip.KindFiles {
				s.queueFileClipboard(item)
				continue
			}
			if err := s.sendItem(item.Item, item.id); err != nil {
				s.log.Warn("发送失败", "err", err)
				return
			}
		case <-tick.C:
			s.mu.Lock()
			idle := time.Since(s.lastRecv)
			s.mu.Unlock()
			if idle > readLimit {
				s.log.Warn("对端超时", "peer", s.peerID, "idle", idle.Round(time.Second))
				return
			}
			if err := s.write(wire.TypePing, nil); err != nil {
				return
			}
		}
	}
}

// Readers must keep consuming frames while the other side writes. Queue
// replies so simultaneous transfers cannot stall both read loops on writes.
func (s *Session) respond(typ byte, body any) {
	select {
	case s.responses <- response{typ: typ, body: body}:
	case <-s.done:
	default:
		s.Close()
	}
}

func (s *Session) deliverItem(id string, item clip.Item) {
	result := wire.Ack{ItemID: id, State: "complete"}
	if err := s.onItem(item); err != nil {
		result.State, result.Message = "error", err.Error()
		if errors.Is(err, errHistoryOnly) {
			result.State = "history"
		}
	}
	s.respond(wire.TypeAck, result)
}

func (s *Session) sendItem(item clip.Item, id string) error {
	now := time.Now().UnixMilli()
	if id == "" {
		id = ulid.Make().String()
	}
	switch item.Kind {
	case clip.KindText:
		return s.write(wire.TypeText, wire.Text{
			ItemID:    id,
			Hash:      item.Hash[:],
			Text:      item.Text,
			CreatedAt: now,
			SourceApp: clip.CleanSource(item.SourceApp),
		})
	case clip.KindImage:
		chunks := split(item.PNG, wire.ChunkSize)
		if err := s.write(wire.TypeImageBegin, wire.ImageBegin{
			ItemID:    id,
			Hash:      item.Hash[:],
			Width:     uint32(item.Width),
			Height:    uint32(item.Height),
			TotalSize: uint64(len(item.PNG)),
			Chunks:    uint32(len(chunks)),
			CreatedAt: now,
			SourceApp: clip.CleanSource(item.SourceApp),
		}); err != nil {
			return err
		}
		for i, part := range chunks {
			if err := s.drainResponses(); err != nil {
				return err
			}
			if err := s.write(wire.TypeImageChunk, wire.ImageChunk{
				ItemID: id,
				Index:  uint32(i),
				Data:   part,
			}); err != nil {
				return err
			}
		}
		return s.write(wire.TypeImageEnd, wire.ImageEnd{ItemID: id})
	default:
		return nil
	}
}

func (s *Session) drainResponses() error {
	for {
		select {
		case r := <-s.responses:
			if err := s.write(r.typ, r.body); err != nil {
				return err
			}
		default:
			return nil
		}
	}
}

func isBulkFrame(typ byte) bool {
	return typ == wire.TypeFileChunk || typ == wire.TypeFolderChunk || typ == wire.TypeImageChunk
}

func (s *Session) acquireWrite(typ byte) func() {
	bulk := isBulkFrame(typ)
	s.writeMu.Lock()
	if s.writeCond == nil {
		s.writeCond = sync.NewCond(&s.writeMu)
	}
	if !bulk {
		s.ctrlWaiting++
	}
	for s.writeBusy || (bulk && s.ctrlWaiting > 0) {
		s.writeCond.Wait()
	}
	if !bulk {
		s.ctrlWaiting--
	}
	s.writeBusy = true
	s.writeMu.Unlock()
	return func() {
		s.writeMu.Lock()
		s.writeBusy = false
		s.writeCond.Broadcast()
		s.writeMu.Unlock()
	}
}

func (s *Session) write(typ byte, v any) error {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return io.ErrClosedPipe
	}
	// Do not hold s.mu across the write. Close must be able to close the
	// connection while a write is blocked, or the two goroutines deadlock.
	// Control frames (ping/pong/ack/file results/cancel/text) cut ahead of
	// queued bulk chunks so large transfers do not cause head-of-line stalls.
	release := s.acquireWrite(typ)
	defer release()
	s.mu.Lock()
	closed = s.closed
	s.mu.Unlock()
	if closed {
		return io.ErrClosedPipe
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	return wire.WriteMsg(s.conn, typ, v)
}

type assembler struct {
	mu       sync.Mutex
	begin    wire.ImageBegin
	data     []byte
	chunks   uint32
	deadline time.Time
	timer    *time.Timer
	failed   bool
	onExpire func()
}

func (a *assembler) arm(onExpire func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.onExpire = onExpire
	a.deadline = time.Now().Add(imageAssembleWait)
	a.timer = time.AfterFunc(imageAssembleWait, a.expire)
}

func (a *assembler) expire() {
	a.mu.Lock()
	if a.timer == nil {
		a.mu.Unlock()
		return
	}
	if time.Now().Before(a.deadline) {
		wait := time.Until(a.deadline)
		a.timer = time.AfterFunc(wait, a.expire)
		a.mu.Unlock()
		return
	}
	a.data = nil
	a.failed = true
	fn := a.onExpire
	a.onExpire = nil
	a.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (a *assembler) stop() {
	if a == nil {
		return
	}
	a.mu.Lock()
	timer := a.timer
	a.timer = nil
	a.onExpire = nil
	a.mu.Unlock()
	if timer != nil {
		timer.Stop()
	}
}

func (a *assembler) failedNow() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.failed
}

func (a *assembler) buffered() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.data)
}

func newAssembler(begin wire.ImageBegin) (*assembler, error) {
	if begin.TotalSize == 0 || begin.TotalSize > clip.MaxImageBytes ||
		begin.Chunks != uint32((begin.TotalSize+wire.ChunkSize-1)/wire.ChunkSize) || len(begin.Hash) != 32 {
		return nil, errors.New("无效的图片大小、分片数量或哈希")
	}
	return &assembler{begin: begin, deadline: time.Now().Add(imageAssembleWait)}, nil
}

func (a *assembler) add(chunk wire.ImageChunk) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.failed {
		return errors.New("图片接收超时")
	}
	if chunk.ItemID != a.begin.ItemID || chunk.Index != a.chunks || a.chunks >= a.begin.Chunks {
		return errors.New("图片分片顺序错误")
	}
	if len(chunk.Data) == 0 || len(chunk.Data) > wire.ChunkSize || uint64(len(a.data)+len(chunk.Data)) > a.begin.TotalSize {
		return errors.New("图片分片大小超出限制")
	}
	if a.data == nil {
		// A header alone must not reserve a full-size image buffer.
		a.data = make([]byte, 0, int(a.begin.TotalSize))
	}
	a.data = append(a.data, chunk.Data...)
	a.chunks++
	a.deadline = time.Now().Add(imageAssembleWait)
	return nil
}

func (a *assembler) finish() (clip.Item, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.failed {
		return clip.Item{}, errors.New("图片接收超时")
	}
	if a.chunks != a.begin.Chunks {
		return clip.Item{}, fmt.Errorf("分片数量 %d，期望 %d", a.chunks, a.begin.Chunks)
	}
	if uint64(len(a.data)) != a.begin.TotalSize {
		return clip.Item{}, fmt.Errorf("图片大小 %d，期望 %d", len(a.data), a.begin.TotalSize)
	}
	item, err := clip.FromPNG(a.data)
	if err != nil {
		return clip.Item{}, err
	}
	if !bytes.Equal(item.Hash[:], a.begin.Hash) {
		return clip.Item{}, errors.New("图片哈希不一致")
	}
	item.SourceApp = clip.CleanSource(a.begin.SourceApp)
	return item, nil
}

func textFromWire(payload []byte) (string, clip.Item, error) {
	var msg wire.Text
	if err := wire.Unmarshal(payload, &msg); err != nil {
		return "", clip.Item{}, err
	}
	if msg.Text == "" {
		return "", clip.Item{}, errors.New("空文本")
	}
	if err := clip.CheckTextSize(msg.Text, clip.MaxTextBytes); err != nil {
		return "", clip.Item{}, err
	}
	// Protocol v1 hashes the transmitted bytes. Verify before using the
	// normalized hash so older peers can still send CRLF text.
	h := blake3.New()
	_, _ = h.WriteString(msg.Text)
	var wireHash [32]byte
	h.Sum(wireHash[:0])
	if len(msg.Hash) != 32 || !bytes.Equal(wireHash[:], msg.Hash) {
		return "", clip.Item{}, errors.New("文本哈希不一致")
	}
	var item clip.Item
	if !strings.ContainsRune(msg.Text, '\r') {
		item = clip.Item{
			Kind:      clip.KindText,
			Text:      msg.Text,
			Hash:      wireHash,
			Size:      len(msg.Text),
			SourceApp: clip.CleanSource(msg.SourceApp),
		}
	} else {
		var err error
		item, err = clip.FromText(msg.Text)
		if err != nil {
			return "", clip.Item{}, err
		}
		item.SourceApp = clip.CleanSource(msg.SourceApp)
	}
	return msg.ItemID, item, nil
}

func split(b []byte, n int) [][]byte {
	if n <= 0 {
		n = wire.ChunkSize
	}
	if len(b) == 0 {
		return [][]byte{{}}
	}
	var out [][]byte
	for len(b) > 0 {
		end := n
		if end > len(b) {
			end = len(b)
		}
		out = append(out, b[:end])
		b = b[end:]
	}
	return out
}

func peerCert(conn *tls.Conn) (*identityResult, error) {
	state := conn.ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return nil, errors.New("对端没有证书")
	}
	leaf := state.PeerCertificates[0]
	id, err := identity.DeviceID(leaf)
	if err != nil {
		return nil, err
	}
	return &identityResult{id: id, fp: identity.Fingerprint(leaf)}, nil
}

type identityResult struct {
	id string
	fp string
}
