// Package webclip serves the clipboard history to a phone browser on the
// physical LAN. Receiving text and files requires an explicit opt-in.
package webclip

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/2fa0/snapover/internal/lan"
)

const (
	// DefaultPort stays clear of LocalSend's 53317 and its fallback range.
	DefaultPort     = 53350
	maxPortFallback = 15

	// MaxItems bounds one listing request.
	MaxItems = 50

	// A scanned code stays usable for a few minutes, once, and only from the
	// address that redeemed it first. The phone then holds a cookie instead.
	tokenTTL = 5 * time.Minute

	// Background refresh does not count as user activity.
	idleTimeout = 30 * time.Minute
	lifetime    = 12 * time.Hour
	maxSessions = 8

	// failLimit blocks one address that keeps guessing codes.
	failLimit  = 5
	failWindow = time.Minute

	maxConcurrentImages = 8

	cookieName = "snapover_web"
)

var (
	errTokenInvalid = errors.New("链接已失效")
	errThrottled    = errors.New("尝试次数过多，请稍后再试")
)

// Item is one history entry as the page shows it.
type Item struct {
	Truncated bool   `json:"truncated,omitempty"`
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	Size      int64  `json:"size,omitempty"`
	Count     int    `json:"count,omitempty"`
	Folder    bool   `json:"folder,omitempty"`
	At        int64  `json:"at"`
}

// File is one downloadable path behind a file entry.
type File struct {
	Folder bool
	Index  int
	Name   string
	Size   int64
	Path   string
}

// Source supplies what the page may show. The history store only keeps items
// that were already admitted for recording, so sensitive clipboard contents
// never reach it.
type Source interface {
	// Items returns up to limit entries, newest first.
	Items(limit int) []Item
	// Text returns the full text of one entry.
	Text(id string) (string, error)
	// Thumb returns a small PNG for one image entry.
	Thumb(id string) ([]byte, error)
	// Image returns the original PNG bytes of one image entry.
	Image(id string) ([]byte, error)
	// Files returns the downloadable paths of one file entry, in the order
	// used by the download route.
	Files(id string) ([]File, error)
}

// Options wires a Service.
type Options struct {
	// Single limits a temporary listener to one read-only history entry.
	Single       *Item
	ListChanged  func() <-chan struct{}
	ReceiveDir   func() string
	FileLimit    func() int64
	TextLimit    func() int
	ReceiveText  func(context.Context, string, func() bool) error
	ArchivePaths func(string) ([]string, error)
	Source       Source
	Log          *slog.Logger
	// Lang returns the app's current Language for the page text.
	Lang func() string
	// OnSessions reports the number of pages holding a session.
	OnSessions func(int)
	// AllowSegment reports whether a physical IPv4 interface is preferred
	// when choosing the advertised address. When nil, or when no current
	// physical interface matches, any physical IPv4 interface may be chosen.
	AllowSegment func(lan.Addr) bool
	// PreferredSegment returns a saved lan.SegmentKey chosen directly for
	// phone access. When it matches a current physical IPv4 interface, it
	// wins over AllowSegment and the default route.
	PreferredSegment func() string
}

type token struct {
	expires time.Time
}

type session struct {
	uploads  map[context.Context]context.CancelFunc
	readOnly bool
	number   uint64
	offers   []*Offer
	download *progress
	ip       net.IP
	lastSeen time.Time
	expires  time.Time
}

type failures struct {
	count int
	at    time.Time
}

// Service is the LAN HTTP server behind the settings switch.
type Service struct {
	opts       Options
	number     uint64
	changed    chan struct{}
	watchers   chan struct{}
	receive    bool
	busy       chan struct{}
	archive    chan struct{}
	imageBusy  chan struct{}
	source     Source
	log        *slog.Logger
	lang       func() string
	onSessions func(int)

	now   func() time.Time
	addrs func() []lan.Addr

	mu        sync.Mutex
	running   bool
	port      int
	server    *http.Server
	stopWatch func() bool
	tokens    map[string]token
	sessions  map[string]*session
	failures  map[string]*failures
}

// New creates a stopped service.
func New(opts Options) *Service {
	return &Service{
		opts:       opts,
		watchers:   make(chan struct{}, 2*maxSessions),
		busy:       make(chan struct{}, 2),
		archive:    make(chan struct{}, 1),
		imageBusy:  make(chan struct{}, maxConcurrentImages),
		source:     opts.Source,
		log:        opts.Log,
		lang:       opts.Lang,
		onSessions: opts.OnSessions,
		now:        time.Now,
		addrs:      lan.IPv4,
		tokens:     make(map[string]token),
		sessions:   make(map[string]*session),
		failures:   make(map[string]*failures),
	}
}

// Start binds the LAN listener. The port falls back when the preferred one is
// taken, and the caller reads Port for the address that actually opened.
func (s *Service) Start(parent context.Context) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil
	}
	if err := parent.Err(); err != nil {
		s.mu.Unlock()
		return err
	}
	var (
		listener net.Listener
		port     int
		err      error
	)
	for offset := 0; offset <= maxPortFallback; offset++ {
		candidate := DefaultPort + offset
		if s.opts.Single != nil {
			candidate = 0
		}
		if candidate > 65535 {
			break
		}
		listener, err = net.Listen("tcp4", fmt.Sprintf(":%d", candidate))
		if err == nil {
			port = listener.Addr().(*net.TCPAddr).Port
			break
		}
	}
	if listener == nil {
		s.mu.Unlock()
		return fmt.Errorf("无法监听网页访问端口：%w", err)
	}

	srv := &http.Server{
		Handler:           s.handler(),
		ReadTimeout:       15 * time.Second,
		ReadHeaderTimeout: 10 * time.Second,
		// Downloads of large files may pause on a phone that sleeps; the
		// write deadline stays generous instead of dropping the transfer.
		WriteTimeout: 10 * time.Minute,
		IdleTimeout:  2 * time.Minute,
	}

	s.running = true
	s.port = port
	s.server = srv
	s.stopWatch = context.AfterFunc(parent, func() { s.stop(srv) })
	s.mu.Unlock()

	go func() {
		defer s.stop(srv)
		if err := srv.Serve(listener); err != nil && err != http.ErrServerClosed {
			if s.log != nil {
				s.log.Warn("网页访问服务异常退出", "err", err)
			}
		}
	}()

	return nil
}

// Stop closes the listener and drops every token and session.
func (s *Service) Stop() { s.stop(nil) }

// A previous listener's cancellation may arrive after a restart.
func (s *Service) stop(expected *http.Server) {
	s.mu.Lock()
	if !s.running || (expected != nil && expected != s.server) {
		s.mu.Unlock()
		return
	}
	s.running = false
	s.receive = false
	srv := s.server
	hadSessions := len(s.sessions) > 0
	s.tokens = make(map[string]token)
	for id := range s.sessions {
		s.dropSessionLocked(id)
	}
	s.failures = make(map[string]*failures)
	if s.stopWatch != nil {
		s.stopWatch()
	}
	s.server, s.stopWatch, s.port = nil, nil, 0
	s.mu.Unlock()

	if srv != nil {
		_ = srv.Close()
	}
	if hadSessions && s.onSessions != nil {
		s.onSessions(0)
	}
}

// Running reports whether the listener is open.
func (s *Service) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Port is the port the listener actually opened, or zero when stopped.
func (s *Service) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.port
}

// PhysicalAddrs returns the current non-virtual, non-loopback IPv4 interfaces.
func (s *Service) PhysicalAddrs() []lan.Addr {
	var out []lan.Addr
	for _, addr := range s.addrs() {
		if addr.Virtual || addr.IP.To4() == nil || addr.IP.IsLoopback() {
			continue
		}
		out = append(out, addr)
	}
	return out
}

// Address is the URL prefix a phone should open, or empty when the service is
// stopped or the machine has no physical IPv4 address.
func (s *Service) Address() string {
	return s.AddressFor(s.addrs())
}

// AddressFor uses the same interface snapshot as the caller's network list.
func (s *Service) AddressFor(addrs []lan.Addr) string {
	s.mu.Lock()
	port := s.port
	running := s.running
	s.mu.Unlock()
	if !running || port == 0 {
		return ""
	}
	var preferred string
	if s.opts.PreferredSegment != nil {
		preferred = s.opts.PreferredSegment()
	}
	ip := localAddress(addrs, preferred, s.opts.AllowSegment)
	if ip == nil {
		return ""
	}
	return fmt.Sprintf("http://%s:%d", ip, port)
}

// IssueToken mints one code for the QR image. It is single-use and expires
// after tokenTTL, so a screenshot of the code is worth little.
func (s *Service) IssueToken() string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return ""
	}
	code := hex.EncodeToString(raw)
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.tokens)
	s.tokens[code] = token{expires: now.Add(tokenTTL)}
	return code
}

// Sessions is how many pages currently hold access.
func (s *Service) Sessions() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
	return len(s.sessions)
}

// RevokeAll ends every session, so each phone must scan a new code.
func (s *Service) RevokeAll() {
	s.mu.Lock()
	clear(s.tokens)
	s.notifyLocked()
	had := len(s.sessions) > 0
	for id := range s.sessions {
		s.dropSessionLocked(id)
	}
	s.mu.Unlock()
	if had && s.onSessions != nil {
		s.onSessions(0)
	}
}

// localAddress picks the physical IPv4 address a phone can reach. A saved
// segment key wins when that interface is present; otherwise selection stays
// within the interfaces allowed by allow (e.g. chosen discovery subnets) when
// at least one matches. The default route wins among remaining candidates,
// and virtual adapters are skipped for the same reason discovery skips them.
func localAddress(addrs []lan.Addr, preferred string, allow func(lan.Addr) bool) net.IP {
	var physical, allowed []net.IP
	for _, addr := range addrs {
		if addr.Virtual || addr.IP.To4() == nil || addr.IP.IsLoopback() {
			continue
		}
		if preferred != "" && lan.SegmentKey(addr) == preferred {
			return addr.IP
		}
		physical = append(physical, addr.IP)
		if allow != nil && allow(addr) {
			allowed = append(allowed, addr.IP)
		}
	}
	candidates := physical
	if len(allowed) > 0 {
		candidates = allowed
	}
	if len(candidates) == 0 {
		return nil
	}
	if len(candidates) > 1 {
		source := routeSource()
		for _, ip := range candidates {
			if ip.Equal(source) {
				return ip
			}
		}
	}
	return candidates[0]
}

// routeSource reports the source address of the default route. The dial sends
// no packet: TEST-NET-1 is only there to make the kernel choose an interface.
func routeSource() net.IP {
	conn, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return nil
	}
	defer conn.Close()
	addr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		return nil
	}
	return addr.IP
}

// physical reports whether remote sits on a physical LAN subnet this machine
// is on. Loopback counts too: a local process can already read the history
// directory, so refusing it would only block a preview on the same Mac.
func (s *Service) physical(remote, local net.IP) bool {
	if remote == nil {
		return false
	}
	if remote.IsLoopback() {
		return local == nil || local.IsLoopback()
	}
	for _, addr := range s.addrs() {
		if addr.Virtual || addr.Net == nil || addr.IP == nil {
			continue
		}
		if (local == nil || local.Equal(addr.IP)) && addr.Net.Contains(remote) {
			return true
		}
	}
	return false
}

func (s *Service) dropSessionLocked(id string) {
	if sess := s.sessions[id]; sess != nil {
		sess.cancelUploads()
		if sess.download != nil && sess.download.cancel != nil {
			sess.download.cancel()
		}
		delete(s.sessions, id)
	}
}

// pruneLocked drops expired tokens, sessions and failure counters.
func (s *Service) pruneLocked(now time.Time) {
	for key, entry := range s.tokens {
		if !entry.expires.After(now) {
			delete(s.tokens, key)
		}
	}
	for key, entry := range s.sessions {
		if now.Sub(entry.lastSeen) >= idleTimeout || !now.Before(entry.expires) {
			s.dropSessionLocked(key)
		}
	}
	for key, entry := range s.failures {
		if now.Sub(entry.at) > failWindow {
			delete(s.failures, key)
		}
	}
}

// redeem trades a code for a session cookie bound to the address that used it.
// The code is spent on first use, so a screenshot of it is worth one scan.
func (s *Service) redeem(code string, ip net.IP, previous string) (string, error) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)

	if entry, ok := s.failures[ip.String()]; ok && entry.count >= failLimit {
		return "", errThrottled
	}
	var matchedKey string
	var matched token
	for key, entry := range s.tokens {
		if subtle.ConstantTimeCompare([]byte(key), []byte(code)) == 1 {
			matchedKey = key
			matched = entry
		}
	}
	if matchedKey == "" || !matched.expires.After(now) {
		failure := s.failures[ip.String()]
		if failure == nil {
			failure = &failures{}
			s.failures[ip.String()] = failure
		}
		failure.count++
		failure.at = now
		return "", errTokenInvalid
	}
	delete(s.tokens, matchedKey)
	if old := s.sessions[previous]; old != nil && old.ip.Equal(ip) {
		s.dropSessionLocked(previous)
	}
	if len(s.sessions) >= maxSessions {
		var oldest string
		var oldestAt time.Time
		for key, session := range s.sessions {
			if oldest == "" || session.lastSeen.Before(oldestAt) {
				oldest, oldestAt = key, session.lastSeen
			}
		}
		s.dropSessionLocked(oldest)
	}
	id, err := randomID()
	if err != nil {
		return "", err
	}
	s.number++
	s.sessions[id] = &session{number: s.number, ip: ip, lastSeen: now, expires: now.Add(lifetime)}
	return id, nil
}

// checkSession accepts a cookie only from the address that created it and
// refreshes the idle timer only for active requests.
func (s *Service) checkSession(id string, ip net.IP, active bool) bool {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.sessions[id]
	if !ok || !entry.ip.Equal(ip) {
		return false
	}
	if now.Sub(entry.lastSeen) >= idleTimeout || !now.Before(entry.expires) {
		s.dropSessionLocked(id)
		return false
	}
	if active {
		entry.lastSeen = now
	}
	return true
}

func randomID() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}
