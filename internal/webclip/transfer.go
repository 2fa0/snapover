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
	Receive              bool
}

type Offer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	path string
	info os.FileInfo
}

func (s *Service) Phones() []Phone {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
	var result []Phone
	for id, sess := range s.sessions {
		p := Phone{ID: id, Receive: s.receive && !sess.readOnly, Address: sess.ip.String() + " · #" + strconv.FormatUint(sess.number, 10)}
		if sess.offer != nil {
			p.Pending = sess.offer.Name
		}
		result = append(result, p)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

// OfferFile binds the selection to the original scan, even if another phone
// connects at the same address while the desktop file dialog is open.
func (s *Service) OfferFile(phone, path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || s.opts.FileLimit == nil || info.Size() > s.opts.FileLimit() {
		return errors.New("invalid file")
	}
	id, err := randomID()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
	sess := s.sessions[phone]
	if sess == nil {
		return errTokenInvalid
	}
	s.notifyLocked()
	sess.offer = &Offer{id, filepath.Base(path), info.Size(), path, info}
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
		data["offer"] = sess.offer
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
	s.mu.Lock()
	if sess := s.sessions[s.sessionID(r)]; sess != nil && sess.offer != nil && sess.offer.ID == r.PathValue("id") {
		sess.offer = nil
		s.notifyLocked()
	}
	s.mu.Unlock()
	if s.onSessions != nil {
		s.onSessions(s.Sessions())
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) serveOffer(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	var offer *Offer
	if sess := s.sessions[s.sessionID(r)]; sess != nil {
		offer = sess.offer
	}
	s.mu.Unlock()
	if offer == nil || offer.ID != r.PathValue("id") {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	serveRegular(w, r, File{Name: offer.Name, Path: offer.path}, offer.info)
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

func (s *Service) archiveFiles(w http.ResponseWriter, r *http.Request) {
	if s.opts.ArchivePaths == nil || s.opts.FileLimit == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	select {
	case s.archive <- struct{}{}:
		defer func() { <-s.archive }()
	default:
		w.WriteHeader(http.StatusTooManyRequests)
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
	path, err := filetransfer.PackBundle(r.Context(), paths, s.opts.FileLimit(), func() error {
		if !s.allowed(r, false) {
			return context.Canceled
		}
		return nil
	})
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
		d := &downloadWriter{ResponseWriter: w, service: s, req: r, p: p}
		next(d, r)
		s.mu.Lock()
		s.notifyLocked()
		p.cancel = nil
		p.State = "failed"
		if ctx.Err() != nil {
			p.State = "cancelled"
		} else if (d.status == http.StatusOK || d.status == http.StatusPartialContent) && p.Total == p.Sent {
			p.State = "sent"
		}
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
