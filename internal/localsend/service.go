package localsend

import (
	"context"
	"crypto/tls"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/net/ipv4"
)

const (
	maxPeers          = 128
	maxPeerFieldRunes = 64
)

type pinFailure struct {
	count int
	at    time.Time
}

// Config holds the runtime LocalSend compatibility settings.
type Config struct {
	Alias       string
	Port        int
	PIN         string
	RequirePIN  bool
	AllowText   bool
	ReceiveDir  string
	MaxFileSize int64
}

// Options wires dependencies for Service.
type Options struct {
	Certificate tls.Certificate
	Fingerprint string
	Config      Config
	Log         *slog.Logger
	OnPeers     func()
	OnIncoming  func(*IncomingRequest)
	OnText      func(context.Context, TransferEvent) error
	OnTransfer  func(TransferEvent)
	// DisableMulticast disables UDP multicast (useful in unit tests).
	DisableMulticast bool
}

// Service manages the LocalSend HTTPS server, UDP multicast discovery, and peer list.
type Service struct {
	cert             tls.Certificate
	fingerprint      string
	log              *slog.Logger
	onPeers          func()
	onIncoming       func(*IncomingRequest)
	onText           func(context.Context, TransferEvent) error
	onTransfer       func(TransferEvent)
	disableMulticast bool
	discoveryReplies chan struct{}
	lifecycle        sync.Mutex

	mu         sync.RWMutex
	cfg        Config
	running    bool
	actualPort int
	ctx        context.Context
	cancel     context.CancelFunc
	server     *http.Server
	listener   net.Listener
	peers      map[string]Peer

	sessionMu      sync.Mutex
	pendingConfirm *IncomingRequest
	activeSession  *uploadSession

	pinMu          sync.Mutex
	pinFailures    map[string]*pinFailure
	pinGlobalFails pinFailure

	multicastMu     sync.Mutex
	multicastPC     *ipv4.PacketConn
	multicastGroup  *net.UDPAddr
	multicastJoined map[string]bool
}

// NewService creates a stopped LocalSend service.
func NewService(opts Options) *Service {
	if opts.Config.Port <= 0 {
		opts.Config.Port = DefaultPort
	}
	return &Service{
		cert:             opts.Certificate,
		fingerprint:      opts.Fingerprint,
		log:              opts.Log,
		onPeers:          opts.OnPeers,
		onIncoming:       opts.OnIncoming,
		onText:           opts.OnText,
		onTransfer:       opts.OnTransfer,
		disableMulticast: opts.DisableMulticast,
		discoveryReplies: make(chan struct{}, 8),
		cfg:              opts.Config,
		peers:            make(map[string]Peer),
		pinFailures:      make(map[string]*pinFailure),
	}
}

// Start binds the HTTPS listener and starts LAN multicast discovery.
func (s *Service) Start(parent context.Context) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil
	}
	preferredPort := s.cfg.Port
	ctx, cancel := context.WithCancel(parent)
	s.ctx = ctx
	s.cancel = cancel
	s.mu.Unlock()

	if err := s.startServer(ctx, preferredPort); err != nil {
		cancel()
		return err
	}

	s.mu.Lock()
	s.running = true
	server, listener := s.server, s.listener
	s.mu.Unlock()

	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	go func() {
		if err := server.Serve(listener); err != nil && ctx.Err() == nil && err != http.ErrServerClosed {
			s.logWarn("LocalSend HTTPS 服务异常退出", "err", err)
		}
	}()

	if !s.disableMulticast {
		s.startMulticast(ctx)
		go func() {
			s.sendMulticast(true)
			ticker := time.NewTicker(45 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					s.rejoinMulticast()
					s.prunePeers()
				}
			}
		}()
	}
	return nil
}

// Stop shuts down the HTTPS listener, multicast sockets, and active sessions.
func (s *Service) Stop() {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	cancel := s.cancel
	listener := s.listener
	s.listener, s.server = nil, nil
	s.actualPort = 0
	s.peers = make(map[string]Peer)
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	if listener != nil {
		_ = listener.Close()
	}

	s.sessionMu.Lock()
	if s.activeSession != nil {
		s.activeSession.cancel()
		s.activeSession = nil
	}
	s.pendingConfirm = nil
	s.sessionMu.Unlock()

	s.pinMu.Lock()
	s.pinFailures = make(map[string]*pinFailure)
	s.pinGlobalFails = pinFailure{}
	s.pinMu.Unlock()

	if s.onPeers != nil {
		s.onPeers()
	}
}

// Running reports whether the LocalSend service is currently active.
func (s *Service) Running() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.running
}

// ActualPort returns the TCP port currently bound (0 when stopped).
func (s *Service) ActualPort() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.actualPort
}

// UpdateConfig updates mutable runtime fields (alias, PIN, allowText, receiveDir).
// Changing the port requires a Stop + Start cycle.
func (s *Service) UpdateConfig(cfg Config) {
	s.mu.Lock()
	oldAlias := s.cfg.Alias
	if cfg.Port <= 0 {
		cfg.Port = DefaultPort
	}
	s.cfg = cfg
	running := s.running
	s.mu.Unlock()

	if running && !s.disableMulticast && strings.TrimSpace(oldAlias) != strings.TrimSpace(cfg.Alias) {
		go s.sendMulticast(false)
	}
}

// Refresh broadcasts a fresh discovery announcement and prunes stale peers.
func (s *Service) Refresh() {
	if !s.Running() {
		return
	}
	s.prunePeers()
	if !s.disableMulticast {
		go func() {
			s.rejoinMulticast()
			s.sendMulticast(true)
		}()
	}
}

// Peers returns a sorted snapshot of discovered LocalSend peers.
func (s *Service) Peers() []Peer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sortedPeersLocked()
}

// SelfInfo returns this device's LocalSend DeviceInfo.
func (s *Service) SelfInfo() DeviceInfo {
	s.mu.RLock()
	alias := strings.TrimSpace(s.cfg.Alias)
	port := s.actualPort
	if port <= 0 {
		port = s.cfg.Port
	}
	s.mu.RUnlock()
	if alias == "" {
		alias = "Snapover"
	}
	return DeviceInfo{
		Alias:       alias,
		Version:     ProtocolVersion,
		DeviceModel: defaultDeviceModel(),
		DeviceType:  "desktop",
		Fingerprint: s.fingerprint,
		Port:        port,
		Protocol:    "https",
		Download:    false,
	}
}

func (s *Service) configSnapshot() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func sanitizePeerLabel(s string, maxRunes int) string {
	var b strings.Builder
	b.Grow(len(s))
	n := 0
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		if n >= maxRunes {
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

func (s *Service) upsertPeer(ctx context.Context, peer Peer) bool {
	peer.Info.Alias = sanitizePeerLabel(peer.Info.Alias, maxPeerFieldRunes)
	peer.Info.DeviceModel = sanitizePeerLabel(peer.Info.DeviceModel, maxPeerFieldRunes)
	s.mu.Lock()
	if !s.running || ctx.Err() != nil || peer.Info.Port < 1 || peer.Info.Port > 65535 ||
		(peer.Info.Protocol != "http" && peer.Info.Protocol != "https") {
		s.mu.Unlock()
		return false
	}
	if peer.Info.Protocol == "https" {
		peer.Info.Fingerprint = normalizeFingerprint(peer.Info.Fingerprint)
	} else if norm := normalizeFingerprint(peer.Info.Fingerprint); norm != "" {
		peer.Info.Fingerprint = norm
	}
	if peer.Info.Fingerprint == "" || peer.Info.Fingerprint == s.fingerprint {
		s.mu.Unlock()
		return false
	}
	if existing, known := s.peers[peer.Info.Fingerprint]; known {
		if existing.Info.Protocol == "https" && peer.Info.Protocol == "http" {
			s.mu.Unlock()
			return false
		}
	} else if len(s.peers) >= maxPeers {
		var oldestKey string
		var oldestSeen time.Time
		first := true
		for k, p := range s.peers {
			if first || p.LastSeen.Before(oldestSeen) {
				oldestKey, oldestSeen = k, p.LastSeen
				first = false
			}
		}
		if oldestKey != "" {
			delete(s.peers, oldestKey)
		}
	}
	s.peers[peer.Info.Fingerprint] = peer
	s.mu.Unlock()
	if s.onPeers != nil {
		s.onPeers()
	}
	return true
}

func (s *Service) prunePeers() {
	cutoff := time.Now().Add(-peerTTL)
	s.mu.Lock()
	changed := false
	for k, p := range s.peers {
		if p.LastSeen.Before(cutoff) {
			delete(s.peers, k)
			changed = true
		}
	}
	s.mu.Unlock()
	if changed && s.onPeers != nil {
		s.onPeers()
	}
}

func (s *Service) sortedPeersLocked() []Peer {
	list := make([]Peer, 0, len(s.peers))
	for _, p := range s.peers {
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool {
		ni, nj := strings.ToLower(list[i].DisplayName()), strings.ToLower(list[j].DisplayName())
		if ni != nj {
			return ni < nj
		}
		return list[i].IP < list[j].IP
	})
	return list
}

func (s *Service) emitTransfer(ev TransferEvent) {
	if s.onTransfer != nil {
		s.onTransfer(ev)
	}
}

func (s *Service) logWarn(msg string, args ...any) {
	if s.log != nil {
		s.log.Warn(msg, args...)
	}
}
