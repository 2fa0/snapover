package webclip

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/2fa0/snapover/internal/filetransfer"
)

// A phone handle stays on the desktop. Never expose session cookies to the page.
type Phone struct {
	ID, Address, Pending string
	PendingCount         int
	Receive              bool
}

type OfferFile struct {
	Index int    `json:"index"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	path  string
	info  os.FileInfo
}

type Offer struct {
	ID    string      `json:"id"`
	Name  string      `json:"name"`
	Size  int64       `json:"size"`
	Files []OfferFile `json:"files"`
}

const maxQueuedOffers = 8

func (s *Service) Phones() []Phone {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
	var result []Phone
	for id, sess := range s.sessions {
		p := Phone{ID: id, Receive: s.receive && !sess.readOnly, Address: sess.ip.String() + " · #" + strconv.FormatUint(sess.number, 10)}
		if len(sess.offers) > 0 {
			p.Pending = sess.offers[0].Name
			for _, offer := range sess.offers {
				p.PendingCount += len(offer.Files)
			}
		}
		result = append(result, p)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

// OfferFile queues one file for a connected phone session.
func (s *Service) OfferFile(phone, path string) error {
	return s.OfferFiles(phone, []string{path})
}

// OfferFiles queues a batch of regular files for the original scan, even if
// another phone connects at the same address while the file dialog is open.
func (s *Service) OfferFiles(phone string, paths []string) error {
	if len(paths) == 0 {
		return errors.New("invalid file")
	}
	files := make([]OfferFile, 0, len(paths))
	var total int64
	for i, path := range paths {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() < 0 {
			return errors.New("invalid file")
		}
		if info.Size() > (1<<63-1)-total {
			return errors.New("file batch too large")
		}
		total += info.Size()
		files = append(files, OfferFile{
			Index: i,
			Name:  filepath.Base(path),
			Size:  info.Size(),
			path:  path,
			info:  info,
		})
	}
	id, err := randomID()
	if err != nil {
		return err
	}
	offer := &Offer{
		ID:    id,
		Name:  files[0].Name,
		Size:  total,
		Files: files,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
	sess := s.sessions[phone]
	if sess == nil {
		return errTokenInvalid
	}
	if len(sess.offers) >= maxQueuedOffers {
		copy(sess.offers, sess.offers[1:])
		sess.offers[len(sess.offers)-1] = offer
	} else {
		sess.offers = append(sess.offers, offer)
	}
	s.notifyLocked()
	return nil
}

func (s *Service) Disconnect(id string) {
	s.mu.Lock()
	s.dropSessionLocked(id)
	s.notifyLocked()
	s.mu.Unlock()
}

func (s *Service) SetPhoneReceive(id string, enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess := s.sessions[id]; sess != nil {
		sess.readOnly = !enabled
		if !enabled {
			sess.cancelUploads()
		}
		s.notifyLocked()
	}
}

func (s *Service) SetReceive(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.receive = enabled
	if !enabled {
		for _, sess := range s.sessions {
			sess.cancelUploads()
		}
	}
	s.notifyLocked()
}

func (s *Service) sessionID(r *http.Request) string {
	cookie, _ := r.Cookie(s.cookieName())
	return cookie.Value
}

func (s *Service) phoneState(r *http.Request) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := map[string]any{}
	if sess := s.sessions[s.sessionID(r)]; sess != nil {
		data["receive"] = s.receive && !sess.readOnly && s.opts.Single == nil
		data["phone"] = sess.number
		if len(sess.offers) > 0 {
			data["offers"] = sess.offers
		}
		if sess.download != nil {
			data["download"] = *sess.download
		}
	}
	return data
}

// Require a non-simple header so a cross-origin form cannot write with the cookie.
func mutation(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("X-Snapover") != "1" || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host) {
		w.WriteHeader(http.StatusForbidden)
		return false
	}
	return true
}

func (s *Service) dismiss(w http.ResponseWriter, r *http.Request) {
	if !mutation(w, r) {
		return
	}
	id := r.PathValue("id")
	s.mu.Lock()
	if sess := s.sessions[s.sessionID(r)]; sess != nil {
		for i, offer := range sess.offers {
			if offer.ID == id {
				copy(sess.offers[i:], sess.offers[i+1:])
				sess.offers[len(sess.offers)-1] = nil
				sess.offers = sess.offers[:len(sess.offers)-1]
				s.notifyLocked()
				break
			}
		}
	}
	s.mu.Unlock()
	if s.onSessions != nil {
		s.onSessions(s.Sessions())
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) findOfferLocked(sessionID, offerID string) *Offer {
	sess := s.sessions[sessionID]
	if sess == nil {
		return nil
	}
	for _, offer := range sess.offers {
		if offer.ID == offerID {
			return offer
		}
	}
	return nil
}

func (s *Service) serveOffer(w http.ResponseWriter, r *http.Request) {
	index := 0
	if raw := r.PathValue("index"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid index"})
			return
		}
		index = parsed
	}
	s.mu.Lock()
	offer := s.findOfferLocked(s.sessionID(r), r.PathValue("id"))
	s.mu.Unlock()
	if offer == nil || index >= len(offer.Files) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	file := offer.Files[index]
	serveRegular(w, r, File{Name: file.Name, Path: file.path}, file.info)
}

func (s *Service) archiveOffer(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	offer := s.findOfferLocked(s.sessionID(r), r.PathValue("id"))
	s.mu.Unlock()
	if offer == nil || len(offer.Files) < 2 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	paths := make([]string, 0, len(offer.Files))
	for _, file := range offer.Files {
		before, err := os.Lstat(file.path)
		if err != nil || !before.Mode().IsRegular() || !os.SameFile(before, file.info) || before.Size() != file.info.Size() || !before.ModTime().Equal(file.info.ModTime()) {
			writeSourceError(w, os.ErrNotExist)
			return
		}
		paths = append(paths, file.path)
	}
	select {
	case s.archive <- struct{}{}:
	default:
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	if err := checkArchiveTempSpace(os.TempDir()); err != nil {
		<-s.archive
		w.WriteHeader(http.StatusInsufficientStorage)
		return
	}
	path, err := filetransfer.PackBundle(r.Context(), paths, offer.Size, func() error {
		if !s.allowed(r, false) {
			return context.Canceled
		}
		return nil
	})
	<-s.archive
	if err != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	defer os.Remove(path)
	serveRegular(w, r, File{Name: "Snapover.zip", Path: path}, nil)
}

func (s *Service) allowed(r *http.Request, receive bool) bool {
	if r.Context().Err() != nil || !s.checkSession(s.sessionID(r), remoteIP(r), false) {
		return false
	}
	if !receive {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[s.sessionID(r)]
	return s.receive && sess != nil && !sess.readOnly && s.opts.Single == nil
}

func (sess *session) cancelUploads() {
	for _, cancel := range sess.uploads {
		cancel()
	}
}

// Revocation must reach SaveStream's pre-publication context check even
// when the last body read has already finished and the file is syncing.
func (s *Service) beginUpload(r *http.Request) (*http.Request, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[s.sessionID(r)]
	if sess == nil || sess.readOnly || !s.receive || s.opts.Single != nil {
		return nil, nil
	}
	ctx, cancel := context.WithCancel(r.Context())
	if sess.uploads == nil {
		sess.uploads = make(map[context.Context]context.CancelFunc)
	}
	sess.uploads[ctx] = cancel
	return r.WithContext(ctx), func() {
		s.mu.Lock()
		delete(sess.uploads, ctx)
		s.mu.Unlock()
		cancel()
	}
}

const uploadIdleTimeout = 30 * time.Second

type uploadReader struct {
	controller *http.ResponseController
	io.Reader
	allowed func() bool
}

func (r uploadReader) Read(buf []byte) (int, error) {
	_ = r.controller.SetReadDeadline(time.Now().Add(uploadIdleTimeout))
	if !r.allowed() {
		return 0, context.Canceled
	}
	n, err := r.Reader.Read(buf)
	if !r.allowed() {
		return 0, context.Canceled
	}
	return n, err
}

func (s *Service) receiveUpload(w http.ResponseWriter, r *http.Request) {
	if !mutation(w, r) {
		return
	}
	r, finish := s.beginUpload(r)
	if r == nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	defer finish()
	allowed := func() bool { return s.allowed(r, true) }
	select {
	case s.busy <- struct{}{}:
		defer func() { <-s.busy }()
	default:
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	if r.ContentLength < 0 {
		w.WriteHeader(http.StatusLengthRequired)
		return
	}
	controller := http.NewResponseController(w)
	// Interrupt a stalled body read on revocation. Finish the callback before
	// the server can reuse this connection for another request.
	done := make(chan struct{})
	stop := context.AfterFunc(r.Context(), func() {
		_ = controller.SetReadDeadline(time.Now())
		close(done)
	})
	defer func() {
		if !stop() {
			<-done
		}
	}()
	body := uploadReader{controller, r.Body, allowed}
	switch r.PathValue("kind") {
	case "text":
		if s.opts.ReceiveText == nil || s.opts.TextLimit == nil || r.ContentLength > int64(s.opts.TextLimit()) {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		b, err := io.ReadAll(io.LimitReader(body, r.ContentLength+1))
		if err != nil || int64(len(b)) != r.ContentLength || !utf8.Valid(b) || len(b) == 0 || strings.ContainsRune(string(b), 0) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !allowed() || s.opts.ReceiveText(r.Context(), string(b), allowed) != nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
	case "file":
		if s.opts.ReceiveDir == nil || s.opts.FileLimit == nil || r.ContentLength > s.opts.FileLimit() {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		name, err := url.PathUnescape(r.Header.Get("X-Filename"))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if _, err = filetransfer.SafeName(name); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if _, err = filetransfer.SaveStream(r.Context(), s.opts.ReceiveDir(), name, r.ContentLength, body, "", nil); err != nil {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

const minArchiveFreeBytes = 64 << 20

var errInsufficientTempSpace = errors.New("temporary disk space low")

func (s *Service) archiveFiles(w http.ResponseWriter, r *http.Request) {
	if s.opts.ArchivePaths == nil || s.opts.FileLimit == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	paths, err := s.opts.ArchivePaths(r.PathValue("id"))
	if err != nil {
		writeSourceError(w, err)
		return
	}
	if r.URL.Query().Has("pick") {
		var selected []string
		seen := make(map[int]bool)
		for _, value := range strings.Split(r.URL.Query().Get("pick"), ",") {
			index, err := strconv.Atoi(value)
			if err != nil || index < 0 || index >= len(paths) || seen[index] {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			seen[index] = true
			selected = append(selected, paths[index])
		}
		paths = selected
	}
	select {
	case s.archive <- struct{}{}:
	default:
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	// Hold the archive slot only while packing so streaming downloads do not block other requests.
	if err := checkArchiveTempSpace(os.TempDir()); err != nil {
		<-s.archive
		w.WriteHeader(http.StatusInsufficientStorage)
		return
	}
	path, err := filetransfer.PackBundle(r.Context(), paths, s.opts.FileLimit(), func() error {
		if !s.allowed(r, false) {
			return context.Canceled
		}
		return nil
	})
	<-s.archive
	if err != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	defer os.Remove(path)
	serveRegular(w, r, File{Name: "Snapover.zip", Path: path}, nil)
}

// Keep downloads in the browser's download manager, without buffering a Blob
// in page memory. Report server bytes, not a claim that the phone saved them.
type progress struct {
	ID     string `json:"id"`
	Total  int64  `json:"total"`
	Sent   int64  `json:"sent"`
	State  string `json:"state"`
	cancel context.CancelFunc
}

type downloadWriter struct {
	http.ResponseWriter
	service *Service
	req     *http.Request
	p       *progress
	status  int
}

func (d *downloadWriter) Unwrap() http.ResponseWriter { return d.ResponseWriter }

// interruptWrite sets an immediate write deadline when ctx is canceled and
// waits for the callback to finish before the handler returns so Keep-Alive
// connections cannot observe a late deadline.
func interruptWrite(w http.ResponseWriter, ctx context.Context) func() {
	controller := http.NewResponseController(w)
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = controller.SetWriteDeadline(time.Now())
		close(done)
	})
	return func() {
		if !stop() {
			<-done
		}
	}
}

func (d *downloadWriter) WriteHeader(code int) {
	d.status = code
	if d.p == nil {
		d.ResponseWriter.WriteHeader(code)
		return
	}
	d.service.mu.Lock()
	d.p.Total, _ = strconv.ParseInt(d.Header().Get("Content-Length"), 10, 64)
	d.p.State = "sending"
	d.service.mu.Unlock()
	// Keep the page open on attachment failures. The job reports the error.
	if code >= 400 {
		d.Header().Del("Content-Length")
		d.ResponseWriter.WriteHeader(http.StatusNoContent)
		return
	}
	d.ResponseWriter.WriteHeader(code)
}

func (d *downloadWriter) Write(buf []byte) (int, error) {
	if d.status == 0 {
		d.WriteHeader(http.StatusOK)
	}
	if d.status >= 400 && d.p != nil {
		return len(buf), nil
	}
	// PNG responses may arrive in one large Write. Check revocation and
	// publish progress between chunks just as we do for file downloads.
	written := 0
	for len(buf) > 0 {
		if !d.service.allowed(d.req, false) {
			return written, context.Canceled
		}
		chunk := buf[:min(len(buf), 64<<10)]
		n, err := d.ResponseWriter.Write(chunk)
		written += n
		if d.p != nil {
			d.service.mu.Lock()
			d.p.Sent += int64(n)
			d.service.mu.Unlock()
		}
		if err != nil {
			return written, err
		}
		if n != len(chunk) {
			return written, io.ErrShortWrite
		}
		buf = buf[n:]
	}
	return written, nil
}

func (s *Service) download(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("transfer")
		if id == "" || len(id) > 64 || r.Method != http.MethodGet {
			defer interruptWrite(w, r.Context())()
			next(&downloadWriter{ResponseWriter: w, service: s, req: r}, r)
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		r = r.WithContext(ctx)
		p := &progress{ID: id, State: "preparing", cancel: cancel}
		s.mu.Lock()
		if sess := s.sessions[s.sessionID(r)]; sess != nil {
			if sess.download != nil && sess.download.cancel != nil {
				s.mu.Unlock()
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			sess.download = p
		}
		s.mu.Unlock()
		defer interruptWrite(w, ctx)()
		d := &downloadWriter{ResponseWriter: w, service: s, req: r, p: p}
		next(d, r)
		s.mu.Lock()
		p.cancel = nil
		p.State = "failed"
		if ctx.Err() != nil {
			p.State = "cancelled"
		} else if (d.status == http.StatusOK || d.status == http.StatusPartialContent) && p.Total == p.Sent {
			p.State = "sent"
		}
		s.notifyLocked()
		s.mu.Unlock()
	}
}

func (s *Service) cancelDownload(w http.ResponseWriter, r *http.Request) {
	if !mutation(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess := s.sessions[s.sessionID(r)]; sess != nil && sess.download != nil && sess.download.ID == r.PathValue("id") && sess.download.cancel != nil {
		sess.download.cancel()
	}
	w.WriteHeader(http.StatusNoContent)
}
