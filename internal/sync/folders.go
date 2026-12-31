package sync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/2fa0/snapover/internal/filetransfer"
	"github.com/2fa0/snapover/internal/wire"
	"github.com/oklog/ulid/v2"
	"github.com/zeebo/blake3"
)

// SendFolder sends a directory tree to peerID over the explicit folder protocol.
// It refuses to send when the peer has not explicitly advertised folder-transfer-v1.
func (e *Engine) SendFolder(ctx context.Context, peerID, path string, progress func(int64, int64)) (string, error) {
	e.mu.Lock()
	s := e.sess
	e.mu.Unlock()
	if s == nil {
		return "", errors.New("没有在线设备，请先连接设备")
	}
	if s.peerID != peerID {
		return "", errors.New("在线设备已改变，请确认设备后重新发送")
	}
	if !s.folderSupported {
		return "", errors.New("对方暂不支持主动接收文件夹，请更新对方的 Snapover")
	}
	plan, err := filetransfer.ScanFolder(path)
	if err != nil {
		return "", err
	}
	if s.fileResumeSupported && ctx.Value(fileControlKey{}) == nil {
		ctx = context.WithValue(ctx, fileControlKey{}, NewFileControl())
	}
	return s.sendFolder(ctx, plan, progress, make(map[int][]byte))
}

// SendFolderControlled retries only a lost connection to the same authenticated
// device whose capabilities still match and whose source folder has not changed.
func (e *Engine) SendFolderControlled(ctx context.Context, peerID, path string, control *FileControl, progress func(int64, int64), waiting func()) (string, error) {
	original, err := filetransfer.ScanFolder(path)
	if err != nil {
		return "", err
	}
	ctx = context.WithValue(ctx, fileControlKey{}, control)
	fileHashes := make(map[int][]byte)
	deadline := time.Now().Add(resumeWait)
	waitingForResume := false
	for {
		if err := ctx.Err(); err != nil {
			if waitingForResume {
				return "", ErrFileOutcomeUnknown
			}
			return "", err
		}
		e.mu.Lock()
		s := e.sess
		e.mu.Unlock()
		if s != nil && !s.isClosed() {
			if s.peerID != peerID {
				if waitingForResume {
					return "", ErrFileOutcomeUnknown
				}
				return "", errors.New("在线设备已改变，已停止发送")
			}
			if !s.folderSupported {
				if waitingForResume {
					return "", ErrFileOutcomeUnknown
				}
				return "", errors.New("对方暂不支持主动接收文件夹，请更新对方的 Snapover")
			}
			if !s.fileResumeSupported {
				if waitingForResume {
					return "", ErrFileOutcomeUnknown
				}
				return "", errors.New("暂停和续传需要双方更新 Snapover")
			}
			current := original
			if waitingForResume {
				current, err = filetransfer.ScanFolder(path)
				if err != nil || !sameFolderPlan(original, current) {
					return "", ErrFileOutcomeUnknown
				}
			}
			name, err := s.sendFolder(ctx, current, progress, fileHashes)
			if err == nil || errors.Is(err, ErrFileOutcomeUnknown) {
				return name, err
			}
			if ctx.Err() != nil && s.isClosed() && !errors.Is(err, ctx.Err()) {
				return "", ErrFileOutcomeUnknown
			}
			if ctx.Err() != nil || !s.isClosed() {
				return name, err
			}
			waitingForResume = true
			deadline = time.Now().Add(resumeWait)
		}
		if time.Now().After(deadline) {
			if waitingForResume {
				return "", ErrFileOutcomeUnknown
			}
			return "", errors.New("等待原设备重连超时，请重新发送")
		}
		if waiting != nil {
			waiting()
		}
		select {
		case <-ctx.Done():
			if waitingForResume {
				return "", ErrFileOutcomeUnknown
			}
			return "", ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func sameFolderPlan(a, b *filetransfer.FolderPlan) bool {
	if !os.SameFile(a.RootInfo, b.RootInfo) || a.Name != b.Name || a.TotalSize != b.TotalSize || len(a.Entries) != len(b.Entries) {
		return false
	}
	for i := range a.Entries {
		ea, eb := a.Entries[i], b.Entries[i]
		if ea.Path != eb.Path || ea.Directory != eb.Directory || ea.Exec != eb.Exec || ea.Size != eb.Size || !ea.ModTime.Equal(eb.ModTime) {
			return false
		}
	}
	return true
}

func (s *Session) folderHeartbeat(ctx context.Context, results <-chan wire.FileResult, id string) error {
	if err := s.write(wire.TypeFolderChunk, wire.FolderChunk{ItemID: id, Index: -1}); err != nil {
		s.Close()
		return err
	}
	_, err := s.waitFileResult(ctx, results, "chunk")
	return err
}

func (s *Session) sendFolder(ctx context.Context, plan *filetransfer.FolderPlan, progress func(int64, int64), fileHashes map[int][]byte) (saved string, err error) {
	if !s.fileSendMu.TryLock() {
		return "", errors.New("已有文件正在发送，请等待完成")
	}
	defer s.fileSendMu.Unlock()
	if !s.folderSupported {
		return "", errors.New("对方暂不支持主动接收文件夹，请更新对方的 Snapover")
	}
	root, err := os.OpenRoot(plan.SourcePath)
	if err != nil {
		return "", fmt.Errorf("打开源文件夹失败：%w", err)
	}
	defer root.Close()
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(plan.RootInfo, opened) {
		return "", errors.New("源文件夹已改变，请重新发送")
	}

	control, _ := ctx.Value(fileControlKey{}).(*FileControl)
	resumable := control != nil && s.fileResumeSupported
	id := ulid.Make().String()
	if resumable {
		id = control.id
	}
	begin := wire.FolderBegin{
		Resumable:  resumable,
		ItemID:     id,
		Name:       plan.Name,
		TotalSize:  plan.TotalSize,
		TotalCount: len(plan.Entries),
	}
	rejected := false
	endAttempted := false
	results := make(chan wire.FileResult, fileSendWindow+4)
	s.fileResultMu.Lock()
	s.fileSendID, s.fileResults = id, results
	s.fileResultMu.Unlock()
	watchDone := make(chan struct{})
	defer close(watchDone)
	go func() {
		select {
		case <-ctx.Done():
			if !resumable {
				s.Close()
				return
			}
			timer := time.NewTimer(2 * time.Second)
			defer timer.Stop()
			select {
			case <-timer.C:
				s.Close()
			case <-watchDone:
			}
		case <-watchDone:
		}
	}()
	defer func() {
		if err != nil && !rejected {
			cancelConfirmed := false
			if resumable && !s.isClosed() {
				timer := time.AfterFunc(2*time.Second, s.Close)
				_ = s.write(wire.TypeFileCancel, wire.ImageEnd{ItemID: id})
			cancelWait:
				for {
					select {
					case result := <-results:
						switch result.State {
						case "complete":
							saved, err = result.Message, nil
							cancelConfirmed = true
							break cancelWait
						case "error":
							err = fmt.Errorf("接收失败：%s", result.Message)
							cancelConfirmed = true
							break cancelWait
						case "cancelled":
							cancelConfirmed = true
							break cancelWait
						case "unknown":
							break cancelWait
						}
					case <-s.done:
						break cancelWait
					}
				}
				timer.Stop()
			} else if !resumable {
				if ctx.Err() != nil {
					s.Close()
				} else {
					_ = s.write(wire.TypeFileCancel, wire.ImageEnd{ItemID: id})
				}
			}
			// After FolderEnd the receiver may have published the tree.
			// Replaying against an empty resume cache could create a duplicate.
			if !cancelConfirmed && (endAttempted || (resumable && ctx.Err() != nil)) {
				err = ErrFileOutcomeUnknown
			}
		}
		s.fileResultMu.Lock()
		s.fileSendID, s.fileResults = "", nil
		s.fileResultMu.Unlock()
	}()

	if err = s.write(wire.TypeFolderBegin, begin); err != nil {
		s.Close()
		return "", err
	}
	ready, readyErr := s.waitFileResult(ctx, results, "ready")
	err = readyErr
	rejected = ready.State == "error"
	if ready.State == "complete" {
		return ready.Message, nil
	}
	if err != nil {
		return "", err
	}
	resumeIdx := ready.EntryIndex
	resumeOff := ready.Offset
	resumeOpen := ready.Message == "open"
	if resumeIdx < 0 || resumeIdx > len(plan.Entries) || resumeOff < 0 ||
		(!resumeOpen && resumeOff != 0) || (resumeOpen && (resumeIdx == len(plan.Entries) || plan.Entries[resumeIdx].Directory)) {
		return "", errors.New("续传位置无效")
	}

	manifest := blake3.New()
	buf := make([]byte, wire.ChunkSize)
	var totalBase int64
	lastProgress := time.Now()
	emitProgress := func(done int64, force bool) {
		if progress != nil && (force || time.Since(lastProgress) >= 100*time.Millisecond) {
			progress(done, plan.TotalSize)
			lastProgress = time.Now()
		}
	}

	for _, entry := range plan.Entries {
		if entry.Index < resumeIdx {
			if entry.Directory {
				filetransfer.FeedFolderManifest(manifest, entry.Index, entry.Path, true, 0, nil)
				continue
			}
			h := fileHashes[entry.Index]
			if len(h) != 32 {
				// Recompute digest if cache was empty (should not normally happen).
				sum, hashErr := hashRootFile(root, filepath.FromSlash(entry.Path), entry.Size, entry.ModTime, buf)
				if hashErr != nil {
					return "", hashErr
				}
				h = sum
				fileHashes[entry.Index] = h
			}
			filetransfer.FeedFolderManifest(manifest, entry.Index, entry.Path, false, entry.Size, h)
			totalBase += entry.Size
			continue
		}

		if resumable {
			for control.Paused() {
				if err = s.folderHeartbeat(ctx, results, id); err != nil {
					return "", err
				}
				select {
				case <-ctx.Done():
					return "", ctx.Err()
				case <-time.After(time.Second):
				}
			}
		}
		if err = ctx.Err(); err != nil {
			return "", err
		}

		isResumingThis := entry.Index == resumeIdx && resumeOpen
		if !isResumingThis {
			msg := wire.FolderEntry{
				ItemID:    id,
				Index:     entry.Index,
				Path:      entry.Path,
				Directory: entry.Directory,
				Size:      entry.Size,
				Exec:      entry.Exec,
				ModTime:   entry.ModTime.UnixNano(),
			}
			if err = s.write(wire.TypeFolderEntry, msg); err != nil {
				s.Close()
				return "", err
			}
			ack, ackErr := s.waitFileResult(ctx, results, "entry")
			if ackErr != nil {
				if ack.State == "error" {
					rejected = true
				}
				return "", ackErr
			}
			if entry.Directory {
				filetransfer.FeedFolderManifest(manifest, entry.Index, entry.Path, true, 0, nil)
				continue
			}
		}

		startOffset := int64(0)
		if isResumingThis {
			startOffset = resumeOff
			if startOffset > entry.Size {
				return "", errors.New("续传位置无效")
			}
			emitProgress(totalBase+startOffset, true)
		}

		f, openErr := root.Open(filepath.FromSlash(entry.Path))
		if openErr != nil {
			return "", fmt.Errorf("打开源文件失败：%w", openErr)
		}
		info, statErr := f.Stat()
		if statErr != nil || !info.Mode().IsRegular() || info.Size() != entry.Size || !info.ModTime().Equal(entry.ModTime) {
			f.Close()
			return "", errors.New("源文件在发送期间发生变化，请重新发送")
		}
		fileHash := blake3.New()
		var offset int64
		acknowledged := startOffset
		heartbeat := time.Now()
		waitChunk := func() error {
			ack, ackErr := s.waitFileResult(ctx, results, "chunk")
			if ackErr != nil {
				if ack.State == "error" {
					rejected = true
				}
				return ackErr
			}
			if ack.EntryIndex != entry.Index || ack.Offset != acknowledged+min(int64(wire.ChunkSize), entry.Size-acknowledged) || ack.Offset > offset {
				return errors.New("接收端确认的文件位置无效")
			}
			acknowledged = ack.Offset
			emitProgress(totalBase+acknowledged, false)
			return nil
		}

		for offset < entry.Size {
			if resumable {
				for control.Paused() {
					for acknowledged < offset {
						if err = waitChunk(); err != nil {
							f.Close()
							return "", err
						}
					}
					if err = s.folderHeartbeat(ctx, results, id); err != nil {
						f.Close()
						return "", err
					}
					select {
					case <-ctx.Done():
						f.Close()
						return "", ctx.Err()
					case <-time.After(time.Second):
					}
				}
			}
			if err = ctx.Err(); err != nil {
				f.Close()
				return "", err
			}
			if resumable && offset-acknowledged >= fileSendWindow*wire.ChunkSize {
				if err = waitChunk(); err != nil {
					f.Close()
					return "", err
				}
			} else if !resumable {
				select {
				case result := <-results:
					f.Close()
					if result.State == "error" {
						rejected = true
					}
					return "", fmt.Errorf("接收失败：%s", result.Message)
				default:
				}
			}
			n := int64(len(buf))
			if offset < startOffset {
				n = min(n, startOffset-offset)
			}
			if n > entry.Size-offset {
				n = entry.Size - offset
			}
			if _, err = io.ReadFull(f, buf[:n]); err != nil {
				f.Close()
				return "", fmt.Errorf("读取源文件失败，文件可能已变化或磁盘发生 I/O 错误：%w", err)
			}
			_, _ = fileHash.Write(buf[:n])
			if offset >= startOffset {
				if err = s.write(wire.TypeFolderChunk, wire.FolderChunk{
					ItemID: id,
					Index:  entry.Index,
					Offset: offset,
					Data:   buf[:n],
				}); err != nil {
					f.Close()
					s.Close()
					return "", err
				}
			} else if resumable && time.Since(heartbeat) >= time.Second {
				if err = s.folderHeartbeat(ctx, results, id); err != nil {
					f.Close()
					return "", err
				}
				heartbeat = time.Now()
			}
			offset += n
			if !resumable {
				emitProgress(totalBase+offset, false)
			}
		}
		for resumable && acknowledged < offset {
			if err = waitChunk(); err != nil {
				f.Close()
				return "", err
			}
		}
		after, statErr := f.Stat()
		f.Close()
		if statErr != nil || after.Size() != entry.Size || !after.ModTime().Equal(entry.ModTime) {
			return "", errors.New("源文件在发送期间发生变化，请重新发送")
		}
		sum := fileHash.Sum(nil)
		if err = s.write(wire.TypeFolderChunk, wire.FolderChunk{
			ItemID: id,
			Index:  entry.Index,
			Offset: entry.Size,
			Hash:   sum,
		}); err != nil {
			s.Close()
			return "", err
		}
		doneAck, doneErr := s.waitFileResult(ctx, results, "entry_done")
		if doneErr != nil {
			if doneAck.State == "error" {
				rejected = true
			}
			return "", doneErr
		}
		fileHashes[entry.Index] = sum
		filetransfer.FeedFolderManifest(manifest, entry.Index, entry.Path, false, entry.Size, sum)
		totalBase += entry.Size
		emitProgress(totalBase, false)
	}

	emitProgress(plan.TotalSize, true)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// An earlier entry may have changed while later files were in flight.
	final, scanErr := filetransfer.ScanFolder(plan.SourcePath)
	if scanErr != nil || !sameFolderPlan(plan, final) {
		return "", errors.New("源文件夹已改变，请重新发送")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	end := wire.FolderEnd{
		ItemID:     id,
		TotalCount: len(plan.Entries),
		TotalSize:  plan.TotalSize,
		Hash:       manifest.Sum(nil),
	}
	endAttempted = true
	if err = s.write(wire.TypeFolderEnd, end); err != nil {
		s.Close()
		return "", err
	}
	result, err := s.waitFileResult(ctx, results, "complete")
	if err != nil {
		if result.State == "error" {
			rejected = true
		}
		return "", err
	}
	return result.Message, nil
}

func hashRootFile(root *os.Root, rel string, expectedSize int64, expectedModTime time.Time, buf []byte) ([]byte, error) {
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != expectedSize || !info.ModTime().Equal(expectedModTime) {
		return nil, errors.New("源文件已改变，请重新发送")
	}
	h := blake3.New()
	if _, err := io.CopyBuffer(h, f, buf); err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil || !after.Mode().IsRegular() || after.Size() != expectedSize || !after.ModTime().Equal(expectedModTime) {
		return nil, errors.New("源文件已改变，请重新发送")
	}
	return h.Sum(nil), nil
}

func (s *Session) receiveFolderFrame(frame fileFrame, current *fileReceive) (received *fileReceive) {
	typ, payload := frame.typ, frame.payload
	if typ == wire.TypeFolderBegin {
		var b wire.FolderBegin
		if wire.Unmarshal(payload, &b) != nil || b.ItemID == "" || len(b.ItemID) > 64 {
			return current
		}
		if current != nil {
			s.rejectFile(b.ItemID, "正在接收另一个文件，请稍后重试")
			return current
		}
		if !s.folderSupported {
			s.fileActive.Store(false)
			s.rejectFile(b.ItemID, "对方版本不支持接收文件夹")
			return nil
		}
		if b.Resumable && (!s.fileResumeSupported || s.resumeFiles == nil) {
			s.fileActive.Store(false)
			s.rejectFile(b.ItemID, "对方版本不支持断点续传")
			return nil
		}
		if b.Resumable {
			if !s.resumeFiles.acquire(s.resumePeer, b.ItemID, s.done) {
				s.fileActive.Store(false)
				return nil
			}
			defer func() {
				if received == nil {
					s.resumeFiles.release(s.resumePeer, b.ItemID)
				}
			}()
			if previous, saved := s.resumeFiles.take(s.resumePeer, b.ItemID); previous != nil {
				if previous.folder == nil || previous.name != b.Name || previous.folder.TotalSize != b.TotalSize || previous.folder.TotalCount != b.TotalCount {
					previous.abort()
					s.fileActive.Store(false)
					s.rejectFile(b.ItemID, "续传文件夹已改变")
					return nil
				}
				if saved != "" {
					s.resumeFiles.put(s.resumePeer, previous, saved)
					s.fileActive.Store(false)
					s.respond(wire.TypeFileResult, wire.FileResult{ItemID: b.ItemID, State: "complete", Message: saved})
					return nil
				}
				previous.updated = time.Now()
				s.fileActive.Store(true)
				idx, off, open := previous.folder.ResumePoint()
				msg := ""
				if open {
					msg = "open"
				}
				s.respond(wire.TypeFileResult, wire.FileResult{ItemID: b.ItemID, State: "ready", EntryIndex: idx, Offset: off, Message: msg})
				return previous
			}
		}
		dir := ""
		if s.receiveDir != nil {
			dir = s.receiveDir()
		}
		folder, err := filetransfer.BeginFolder(dir, b.Name, b.TotalSize, b.TotalCount)
		if err != nil {
			s.fileActive.Store(false)
			s.rejectFile(b.ItemID, err.Error())
			return nil
		}
		current = &fileReceive{resumable: b.Resumable, id: b.ItemID, name: b.Name, folder: folder, updated: time.Now(), notified: time.Now()}
		s.fileActive.Store(true)
		s.fileNotice(current, "receiving", "", "正在接收文件夹")
		s.respond(wire.TypeFileResult, wire.FileResult{ItemID: b.ItemID, State: "ready"})
		return current
	}
	if current == nil || current.folder == nil {
		return current
	}
	var err error
	switch typ {
	case wire.TypeFolderEntry:
		var e wire.FolderEntry
		if wire.Unmarshal(payload, &e) != nil {
			err = errors.New("文件夹条目无效")
		} else if e.ItemID != current.id {
			return current
		} else {
			err = current.folder.AddEntry(e.Index, e.Path, e.Directory, e.Size, e.Exec, e.ModTime)
			if err == nil {
				current.updated = time.Now()
				s.respond(wire.TypeFileResult, wire.FileResult{ItemID: current.id, State: "entry", EntryIndex: e.Index})
				return current
			}
		}
	case wire.TypeFolderChunk:
		var c wire.FolderChunk
		if wire.Unmarshal(payload, &c) != nil {
			err = errors.New("文件分片无效")
		} else if c.ItemID != current.id {
			return current
		} else if len(c.Data) > wire.ChunkSize {
			err = errors.New("文件分片超过限制")
		} else if current.resumable && c.Index == -1 && len(c.Data) == 0 && len(c.Hash) == 0 {
			current.updated = time.Now()
			s.respond(wire.TypeFileResult, wire.FileResult{ItemID: current.id, State: "chunk", EntryIndex: -1, Offset: current.folder.TotalWritten})
			return current
		} else if len(c.Data) == 0 && len(c.Hash) > 0 {
			err = current.folder.FinishEntry(c.Index, c.Hash)
			if err == nil {
				current.updated = time.Now()
				s.respond(wire.TypeFileResult, wire.FileResult{ItemID: current.id, State: "entry_done", EntryIndex: c.Index, Offset: current.folder.TotalWritten})
				return current
			}
		} else {
			err = current.folder.AppendChunk(c.Index, c.Offset, c.Data)
			if err == nil {
				current.updated = time.Now()
				if current.resumable {
					s.respond(wire.TypeFileResult, wire.FileResult{ItemID: current.id, State: "chunk", EntryIndex: c.Index, Offset: current.folder.CurWritten()})
				}
				if time.Since(current.notified) >= 100*time.Millisecond {
					s.fileNotice(current, "receiving", "", "正在接收文件夹")
					current.notified = time.Now()
				}
				return current
			}
		}
	case wire.TypeFolderEnd:
		var end wire.FolderEnd
		if wire.Unmarshal(payload, &end) != nil {
			err = errors.New("文件夹结束消息无效")
		} else if end.ItemID != current.id {
			return current
		} else {
			var path string
			path, err = current.folder.Finish(end.TotalCount, end.TotalSize, end.Hash)
			if err == nil {
				if current.resumable {
					s.resumeFiles.put(s.resumePeer, current, filepath.Base(path))
				}
				s.fileActive.Store(false)
				s.respond(wire.TypeFileResult, wire.FileResult{ItemID: end.ItemID, State: "complete", Message: filepath.Base(path)})
				s.fileNotice(current, "complete", path, "已收到文件夹")
				return nil
			}
		}
	}
	current.abort()
	s.fileActive.Store(false)
	s.rejectFile(current.id, err.Error())
	s.fileNotice(current, "error", "", err.Error())
	return nil
}
