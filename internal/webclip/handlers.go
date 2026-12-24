package webclip

import (
	"embed"
	"encoding/json"
	"errors"
	"mime"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/2fa0/snapover/internal/settings"
)

//go:embed page.html manifest.webmanifest icon-*.png
var pageFile embed.FS

const (
	// pageLangPlaceholder is replaced with the app's language on every page
	// request, so changing the app language needs no restart.
	pageLangPlaceholder = "{{LANG}}"
	maxSessionBody      = 1 << 10
)

// Cookies are shared across ports. A temporary scan must never replace
// the phone's normal history session on the same computer.
func (s *Service) cookieName() string {
	if s.opts.Single != nil {
		return "snapover_pickup"
	}
	return cookieName
}

func (s *Service) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handlePage)
	for _, name := range []string{"manifest.webmanifest", "icon-180.png", "icon-192.png", "icon-512.png"} {
		mux.HandleFunc("GET /"+name, func(w http.ResponseWriter, r *http.Request) {
			if name == "manifest.webmanifest" {
				w.Header().Set("Content-Type", "application/manifest+json")
			}
			http.ServeFileFS(w, r, pageFile, name)
		})
	}
	mux.HandleFunc("POST /api/session", s.handleSession)
	if s.opts.Single == nil {
		mux.HandleFunc("POST /api/send/{kind}", s.auth(s.receiveUpload))
		mux.HandleFunc("GET /api/offer/{id}", s.auth(s.download(s.serveOffer)))
		mux.HandleFunc("GET /api/offer/{id}/archive", s.auth(s.download(s.archiveOffer)))
		mux.HandleFunc("GET /api/offer/{id}/{index}", s.auth(s.download(s.serveOffer)))
		mux.HandleFunc("POST /api/dismiss/{id}", s.auth(s.dismiss))
		mux.HandleFunc("GET /api/events", s.auth(s.events))
	}
	mux.HandleFunc("GET /api/archive/{id}", s.auth(s.download(s.archiveFiles)))
	mux.HandleFunc("GET /api/items", s.auth(s.handleItems))
	mux.HandleFunc("GET /api/text/{id}", s.auth(s.handleText))
	mux.HandleFunc("GET /api/thumb/{id}", s.auth(s.handleThumb))
	mux.HandleFunc("GET /api/image/{id}", s.auth(s.download(s.handleImage)))
	mux.HandleFunc("GET /api/files/{id}", s.auth(s.handleFiles))
	mux.HandleFunc("GET /api/file/{id}/{index}", s.auth(s.download(s.handleFile)))
	mux.HandleFunc("POST /api/cancel/{id}", s.auth(s.cancelDownload))
	return s.lanOnly(s.secure(mux))
}

// lanOnly drops requests that did not arrive over a physical LAN subnet and
// rejects non-IP or foreign Host headers to prevent DNS rebinding.
func (s *Service) lanOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := remoteIP(r)
		var local net.IP
		if addr, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
			local = addr.IP
		}
		if !s.physical(ip, local) || !s.validHost(r.Host, ip, local) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) validHost(hostport string, remote, local net.IP) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return remote != nil && remote.IsLoopback() && (local == nil || local.IsLoopback())
	}
	if local != nil {
		return ip.Equal(local)
	}
	for _, addr := range s.addrs() {
		if !addr.Virtual && addr.IP != nil && addr.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// secure sets headers that keep the page and its data to itself.
func (s *Service) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src 'self'; manifest-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// auth accepts the cookie issued by a scanned code.
func (s *Service) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := remoteIP(r)
		cookie, err := r.Cookie(s.cookieName())
		if err != nil || !s.checkSession(cookie.Value, ip, r.URL.Path != "/api/events" && r.URL.Query().Get("poll") != "1") {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": errTokenInvalid.Error()})
			return
		}
		if single := s.opts.Single; single != nil && r.Pattern != "GET /api/items" && r.Pattern != "POST /api/cancel/{id}" && r.PathValue("id") != single.ID {
			http.NotFound(w, r)
			return
		}
		next(w, r)
	}
}

func (s *Service) handlePage(w http.ResponseWriter, r *http.Request) {
	page, err := pageFile.ReadFile("page.html")
	if err != nil {
		http.Error(w, "page unavailable", http.StatusInternalServerError)
		return
	}
	lang := settings.LangZH
	if s.lang != nil && s.lang() == settings.LangEN {
		lang = settings.LangEN
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(strings.Replace(string(page), pageLangPlaceholder, lang, 1)))
}

func (s *Service) handleSession(w http.ResponseWriter, r *http.Request) {
	if !mutation(w, r) {
		return
	}
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "invalid content type"})
		return
	}
	var body struct {
		Token string `json:"t"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSessionBody)).Decode(&body); err != nil || body.Token == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	var previous string
	if cookie, err := r.Cookie(s.cookieName()); err == nil {
		previous = cookie.Value
	}
	id, err := s.redeem(body.Token, remoteIP(r), previous)
	if err != nil {
		status := http.StatusUnauthorized
		if errors.Is(err, errThrottled) {
			status = http.StatusTooManyRequests
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName(),
		Value:    id,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	if s.onSessions != nil {
		s.onSessions(s.Sessions())
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleItems(w http.ResponseWriter, r *http.Request) {
	if single := s.opts.Single; single != nil {
		data := s.phoneState(r)
		data["single"] = true
		data["items"] = []Item{*single}
		writeJSON(w, http.StatusOK, data)
		return
	}
	items := s.source.Items(MaxItems)
	if items == nil {
		items = []Item{}
	}
	data := s.phoneState(r)
	data["items"] = items
	writeJSON(w, http.StatusOK, data)
}

func (s *Service) handleText(w http.ResponseWriter, r *http.Request) {
	text, err := s.source.Text(r.PathValue("id"))
	if err != nil {
		writeSourceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

func (s *Service) acquireImageSlot(w http.ResponseWriter) bool {
	select {
	case s.imageBusy <- struct{}{}:
		return true
	default:
		w.WriteHeader(http.StatusTooManyRequests)
		return false
	}
}

func (s *Service) handleThumb(w http.ResponseWriter, r *http.Request) {
	if !s.acquireImageSlot(w) {
		return
	}
	defer func() { <-s.imageBusy }()
	id := r.PathValue("id")
	data, err := s.source.Thumb(id)
	if err != nil || len(data) == 0 {
		// A record saved before thumbnails existed still has its original.
		data, err = s.source.Image(id)
	}
	if err != nil || len(data) == 0 {
		writeSourceError(w, err)
		return
	}
	defer interruptWrite(w, r.Context())()
	writePNG(&downloadWriter{ResponseWriter: w, service: s, req: r}, data, "")
}

func (s *Service) handleImage(w http.ResponseWriter, r *http.Request) {
	if !s.acquireImageSlot(w) {
		return
	}
	defer func() { <-s.imageBusy }()
	data, err := s.source.Image(r.PathValue("id"))
	if err != nil || len(data) == 0 {
		writeSourceError(w, err)
		return
	}
	name := ""
	if r.URL.Query().Get("download") != "" {
		name = "image.png"
	}
	writePNG(w, data, name)
}

func (s *Service) handleFiles(w http.ResponseWriter, r *http.Request) {
	files, err := s.source.Files(r.PathValue("id"))
	if err != nil {
		writeSourceError(w, err)
		return
	}
	type entry struct {
		Folder bool   `json:"folder,omitempty"`
		Index  int    `json:"index"`
		Name   string `json:"name"`
		Size   int64  `json:"size"`
	}
	out := make([]entry, 0, len(files))
	for _, file := range files {
		out = append(out, entry{Folder: file.Folder, Index: file.Index, Name: file.Name, Size: file.Size})
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": out})
}

func (s *Service) handleFile(w http.ResponseWriter, r *http.Request) {
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil || index < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid index"})
		return
	}
	files, err := s.source.Files(r.PathValue("id"))
	if err != nil {
		writeSourceError(w, err)
		return
	}
	// Keep the original slot even if earlier paths have disappeared.
	var file File
	for _, f := range files {
		if f.Index == index {
			file = f
			break
		}
	}
	if file.Path == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "文件不存在"})
		return
	}
	serveRegular(w, r, file, nil)
}

func serveRegular(w http.ResponseWriter, r *http.Request, file File, expected os.FileInfo) {
	before, err := os.Lstat(file.Path)
	if err != nil || !before.Mode().IsRegular() || (expected != nil && (!os.SameFile(before, expected) || before.Size() != expected.Size() || !before.ModTime().Equal(expected.ModTime()))) {
		writeSourceError(w, os.ErrNotExist)
		return
	}
	source, err := os.Open(file.Path)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "文件已不可用"})
		return
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "文件已不可用"})
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	if kind := mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}); kind != "" {
		w.Header().Set("Content-Disposition", kind)
	}
	// ServeContent adds Content-Length and honors Range for large files.
	http.ServeContent(w, r, file.Name, info.ModTime(), source)
}

// writePNG answers one stored image. The name is only set when the browser
// should save instead of displaying it.
func writePNG(w http.ResponseWriter, data []byte, name string) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if name != "" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	_, _ = w.Write(data)
}

// writeSourceError hides filesystem detail from the page while keeping the
// difference between gone and broken.
func writeSourceError(w http.ResponseWriter, err error) {
	switch {
	case err == nil, errors.Is(err, os.ErrNotExist), errors.Is(err, os.ErrPermission):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "内容已不可用"})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取失败"})
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// remoteIP reads the address the connection came from. Forwarded headers are
// ignored: the browser talks to this machine directly.
func remoteIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return nil
	}
	return net.ParseIP(host)
}
