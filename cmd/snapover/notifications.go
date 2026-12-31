package main

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	clipsync "github.com/2fa0/snapover/internal/sync"
	"github.com/egoist/mygo"
)

const (
	maxFileNotifications = 16

	receiveNotifyWindow  = 1200 * time.Millisecond
	receiveNotifyMaxWait = 3 * time.Second
)

type fileNotification struct {
	title, body string
	path        string // single saved item: reveal in folder
	dir         string // coalesced batch: open receive folder
}

type notificationHandle interface {
	Show() error
	Close()
}

func (a *app) queueFileNotification(n fileNotification) {
	if a.root == nil || !mygo.NotificationsSupported() {
		return
	}
	n.title = a.tr(n.title)
	n.body = a.tr(n.body)
	a.notificationOnce.Do(func() {
		a.notificationQueue = make(chan fileNotification, maxFileNotifications)
		go runFileNotifications(a.root, a.notificationQueue, runtime.GOOS, func(id string, n fileNotification) notificationHandle {
			notice := mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: n.title, Body: n.body})
			switch {
			case n.dir != "":
				dir := n.dir
				notice.OnClick(func() { go mygo.Shell.OpenPath(dir) })
			case n.path != "":
				path := n.path
				notice.OnClick(func() { go mygo.Shell.ShowItemInFolder(path) })
			}
			return notice
		}, func(err error) {
			if a.engine.Log != nil {
				a.engine.Log.Debug("文件通知未显示", "err", err)
			}
		})
	})
	// Permission prompts and a slow notification service cannot create a new
	// goroutine per transfer or an unbounded backlog of file paths.
	select {
	case <-a.root.Done():
	case a.notificationQueue <- n:
	default:
	}
}

func runFileNotifications(ctx context.Context, queue <-chan fileNotification, goos string, newNotice func(string, fileNotification) notificationHandle, onError func(error)) {
	limit := maxFileNotifications
	// MyGo creates a temporary Windows tray icon for each overlapping
	// notification. Release the previous one before reusing the app icon.
	if goos == "windows" {
		limit = 1
	}
	active := make([]notificationHandle, limit)
	defer func() {
		for _, n := range active {
			if n != nil {
				n.Close()
			}
		}
	}()
	slot := 0
	for {
		select {
		case <-ctx.Done():
			return
		case n := <-queue:
			if ctx.Err() != nil {
				return
			}
			if active[slot] != nil {
				active[slot].Close()
			}
			notice := newNotice(fmt.Sprintf("snapover-file-%d", slot), n)
			active[slot] = notice
			if err := notice.Show(); err != nil && onError != nil {
				onError(err)
			}
			slot = (slot + 1) % len(active)
		}
	}
}

type receiveBatchKey struct {
	peerID string
	dir    string
}

type receiveBatch struct {
	dir         string
	count       int
	folders     int
	totalSize   int64
	firstName   string
	firstPath   string
	firstFolder bool
	firstAt     time.Time
	timer       *time.Timer
}

// receiveNotifier coalesces successful receive notifications that arrive close
// together from the same peer into the same receive folder. Failures bypass it.
type receiveNotifier struct {
	mu      sync.Mutex
	batches map[receiveBatchKey]*receiveBatch
	window  time.Duration
	maxWait time.Duration
	emit    func(fileNotification)
	closed  bool
}

func newReceiveNotifier(ctx context.Context, window, maxWait time.Duration, emit func(fileNotification)) *receiveNotifier {
	r := &receiveNotifier{
		batches: make(map[receiveBatchKey]*receiveBatch),
		window:  window,
		maxWait: maxWait,
		emit:    emit,
	}
	if ctx != nil && ctx.Done() != nil {
		go func() {
			<-ctx.Done()
			r.stop()
		}()
	}
	return r
}

func (r *receiveNotifier) add(n clipsync.Notice) {
	dir := ""
	if n.FilePath != "" {
		dir = filepath.Clean(filepath.Dir(n.FilePath))
	}
	key := receiveBatchKey{peerID: n.PeerID, dir: dir}
	now := time.Now()
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	b := r.batches[key]
	if b == nil {
		b = &receiveBatch{
			dir:         dir,
			firstName:   n.FileName,
			firstPath:   n.FilePath,
			firstFolder: n.FileIsFolder,
			firstAt:     now,
		}
		r.batches[key] = b
	}
	b.count++
	if n.FileIsFolder {
		b.folders++
	}
	if n.FileTotal > 0 {
		b.totalSize += n.FileTotal
	}
	delay := r.window
	if r.maxWait > 0 {
		remaining := r.maxWait - now.Sub(b.firstAt)
		if remaining <= 0 {
			flushed := r.takeLocked(key, b)
			r.mu.Unlock()
			if r.emit != nil {
				r.emit(flushed)
			}
			return
		}
		if remaining < delay {
			delay = remaining
		}
	}
	if b.timer != nil {
		b.timer.Stop()
	}
	count := b.count
	b.timer = time.AfterFunc(delay, func() {
		r.flush(key, b, count)
	})
	r.mu.Unlock()
}

func (r *receiveNotifier) flush(key receiveBatchKey, target *receiveBatch, count int) {
	r.mu.Lock()
	if r.closed || r.batches[key] != target || target.count != count {
		r.mu.Unlock()
		return
	}
	notice := r.takeLocked(key, target)
	r.mu.Unlock()
	if r.emit != nil {
		r.emit(notice)
	}
}

func (r *receiveNotifier) takeLocked(key receiveBatchKey, target *receiveBatch) fileNotification {
	if target.timer != nil {
		target.timer.Stop()
	}
	delete(r.batches, key)
	return buildReceiveNotification(target)
}

func (r *receiveNotifier) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	for k, b := range r.batches {
		if b.timer != nil {
			b.timer.Stop()
		}
		delete(r.batches, k)
	}
}

func buildReceiveNotification(b *receiveBatch) fileNotification {
	if b.count <= 1 {
		if b.firstFolder {
			return fileNotification{
				title: "收到文件夹 · Snapover",
				body:  b.firstName + " 已保存到接收文件夹",
				path:  b.firstPath,
			}
		}
		return fileNotification{
			title: "收到文件 · Snapover",
			body:  b.firstName + " 已保存到接收文件夹",
			path:  b.firstPath,
		}
	}
	size := formatBytes(b.totalSize)
	title := "收到文件 · Snapover"
	body := fmt.Sprintf("收到 %d 个文件（%s），已保存到接收文件夹", b.count, size)
	switch {
	case b.folders == b.count:
		title = "收到文件夹 · Snapover"
		body = fmt.Sprintf("收到 %d 个文件夹（%s），已保存到接收文件夹", b.count, size)
	case b.folders > 0:
		body = fmt.Sprintf("收到 %d 项（%s），已保存到接收文件夹", b.count, size)
	}
	return fileNotification{
		title: title,
		body:  body,
		dir:   b.dir,
	}
}
