package localsend

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/2fa0/snapover/internal/filetransfer"
)

const (
	maxJSONBodyBytes   = 4 << 20
	maxPrepareFiles    = 1000
	pinFailLimit       = 5
	pinFailGlobalLimit = 30
	pinFailWindow      = time.Minute
	maxPINFailureIPs   = 256
)

type sessionFile struct {
	meta       FileMetadata
	token      string
	inProgress bool
	done       bool
}

type uploadSession struct {
	mu         sync.Mutex
	id         string
	senderIP   string
	senderName string
	files      map[string]*sessionFile
	savedCount int
	receiveDir string
	lastActive time.Time
	ctx        context.Context
	cancel     context.CancelFunc
}

func (s *Service) startServer(ctx context.Context, preferredPort int) error {
	if preferredPort <= 0 || preferredPort > 65535 {
		preferredPort = DefaultPort
	}
	var ln net.Listener
	var err error
	actualPort := preferredPort
	for offset := 0; offset <= maxPortFallback; offset++ {
		candidate := preferredPort + offset
		if candidate > 65535 {
			break
		}
		ln, err = net.Listen("tcp4", fmt.Sprintf(":%d", candidate))
		if err == nil {
			actualPort = candidate
			break
		}
	}
	if ln == nil {
		return fmt.Errorf("无法监听 LocalSend 端口（从 %d 起尝试均失败）：%w", preferredPort, err)
	}

	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{s.cert},
		MinVersion:   tls.VersionTLS12,
		ClientAuth:   tls.NoClientCert,
	}
	filtered := physicalListener{Listener: ln, allowLoopback: s.disableMulticast}
	tlsLn := tls.NewListener(filtered, tlsCfg)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/localsend/v2/info", s.handleInfo)
	mux.HandleFunc("POST /api/localsend/v2/register", s.handleRegister)
	mux.HandleFunc("POST /api/localsend/v2/prepare-upload", s.handlePrepareUpload)
	mux.HandleFunc("POST /api/localsend/v2/upload", s.handleUpload)
	mux.HandleFunc("POST /api/localsend/v2/cancel", s.handleCancel)

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       30 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	s.mu.Lock()
	s.actualPort = actualPort
	s.server = srv
	s.listener = tlsLn
	s.mu.Unlock()

	return nil
}

func (s *Service) handleInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.SelfInfo())
}

func (s *Service) handleRegister(w http.ResponseWriter, r *http.Request) {
	var info DeviceInfo
	if err := decodeJSON(w, r, &info); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	ip := remoteIP(r.RemoteAddr)
	if info.Fingerprint != "" && info.Fingerprint != s.fingerprint && ip != "" {
		if info.Port <= 0 {
			info.Port = DefaultPort
		}
		if info.Protocol == "" {
			info.Protocol = "https"
		}
		s.upsertPeer(r.Context(), Peer{
			Info:     info,
			IP:       ip,
			LastSeen: time.Now(),
		})
	}
	writeJSON(w, http.StatusOK, s.SelfInfo())
}

func (s *Service) handlePrepareUpload(w http.ResponseWriter, r *http.Request) {
	cfg := s.configSnapshot()
	senderIP := remoteIP(r.RemoteAddr)

	if cfg.RequirePIN || cfg.PIN != "" {
		now := time.Now()
		if !s.checkPINAllowed(senderIP, now) {
			http.Error(w, "too many attempts", http.StatusTooManyRequests)
			return
		}
		gotPin := r.URL.Query().Get("pin")
		if cfg.PIN == "" || subtle.ConstantTimeCompare([]byte(gotPin), []byte(cfg.PIN)) != 1 {
			s.recordPINFailure(senderIP, now)
			http.Error(w, "invalid pin", http.StatusUnauthorized)
			return
		}
		s.clearPINFailure(senderIP)
	}

	var req PrepareUploadRequest
	if err := decodeJSON(w, r, &req); err != nil || len(req.Files) == 0 || len(req.Files) > maxPrepareFiles {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}

	files := make([]FileMetadata, 0, len(req.Files))
	var totalSize int64
	for id, fm := range req.Files {
		if fm.ID == "" {
			fm.ID = id
		}
		if id == "" || fm.ID != id || fm.Size < 0 || fm.Size > math.MaxInt64-totalSize {
			http.Error(w, "invalid file metadata", http.StatusBadRequest)
			return
		}
		if cfg.MaxFileSize > 0 && fm.Size > cfg.MaxFileSize {
			http.Error(w, "file too large", http.StatusRequestEntityTooLarge)
			return
		}
		totalSize += fm.Size
		files = append(files, fm)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].FileName < files[j].FileName })

	isText, textContent := isTextOnlyRequest(files)
	if isText && !cfg.AllowText {
		http.Error(w, "text transfer disabled", http.StatusForbidden)
		return
	}

	sessionID := randomHex(16)
	senderName := strings.TrimSpace(req.Info.Alias)
	if senderName == "" {
		senderName = senderIP
	}

	incoming := &IncomingRequest{
		SessionID:   sessionID,
		Sender:      req.Info,
		RemoteIP:    senderIP,
		Files:       files,
		TotalSize:   totalSize,
		IsTextOnly:  isText,
		TextContent: textContent,
		decisionCh:  make(chan IncomingDecision, 1),
	}

	incoming.ctx = r.Context()
	s.sessionMu.Lock()
	if r.Context().Err() != nil || s.activeSession != nil || s.pendingConfirm != nil {
		s.sessionMu.Unlock()
		http.Error(w, "blocked by another session", http.StatusConflict)
		return
	}
	s.pendingConfirm = incoming
	s.sessionMu.Unlock()
	defer func() {
		s.sessionMu.Lock()
		if s.pendingConfirm == incoming {
			s.pendingConfirm = nil
		}
		s.sessionMu.Unlock()
	}()

	decision := DecisionReject
	if s.onIncoming != nil {
		s.onIncoming(incoming)
		timer := time.NewTimer(confirmTimeout)
		defer timer.Stop()
		select {
		case decision = <-incoming.decisionCh:
		case <-r.Context().Done():
			s.emitTransfer(TransferEvent{
				SessionID:  sessionID,
				SenderName: senderName,
				State:      "cancelled",
				Message:    "对方已取消发送",
			})
			return
		case <-timer.C:
			s.emitTransfer(TransferEvent{
				SessionID:  sessionID,
				SenderName: senderName,
				State:      "cancelled",
				Message:    "接收确认已超时",
			})
			http.Error(w, "timeout", http.StatusForbidden)
			return
		}
	}

	if decision == DecisionReject {
		http.Error(w, "rejected", http.StatusForbidden)
		return
	}

	if r.Context().Err() != nil {
		return
	}
	if isText {
		if !s.configSnapshot().AllowText {
			http.Error(w, "text transfer disabled", http.StatusForbidden)
			return
		}
		event := TransferEvent{
			SessionID: sessionID, SenderName: senderName, State: "complete",
			IsText: true, Text: textContent, CopyText: decision == DecisionAcceptCopy,
		}
		if s.onText == nil {
			http.Error(w, "text receiver unavailable", http.StatusInternalServerError)
			return
		}
		if err := s.onText(r.Context(), event); err != nil {
			event.State, event.Message = "error", err.Error()
			event.Text = ""
			s.emitTransfer(event)
			http.Error(w, "text delivery failed", http.StatusInternalServerError)
			return
		}
		event.Text = ""
		s.emitTransfer(event)
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// The client closes the prepare request before starting uploads.
	s.mu.RLock()
	serviceCtx := s.ctx
	s.mu.RUnlock()
	sessCtx, cancel := context.WithCancel(serviceCtx)

	sessFiles := make(map[string]*sessionFile, len(files))
	tokens := make(map[string]string, len(files))
	for _, fm := range files {
		tok := randomHex(16)
		sessFiles[fm.ID] = &sessionFile{
			meta:  fm,
			token: tok,
		}
		tokens[fm.ID] = tok
	}
	sess := &uploadSession{
		id:         sessionID,
		senderIP:   senderIP,
		senderName: senderName,
		files:      sessFiles,
		receiveDir: s.configSnapshot().ReceiveDir,
		lastActive: time.Now(),
		ctx:        sessCtx,
		cancel:     cancel,
	}

	s.sessionMu.Lock()
	if r.Context().Err() != nil || s.pendingConfirm != incoming {
		s.sessionMu.Unlock()
		cancel()
		return
	}
	s.pendingConfirm = nil
	s.activeSession = sess
	s.sessionMu.Unlock()
	go s.expireSession(sess, uploadIdleTimeout)

	writeJSON(w, http.StatusOK, PrepareUploadResponse{
		SessionID: sessionID,
		Files:     tokens,
	})
}

func (s *Service) handleUpload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sessionID := q.Get("sessionId")
	fileID := q.Get("fileId")
	token := q.Get("token")
	if sessionID == "" || fileID == "" || token == "" {
		http.Error(w, "missing parameters", http.StatusBadRequest)
		return
	}

	s.sessionMu.Lock()
	sess := s.activeSession
	s.sessionMu.Unlock()
	if sess == nil || sess.id != sessionID {
		http.Error(w, "invalid session", http.StatusForbidden)
		return
	}
	if remoteIP(r.RemoteAddr) != sess.senderIP {
		http.Error(w, "invalid ip", http.StatusForbidden)
		return
	}

	sess.mu.Lock()
	sf, ok := sess.files[fileID]
	if !ok || subtle.ConstantTimeCompare([]byte(sf.token), []byte(token)) != 1 || sf.inProgress || sf.done {
		sess.mu.Unlock()
		http.Error(w, "invalid token", http.StatusForbidden)
		return
	}
	meta := sf.meta
	if maxSize := s.configSnapshot().MaxFileSize; maxSize > 0 && meta.Size > maxSize {
		sess.mu.Unlock()
		s.finishSession(sess.id)
		http.Error(w, "file too large", http.StatusRequestEntityTooLarge)
		return
	}
	sf.inProgress = true
	sess.lastActive = time.Now()
	fileCount := len(sess.files)
	sess.mu.Unlock()

	uploadCtx, cancel := context.WithCancel(sess.ctx)
	defer cancel()
	stopRequest := context.AfterFunc(r.Context(), cancel)
	defer stopRequest()

	// LocalSend paths can include a subfolder. Snapover saves the leaf name.
	leafName := filepath.Base(strings.ReplaceAll(meta.FileName, "\\", "/"))
	rc := http.NewResponseController(w)
	if err := rc.SetReadDeadline(time.Now().Add(uploadIdleTimeout)); err != nil {
		s.finishSession(sess.id)
		http.Error(w, "upload unavailable", http.StatusInternalServerError)
		return
	}
	var deadlineMu sync.Mutex
	readStopped := make(chan struct{})
	stopRead := context.AfterFunc(uploadCtx, func() {
		deadlineMu.Lock()
		_ = rc.SetReadDeadline(time.Now())
		deadlineMu.Unlock()
		close(readStopped)
	})
	defer func() {
		// Keep the deadline on canceled connections so a late upload cannot delay cleanup.
		if !stopRead() {
			<-readStopped
		} else if uploadCtx.Err() == nil {
			_ = rc.SetReadDeadline(time.Time{})
		}
	}()
	savedPath, err := filetransfer.SaveStream(uploadCtx, sess.receiveDir, leafName, meta.Size, r.Body, meta.SHA256, func(_, _ int64) {
		sess.mu.Lock()
		sess.lastActive = time.Now()
		sess.mu.Unlock()
		deadlineMu.Lock()
		if uploadCtx.Err() == nil {
			_ = rc.SetReadDeadline(time.Now().Add(uploadIdleTimeout))
		}
		deadlineMu.Unlock()
	})

	if err != nil {
		finished := s.finishSession(sess.id)
		if errors.Is(err, filetransfer.ErrChecksumMismatch) {
			http.Error(w, "checksum mismatch", http.StatusUnprocessableEntity)
		} else if errors.Is(err, context.Canceled) {
			http.Error(w, "cancelled", http.StatusRequestTimeout)
		} else {
			http.Error(w, "file delivery failed", http.StatusInternalServerError)
		}
		if finished {
			s.emitTransfer(TransferEvent{
				SessionID:  sess.id,
				SenderName: sess.senderName,
				State:      "error",
				FileName:   leafName,
				FileCount:  fileCount,
				Message:    err.Error(),
			})
		}
		return
	}

	sess.mu.Lock()
	sf.inProgress = false
	sf.done = true
	sess.savedCount++
	sess.lastActive = time.Now()
	allDone := sess.savedCount == len(sess.files)
	savedCount := sess.savedCount
	sess.mu.Unlock()

	if allDone && s.finishSession(sess.id) {
		s.emitTransfer(TransferEvent{
			SessionID:  sess.id,
			SenderName: sess.senderName,
			State:      "complete",
			FileName:   filepath.Base(savedPath),
			FilePath:   savedPath,
			FileCount:  savedCount,
		})
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Service) handleCancel(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("sessionId")
	if sessionID == "" {
		http.Error(w, "missing sessionId", http.StatusBadRequest)
		return
	}
	s.sessionMu.Lock()
	sess := s.activeSession
	s.sessionMu.Unlock()
	if sess != nil && sess.id == sessionID {
		if sess.senderIP != remoteIP(r.RemoteAddr) {
			http.Error(w, "invalid ip", http.StatusForbidden)
			return
		}
		if s.finishSession(sessionID) {
			s.emitTransfer(TransferEvent{
				SessionID: sess.id, SenderName: sess.senderName,
				State: "cancelled", Message: "对方取消了传输",
			})
		}
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Service) finishSession(sessionID string) bool {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	if s.activeSession == nil || s.activeSession.id != sessionID {
		return false
	}
	s.activeSession.cancel()
	s.activeSession = nil
	return true
}

func (s *Service) expireSession(sess *uploadSession, idleTimeout time.Duration) {
	timer := time.NewTimer(idleTimeout)
	defer timer.Stop()
	for {
		select {
		case <-sess.ctx.Done():
			return
		case <-timer.C:
			sess.mu.Lock()
			remaining := idleTimeout - time.Since(sess.lastActive)
			if remaining > 0 {
				sess.mu.Unlock()
				timer.Reset(remaining)
				continue
			}
			finished := s.finishSession(sess.id)
			sess.mu.Unlock()
			if finished {
				s.emitTransfer(TransferEvent{
					SessionID: sess.id, SenderName: sess.senderName,
					State: "cancelled", Message: "接收文件超时，传输已取消",
				})
			}
			return
		}
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	rc := http.NewResponseController(w)
	if err := rc.SetReadDeadline(time.Now().Add(15 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	defer rc.SetReadDeadline(time.Time{})
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return errors.New("unexpected data after JSON body")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func remoteIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}

func (s *Service) prunePINFailuresLocked(now time.Time) {
	for ip, entry := range s.pinFailures {
		if now.Sub(entry.at) > pinFailWindow {
			delete(s.pinFailures, ip)
		}
	}
	if s.pinGlobalFails.count > 0 && now.Sub(s.pinGlobalFails.at) > pinFailWindow {
		s.pinGlobalFails = pinFailure{}
	}
}

func (s *Service) checkPINAllowed(ip string, now time.Time) bool {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	s.prunePINFailuresLocked(now)
	if s.pinGlobalFails.count >= pinFailGlobalLimit {
		return false
	}
	if entry, ok := s.pinFailures[ip]; ok && entry.count >= pinFailLimit {
		return false
	}
	return true
}

func (s *Service) recordPINFailure(ip string, now time.Time) {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	s.prunePINFailuresLocked(now)
	if s.pinFailures == nil {
		s.pinFailures = make(map[string]*pinFailure)
	}
	s.pinGlobalFails.count++
	s.pinGlobalFails.at = now
	entry := s.pinFailures[ip]
	if entry == nil {
		if len(s.pinFailures) >= maxPINFailureIPs {
			var oldestIP string
			var oldestAt time.Time
			first := true
			for k, v := range s.pinFailures {
				if first || v.at.Before(oldestAt) {
					oldestIP, oldestAt = k, v.at
					first = false
				}
			}
			if oldestIP != "" {
				delete(s.pinFailures, oldestIP)
			}
		}
		entry = &pinFailure{}
		s.pinFailures[ip] = entry
	}
	entry.count++
	entry.at = now
}

func (s *Service) clearPINFailure(ip string) {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	delete(s.pinFailures, ip)
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
