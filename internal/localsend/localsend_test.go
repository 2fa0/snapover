package localsend

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/2fa0/snapover/internal/identity"
	"github.com/2fa0/snapover/internal/lan"
)

func newTestService(t *testing.T, alias string, port int, pin string, allowText bool, onIncoming func(*IncomingRequest), onTransfer func(TransferEvent), onText ...func(context.Context, TransferEvent) error) (*Service, string) {
	t.Helper()
	dataDir := t.TempDir()
	receiveDir := filepath.Join(dataDir, "recv")
	id, err := identity.LoadOrCreate(dataDir)
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	var textHandler func(context.Context, TransferEvent) error
	if len(onText) > 0 {
		textHandler = onText[0]
	}
	svc := NewService(Options{
		Certificate:      id.TLS,
		Fingerprint:      id.Fingerprint,
		DisableMulticast: true,
		Config: Config{
			Alias:      alias,
			Port:       port,
			PIN:        pin,
			AllowText:  allowText,
			ReceiveDir: receiveDir,
		},
		OnIncoming: onIncoming,
		OnText:     textHandler,
		OnTransfer: onTransfer,
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		svc.Stop()
		cancel()
	})
	if err := svc.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return svc, receiveDir
}

func TestEndToEndFileTransferAndPortFallback(t *testing.T) {
	doneCh := make(chan TransferEvent, 4)
	receiver, recvDir := newTestService(t, "Phone", 54120, "", true, func(req *IncomingRequest) {
		if req.IsTextOnly {
			t.Errorf("expected file request, got text-only")
		}
		req.Decide(DecisionAccept)
	}, func(ev TransferEvent) {
		if ev.State == "complete" {
			doneCh <- ev
		}
	})

	// Starting a second service with the same preferred port should auto-fallback.
	sender, _ := newTestService(t, "Laptop", receiver.ActualPort(), "", true, nil, nil)
	if sender.ActualPort() == receiver.ActualPort() {
		t.Fatalf("expected fallback port, both bound %d", sender.ActualPort())
	}

	srcDir := t.TempDir()
	f1 := filepath.Join(srcDir, "hello.txt")
	f2 := filepath.Join(srcDir, "data.bin")
	empty := filepath.Join(srcDir, "empty.bin")
	p1 := []byte("hello from snapover")
	p2 := bytes.Repeat([]byte{0x42}, 128*1024)
	if err := os.WriteFile(f1, p1, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, p2, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	peer := Peer{
		Info: receiver.SelfInfo(),
		IP:   "127.0.0.1",
	}
	if sent, err := sender.SendFiles(context.Background(), peer, []string{f1, f2, empty}, "", nil); err != nil || sent != 3 {
		t.Fatalf("SendFiles sent %d files: %v", sent, err)
	}

	select {
	case ev := <-doneCh:
		if ev.FileCount != 3 {
			t.Fatalf("expected 3 saved files, got %d", ev.FileCount)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for receiver completion event")
	}

	got1, err := os.ReadFile(filepath.Join(recvDir, "hello.txt"))
	if err != nil || !bytes.Equal(got1, p1) {
		t.Fatalf("hello.txt mismatch: %q err=%v", got1, err)
	}
	got2, err := os.ReadFile(filepath.Join(recvDir, "data.bin"))
	if err != nil || !bytes.Equal(got2, p2) {
		t.Fatalf("data.bin mismatch: len=%d err=%v", len(got2), err)
	}
	if got, err := os.ReadFile(filepath.Join(recvDir, "empty.bin")); err != nil || len(got) != 0 {
		t.Fatalf("empty file: len = %d, err = %v", len(got), err)
	}
}

func TestPINAndRejection(t *testing.T) {
	receiver, _ := newTestService(t, "SecurePhone", 54160, "2468", true, func(req *IncomingRequest) {
		req.Decide(DecisionReject)
	}, nil)
	sender, _ := newTestService(t, "Laptop", 54170, "", true, nil, nil)

	peer := Peer{Info: receiver.SelfInfo(), IP: "127.0.0.1"}

	if err := sender.SendText(context.Background(), peer, "secret", "0000"); !errors.Is(err, ErrPINRequired) {
		t.Fatalf("expected ErrPINRequired for wrong pin, got %v", err)
	}
	if err := sender.SendText(context.Background(), peer, "secret", "2468"); !errors.Is(err, ErrRejected) {
		t.Fatalf("expected ErrRejected when receiver rejects, got %v", err)
	}
}

func TestTextTransferAcceptCopyAndHistory(t *testing.T) {
	doneCh := make(chan TransferEvent, 2)
	receiver, _ := newTestService(t, "Desktop", 54180, "", true, func(req *IncomingRequest) {
		if !req.IsTextOnly || req.TextContent != "https://example.com" {
			t.Errorf("unexpected text request: %+v", req)
		}
		req.Decide(DecisionAcceptCopy)
	}, nil, func(_ context.Context, ev TransferEvent) error {
		doneCh <- ev
		return nil
	})
	sender, _ := newTestService(t, "Phone", 54190, "", true, nil, nil)

	peer := Peer{Info: receiver.SelfInfo(), IP: "127.0.0.1"}
	if err := sender.SendText(context.Background(), peer, "https://example.com", ""); err != nil {
		t.Fatalf("SendText failed: %v", err)
	}

	select {
	case ev := <-doneCh:
		if !ev.IsText || !ev.CopyText || ev.Text != "https://example.com" {
			t.Fatalf("unexpected text transfer event: %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for text event")
	}
}

func TestSendBytesAndRegister(t *testing.T) {
	doneCh := make(chan TransferEvent, 2)
	receiver, recvDir := newTestService(t, "Tablet", 54200, "", true, func(req *IncomingRequest) {
		req.Decide(DecisionAccept)
	}, func(ev TransferEvent) {
		if ev.State == "complete" {
			doneCh <- ev
		}
	})
	sender, _ := newTestService(t, "Desktop", 54210, "", true, nil, nil)

	peer := Peer{Info: receiver.SelfInfo(), IP: "127.0.0.1"}
	if err := sender.registerWithPeer(context.Background(), peer); err != nil {
		t.Fatalf("registerWithPeer: %v", err)
	}
	if len(receiver.Peers()) != 1 || receiver.Peers()[0].Info.Alias != "Desktop" {
		t.Fatalf("expected receiver to register sender, got %+v", receiver.Peers())
	}

	img := []byte("\x89PNG\r\n\x1a\nfake-png-bytes")
	if err := sender.SendBytes(context.Background(), peer, "shot.png", "image/png", img, ""); err != nil {
		t.Fatalf("SendBytes failed: %v", err)
	}
	select {
	case <-doneCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for image event")
	}
	got, err := os.ReadFile(filepath.Join(recvDir, "shot.png"))
	if err != nil || !bytes.Equal(got, img) {
		t.Fatalf("shot.png mismatch: %q err=%v", got, err)
	}
}

func TestTLSUsesSelectedCertificate(t *testing.T) {
	selected, err := identity.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other, err := identity.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(Options{})
	peer := Peer{Info: DeviceInfo{Fingerprint: selected.Fingerprint, Protocol: "https", Port: DefaultPort}, IP: "192.0.2.2"}
	client, err := service.clientFor(peer, false)
	if err != nil {
		t.Fatal(err)
	}
	verify := client.Transport.(*http.Transport).TLSClientConfig.VerifyConnection
	for _, tc := range []struct {
		cert tls.Certificate
		ok   bool
	}{{selected.TLS, true}, {other.TLS, false}} {
		cert, err := x509.ParseCertificate(tc.cert.Certificate[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := verify(tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}); (err == nil) != tc.ok {
			t.Fatalf("expected acceptance %t, got %v", tc.ok, err)
		}
	}
	peer.Info.Protocol = "http"
	if _, err := service.clientFor(peer, false); err == nil {
		t.Fatal("HTTP upload permitted without explicit approval")
	}
}

// LocalSend 1.18.2 and later require a client certificate and advertise a CA
// list our self-signed certificate cannot match, which is what Go drops before
// it would present anything from tls.Config.Certificates.
func TestClientPresentsCertificateWhenReceiverRequiresOne(t *testing.T) {
	receiver, err := identity.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stranger, err := identity.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	acceptable := x509.NewCertPool()
	acceptable.AddCert(stranger.Certificate)

	received := make(chan []byte, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var leaf []byte
		if certs := r.TLS.PeerCertificates; len(certs) > 0 {
			leaf = certs[0].Raw
		}
		received <- leaf
		w.WriteHeader(http.StatusNoContent)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{receiver.TLS}, ClientAuth: tls.RequireAnyClientCert, ClientCAs: acceptable}
	server.StartTLS()
	defer server.Close()

	sender, err := identity.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(Options{Certificate: sender.TLS, Fingerprint: sender.Fingerprint, DisableMulticast: true})
	_, portText, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "https://"))
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	client, err := service.clientFor(Peer{
		Info: DeviceInfo{Fingerprint: receiver.Fingerprint, Protocol: "https", Port: port},
		IP:   "127.0.0.1",
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	resp, err := client.Get(client.baseURL + "/api/localsend/v2/info")
	if err != nil {
		t.Fatalf("receiver that requires a client certificate refused the connection: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	// Certificates alone cannot answer that request: Go drops a certificate the
	// advertised CA list does not cover, so the first response never arrives.
	naive := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{sender.TLS}, InsecureSkipVerify: true}}}
	defer naive.CloseIdleConnections()
	if resp, err := naive.Get(server.URL); err == nil {
		resp.Body.Close()
		t.Fatal("receiver accepted a handshake that dropped the requested certificate")
	}
	if leaf := <-received; !bytes.Equal(leaf, sender.TLS.Certificate[0]) {
		t.Fatal("receiver did not get the sender certificate")
	}
}

func TestPhysicalAddressUsesMatchingSubnet(t *testing.T) {
	physical := net.ParseIP("192.0.2.2")
	virtual := net.ParseIP("198.51.100.2")
	_, lanSubnet, _ := net.ParseCIDR("192.0.2.0/24")
	_, vpnSubnet, _ := net.ParseCIDR("198.51.100.0/24")
	addrs := []lan.Addr{{IP: physical, Net: lanSubnet}, {IP: virtual, Net: vpnSubnet, Virtual: true}}
	if ip := physicalAddr(nil, net.ParseIP("192.0.2.9"), addrs); !ip.Equal(physical) {
		t.Fatalf("physical address = %v", ip)
	}
	if ip := physicalAddr(virtual, net.ParseIP("192.0.2.9"), addrs); ip != nil {
		t.Fatalf("accepted virtual ingress: %v", ip)
	}
	if ip := physicalAddr(nil, net.ParseIP("198.51.100.9"), addrs); ip != nil {
		t.Fatalf("selected virtual egress: %v", ip)
	}
}

func TestPartialAcceptanceCountsOnlyUploadedFiles(t *testing.T) {
	received := make(chan string, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/localsend/v2/prepare-upload", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(PrepareUploadResponse{SessionID: "session", Files: map[string]string{"2": "accepted"}})
	})
	mux.HandleFunc("POST /api/localsend/v2/upload", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.URL.Query().Get("fileId") != "2" || r.URL.Query().Get("token") != "accepted" {
			t.Error("uploaded an unaccepted file")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		received <- string(body)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	host, portText, _ := net.SplitHostPort(server.Listener.Addr().String())
	port, _ := strconv.Atoi(portText)
	peer := Peer{IP: host, Info: DeviceInfo{Protocol: "http", Port: port}, AllowHTTP: true}
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "first.txt"), filepath.Join(dir, "second.txt")}
	for i, content := range []string{"skipped", "received"} {
		if err := os.WriteFile(paths[i], []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	service := NewService(Options{DisableMulticast: true})
	sent, err := service.SendFiles(t.Context(), peer, paths, "", nil)
	if err != nil || sent != 1 {
		t.Fatalf("sent = %d, err = %v", sent, err)
	}
	select {
	case got := <-received:
		if got != "received" {
			t.Fatalf("uploaded %q, want second file", got)
		}
	default:
		t.Fatal("no upload was received")
	}
}

func TestInlineTextWaitsForDeliveryAndLongTextUploadsAsFile(t *testing.T) {
	deliveryErr := errors.New("history is full")
	receiver, receiveDir := newTestService(t, "Receiver", 54220, "", true, func(req *IncomingRequest) {
		req.Decide(DecisionAccept)
	}, nil, func(context.Context, TransferEvent) error {
		return deliveryErr
	})
	peer := Peer{Info: receiver.SelfInfo(), IP: "127.0.0.1"}
	sender := NewService(Options{DisableMulticast: true})
	if err := sender.SendText(t.Context(), peer, "short message", ""); err == nil {
		t.Fatal("reported success without delivering the message")
	}

	message := strings.Repeat("a", maxJSONBodyBytes+1)
	if err := sender.SendText(t.Context(), peer, message, ""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(receiveDir, "message.txt"))
	if err != nil || string(data) != message {
		t.Fatalf("received %d out of %d bytes, err = %v", len(data), len(message), err)
	}
}

func TestFileFailureReleasesSessionAndBatchKeepsReceiveDirectory(t *testing.T) {
	nextDir := t.TempDir()
	receiver, oldDir := newTestService(t, "Receiver", 54240, "", true, func(req *IncomingRequest) {
		req.Decide(DecisionAccept)
	}, nil)
	peer := Peer{Info: receiver.SelfInfo(), IP: "127.0.0.1"}
	sender := NewService(Options{DisableMulticast: true})
	config := receiver.configSnapshot()
	config.ReceiveDir = filepath.Join(t.TempDir(), "regular-file")
	if err := os.WriteFile(config.ReceiveDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	receiver.UpdateConfig(config)
	if err := sender.SendBytes(t.Context(), peer, "file.bin", "application/octet-stream", []byte("data"), ""); err == nil {
		t.Fatal("reported success for unavailable receive directory")
	}
	config.ReceiveDir = oldDir
	receiver.UpdateConfig(config)
	files := map[string]FileMetadata{
		"1": {ID: "1", FileName: "first.bin", Size: 1},
		"2": {ID: "2", FileName: "second.bin", Size: 1},
	}
	client, err := sender.clientFor(peer, false)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	prepared, err := sender.prepareUpload(t.Context(), client, files, "")
	if err != nil {
		t.Fatalf("new batch was blocked after previous failure: %v", err)
	}
	config.ReceiveDir = nextDir
	receiver.UpdateConfig(config)
	for _, id := range []string{"1", "2"} {
		if err := client.uploadStream(t.Context(), prepared.SessionID, id, prepared.Files[id], strings.NewReader(id), 1, nil); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(oldDir, files[id].FileName))
		if err != nil || string(data) != id {
			t.Fatalf("file %s did not use the initial receive folder: %v", id, err)
		}
	}
	if err := sender.SendBytes(t.Context(), peer, "next.bin", "application/octet-stream", []byte("next"), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(nextDir, "next.bin")); err != nil {
		t.Fatal(err)
	}
}

func TestIdleSessionExpires(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx, cancelSession := context.WithCancel(ctx)
	defer cancelSession()
	service := NewService(Options{})
	session := &uploadSession{id: "idle", lastActive: time.Now().Add(-time.Minute), ctx: ctx, cancel: cancelSession}
	service.activeSession = session
	service.expireSession(session, time.Millisecond)
	if service.activeSession != nil || session.ctx.Err() == nil {
		t.Fatal("idle session retained the receive slot")
	}
}

func TestPINRateLimitAndStopReset(t *testing.T) {
	svc, _ := newTestService(t, "PINHost", 54260, "2468", true, func(req *IncomingRequest) {
		req.Decide(DecisionAccept)
	}, nil)
	svc.mu.Lock()
	svc.running = true
	svc.mu.Unlock()

	postPrepare := func(remoteIP, pin string) int {
		t.Helper()
		body := `{"info":{"alias":"S","fingerprint":"fp-sender","port":53317,"protocol":"https"},"files":{"1":{"id":"1","fileName":"a.txt","size":1,"fileType":"text/plain","preview":"a"}}}`
		req := httptest.NewRequest(http.MethodPost, "/api/localsend/v2/prepare-upload?pin="+pin, strings.NewReader(body))
		req.RemoteAddr = remoteIP + ":50000"
		rec := httptest.NewRecorder()
		svc.handlePrepareUpload(rec, req)
		return rec.Code
	}

	for i := 0; i < pinFailLimit; i++ {
		if got := postPrepare("192.0.2.10", "0000"); got != http.StatusUnauthorized {
			t.Fatalf("attempt %d: got %d, want 401", i+1, got)
		}
	}
	if got := postPrepare("192.0.2.10", "2468"); got != http.StatusTooManyRequests {
		t.Fatalf("throttled IP with valid PIN: got %d, want 429", got)
	}

	// Another IP is unaffected and a valid PIN clears its prior failures.
	for i := 0; i < pinFailLimit-1; i++ {
		if got := postPrepare("192.0.2.11", "0000"); got != http.StatusUnauthorized {
			t.Fatalf("other IP attempt %d: got %d, want 401", i+1, got)
		}
	}
	svc.onText = func(context.Context, TransferEvent) error { return nil }
	if got := postPrepare("192.0.2.11", "2468"); got != http.StatusNoContent {
		t.Fatalf("other IP valid PIN: got %d, want 204", got)
	}
	svc.pinMu.Lock()
	_, exists := svc.pinFailures["192.0.2.11"]
	svc.pinMu.Unlock()
	if exists {
		t.Fatal("expected success to clear failure counter for IP")
	}

	// Stop clears all PIN failure state.
	svc.Stop()
	svc.pinMu.Lock()
	remaining, global := len(svc.pinFailures), svc.pinGlobalFails.count
	svc.pinMu.Unlock()
	if remaining != 0 || global != 0 {
		t.Fatalf("expected Stop to clear PIN failure counters, got map=%d global=%d", remaining, global)
	}

	// Global limit throttles across distinct IPs.
	for i := 0; i < pinFailGlobalLimit; i++ {
		svc.recordPINFailure(fmt.Sprintf("198.51.100.%d", i), time.Now())
	}
	if got := postPrepare("203.0.113.5", "2468"); got != http.StatusTooManyRequests {
		t.Fatalf("global throttle: got %d, want 429", got)
	}
}

func TestPrepareUploadLimitsAndUploadMaxSize(t *testing.T) {
	svc, _ := newTestService(t, "LimitHost", 54280, "", true, func(req *IncomingRequest) {
		req.Decide(DecisionAccept)
	}, nil)

	// Too many files rejected with 400.
	files := make(map[string]FileMetadata, maxPrepareFiles+1)
	for i := 0; i <= maxPrepareFiles; i++ {
		id := strconv.Itoa(i)
		files[id] = FileMetadata{ID: id, FileName: id + ".bin", Size: 1}
	}
	payload, _ := json.Marshal(PrepareUploadRequest{
		Info:  DeviceInfo{Alias: "S", Fingerprint: "fp-s", Port: DefaultPort, Protocol: "https"},
		Files: files,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/localsend/v2/prepare-upload", bytes.NewReader(payload))
	req.RemoteAddr = "192.0.2.20:50000"
	rec := httptest.NewRecorder()
	svc.handlePrepareUpload(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("too many files: got %d, want 400", rec.Code)
	}

	// Single file exceeding MaxFileSize rejected in prepare-upload with 413.
	cfg := svc.configSnapshot()
	cfg.MaxFileSize = 10
	svc.UpdateConfig(cfg)
	payload, _ = json.Marshal(PrepareUploadRequest{
		Info:  DeviceInfo{Alias: "S", Fingerprint: "fp-s", Port: DefaultPort, Protocol: "https"},
		Files: map[string]FileMetadata{"1": {ID: "1", FileName: "big.bin", Size: 11}},
	})
	req = httptest.NewRequest(http.MethodPost, "/api/localsend/v2/prepare-upload", bytes.NewReader(payload))
	req.RemoteAddr = "192.0.2.20:50000"
	rec = httptest.NewRecorder()
	svc.handlePrepareUpload(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize prepare: got %d, want 413", rec.Code)
	}

	// File prepared within limit, then MaxFileSize lowered before upload -> 413 and session released.
	payload, _ = json.Marshal(PrepareUploadRequest{
		Info:  DeviceInfo{Alias: "S", Fingerprint: "fp-s", Port: DefaultPort, Protocol: "https"},
		Files: map[string]FileMetadata{"1": {ID: "1", FileName: "mid.bin", Size: 8}},
	})
	req = httptest.NewRequest(http.MethodPost, "/api/localsend/v2/prepare-upload", bytes.NewReader(payload))
	req.RemoteAddr = "192.0.2.20:50000"
	rec = httptest.NewRecorder()
	svc.handlePrepareUpload(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("prepare mid.bin: got %d, want 200", rec.Code)
	}
	var prep PrepareUploadResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &prep); err != nil {
		t.Fatal(err)
	}
	cfg.MaxFileSize = 4
	svc.UpdateConfig(cfg)
	up := httptest.NewRequest(http.MethodPost, "/api/localsend/v2/upload?sessionId="+prep.SessionID+"&fileId=1&token="+prep.Files["1"], strings.NewReader("12345678"))
	up.RemoteAddr = "192.0.2.20:50000"
	rec = httptest.NewRecorder()
	svc.handleUpload(rec, up)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize upload: got %d, want 413", rec.Code)
	}
	svc.sessionMu.Lock()
	active := svc.activeSession
	svc.sessionMu.Unlock()
	if active != nil {
		t.Fatal("expected active session to be released after oversize upload")
	}
}

func TestUpsertPeerHardening(t *testing.T) {
	svc, _ := newTestService(t, "Self", 54300, "", true, nil, nil)
	ctx := t.Context()

	httpsFP := strings.Repeat("A", 64)
	longAlias := "A\x00\n\x1b" + strings.Repeat("桌", maxPeerFieldRunes+10)
	longModel := "M\r\t\x7f" + strings.Repeat("x", maxPeerFieldRunes+10)
	if !svc.upsertPeer(ctx, Peer{
		Info: DeviceInfo{
			Alias:       longAlias,
			DeviceModel: longModel,
			Fingerprint: httpsFP,
			Port:        DefaultPort,
			Protocol:    "https",
		},
		IP:       "192.0.2.5",
		LastSeen: time.Now(),
	}) {
		t.Fatal("failed to insert https peer")
	}
	got := svc.Peers()[0]
	if strings.ContainsAny(got.Info.Alias, "\x00\n\x1b") || utf8.RuneCountInString(got.Info.Alias) > maxPeerFieldRunes {
		t.Fatalf("alias not sanitized/truncated: %q", got.Info.Alias)
	}
	if strings.ContainsAny(got.Info.DeviceModel, "\r\t\x7f") || utf8.RuneCountInString(got.Info.DeviceModel) > maxPeerFieldRunes {
		t.Fatalf("deviceModel not sanitized/truncated: %q", got.Info.DeviceModel)
	}

	// HTTP must not overwrite an existing HTTPS entry with the same fingerprint.
	if svc.upsertPeer(ctx, Peer{
		Info: DeviceInfo{
			Alias:       "EvilHTTP",
			Fingerprint: strings.ToLower(httpsFP),
			Port:        DefaultPort,
			Protocol:    "http",
		},
		IP:       "192.0.2.6",
		LastSeen: time.Now().Add(time.Minute),
	}) {
		t.Fatal("http peer overwrote existing https peer")
	}
	if svc.Peers()[0].Info.Protocol != "https" || svc.Peers()[0].IP != "192.0.2.5" {
		t.Fatalf("https peer was modified: %+v", svc.Peers()[0])
	}

	// Fill up to maxPeers; adding one more should evict the oldest by LastSeen.
	base := time.Now().Add(-time.Hour)
	svc.mu.Lock()
	svc.peers = make(map[string]Peer, maxPeers)
	svc.mu.Unlock()
	for i := 0; i < maxPeers; i++ {
		if !svc.upsertPeer(ctx, Peer{
			Info: DeviceInfo{
				Alias:       fmt.Sprintf("p%03d", i),
				Fingerprint: fmt.Sprintf("%064x", i+1),
				Port:        DefaultPort,
				Protocol:    "https",
			},
			IP:       "192.0.2.10",
			LastSeen: base.Add(time.Duration(i) * time.Second),
		}) {
			t.Fatalf("insert peer %d failed", i)
		}
	}
	newestFP := fmt.Sprintf("%064x", maxPeers+1)
	if !svc.upsertPeer(ctx, Peer{
		Info: DeviceInfo{
			Alias:       "newest",
			Fingerprint: newestFP,
			Port:        DefaultPort,
			Protocol:    "https",
		},
		IP:       "192.0.2.99",
		LastSeen: base.Add(time.Hour),
	}) {
		t.Fatal("expected new peer to evict oldest when full")
	}
	peers := svc.Peers()
	if len(peers) != maxPeers {
		t.Fatalf("peer count = %d, want %d", len(peers), maxPeers)
	}
	svc.mu.RLock()
	_, hasOldest := svc.peers[fmt.Sprintf("%064x", 1)]
	_, hasNewest := svc.peers[newestFP]
	svc.mu.RUnlock()
	if hasOldest || !hasNewest {
		t.Fatalf("eviction wrong: hasOldest=%v hasNewest=%v", hasOldest, hasNewest)
	}
}
