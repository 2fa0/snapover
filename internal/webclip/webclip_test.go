package webclip

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/2fa0/snapover/internal/lan"
)

func TestHomeScreenAssets(t *testing.T) {
	s := testService(t, &fakeSource{})
	const phone = "192.168.1.8"
	page := get(s, "/", phone)
	if !strings.Contains(page.Header().Get("Content-Security-Policy"), "manifest-src 'self'") ||
		!strings.Contains(page.Body.String(), "href=\"/manifest.webmanifest\"") ||
		!strings.Contains(page.Body.String(), "href=\"/icon-180.png\"") {
		t.Fatal("missing home screen links or policy")
	}
	rec := get(s, "/manifest.webmanifest", phone)
	var manifest struct {
		StartURL string `json:"start_url"`
		Display  string
		Icons    []struct{ Src, Sizes string }
	}
	if rec.Header().Get("Content-Type") != "application/manifest+json" ||
		json.Unmarshal(rec.Body.Bytes(), &manifest) != nil || manifest.StartURL != "/" ||
		manifest.Display != "standalone" || len(manifest.Icons) != 2 {
		t.Fatalf("invalid manifest: %s", rec.Body)
	}
	for _, size := range []int{180, 192, 512} {
		path := fmt.Sprintf("/icon-%d.png", size)
		icon := get(s, path, phone)
		cfg, err := png.DecodeConfig(icon.Body)
		if err != nil || cfg.Width != size || cfg.Height != size {
			t.Fatalf("invalid icon %s: %v", path, err)
		}
	}
	if get(s, "/manifest.webmanifest", "192.168.2.8").Code != http.StatusForbidden {
		t.Fatal("manifest accessible outside LAN")
	}
}

type fakeSource struct {
	items []Item
	text  map[string]string
	thumb map[string][]byte
	image map[string][]byte
	files map[string][]File
}

func (f *fakeSource) Items(limit int) []Item {
	if limit > 0 && len(f.items) > limit {
		return f.items[:limit]
	}
	return f.items
}

func (f *fakeSource) Text(id string) (string, error) {
	if text, ok := f.text[id]; ok {
		return text, nil
	}
	return "", os.ErrNotExist
}

func (f *fakeSource) Thumb(id string) ([]byte, error) {
	if data, ok := f.thumb[id]; ok {
		return data, nil
	}
	return nil, os.ErrNotExist
}

func (f *fakeSource) Image(id string) ([]byte, error) {
	if data, ok := f.image[id]; ok {
		return data, nil
	}
	return nil, os.ErrNotExist
}

func (f *fakeSource) Files(id string) ([]File, error) {
	if files, ok := f.files[id]; ok {
		return files, nil
	}
	return nil, os.ErrNotExist
}

func testService(t *testing.T, source Source) *Service {
	t.Helper()
	service := New(Options{Source: source, Lang: func() string { return "zh" }})
	_, network, err := net.ParseCIDR("192.168.1.0/24")
	if err != nil {
		t.Fatal(err)
	}
	service.addrs = func() []lan.Addr {
		return []lan.Addr{{Name: "en0", IP: net.ParseIP("192.168.1.5"), Net: network}}
	}
	return service
}

func serve(service *Service, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	service.handler().ServeHTTP(rec, req)
	return rec
}

func get(service *Service, target, remote string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Host = "192.168.1.5:53350"
	req.RemoteAddr = net.JoinHostPort(remote, "50000")
	return serve(service, req)
}

// redeemCode posts one code from remote and reports the status.
func redeemCode(service *Service, code, remote string) *httptest.ResponseRecorder {
	body := strings.NewReader(`{"t":"` + code + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/session", body)
	req.Host = "192.168.1.5:53350"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Snapover", "1")
	req.RemoteAddr = net.JoinHostPort(remote, "50000")
	return serve(service, req)
}

// redeem issues a code and trades it for a session cookie from remote.
func redeem(t *testing.T, service *Service, remote string) *http.Cookie {
	t.Helper()
	rec := redeemCode(service, service.IssueToken(), remote)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("redeem status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == service.cookieName() {
			return cookie
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func authed(t *testing.T, service *Service, cookie *http.Cookie, target, remote string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Host = "192.168.1.5:53350"
	req.RemoteAddr = net.JoinHostPort(remote, "50000")
	req.AddCookie(cookie)
	return serve(service, req)
}

func TestPageServesWithoutSession(t *testing.T) {
	service := testService(t, &fakeSource{})
	rec := get(service, "/", "192.168.1.20")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	page := rec.Body.String()
	if !strings.Contains(page, `lang="zh"`) {
		t.Fatal("page did not get the app language")
	}
	if strings.Contains(page, pageLangPlaceholder) {
		t.Fatal("language placeholder was left in the page")
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("cache-control = %q", got)
	}
	if got := rec.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") {
		t.Fatalf("content-security-policy = %q", got)
	}
}

func TestPageCarriesTheAppLanguage(t *testing.T) {
	service := testService(t, &fakeSource{})
	service.lang = func() string { return "en" }
	if rec := get(service, "/", "192.168.1.20"); !strings.Contains(rec.Body.String(), `lang="en"`) {
		t.Fatal("page did not follow the English setting")
	}
}

func TestUnknownPathAndMethod(t *testing.T) {
	service := testService(t, &fakeSource{})
	if rec := get(service, "/missing", "192.168.1.20"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown path status = %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/items", nil)
	req.Host = "192.168.1.5:53350"
	req.RemoteAddr = "192.168.1.20:50000"
	if rec := serve(service, req); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method status = %d", rec.Code)
	}
}

func TestItemsRequireSession(t *testing.T) {
	service := testService(t, &fakeSource{})
	if rec := get(service, "/api/items", "192.168.1.20"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestTokenIsSingleUse(t *testing.T) {
	service := testService(t, &fakeSource{})
	code := service.IssueToken()
	if rec := redeemCode(service, code, "192.168.1.20"); rec.Code != http.StatusNoContent {
		t.Fatalf("first use status = %d", rec.Code)
	}
	if rec := redeemCode(service, code, "192.168.1.20"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("second use status = %d, want 401", rec.Code)
	}
	// A code spent from one phone cannot be replayed from another host either.
	if rec := redeemCode(service, code, "192.168.1.99"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("other host status = %d, want 401", rec.Code)
	}
}

func TestExpiredTokenRejected(t *testing.T) {
	service := testService(t, &fakeSource{})
	now := time.Now()
	service.now = func() time.Time { return now }
	code := service.IssueToken()
	now = now.Add(tokenTTL + time.Second)
	if rec := redeemCode(service, code, "192.168.1.20"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestSessionStaysOnItsAddress(t *testing.T) {
	service := testService(t, &fakeSource{items: []Item{{ID: "a", Kind: "text", Title: "t"}}})
	cookie := redeem(t, service, "192.168.1.20")
	if rec := authed(t, service, cookie, "/api/items", "192.168.1.20"); rec.Code != http.StatusOK {
		t.Fatalf("own address status = %d", rec.Code)
	}
	if rec := authed(t, service, cookie, "/api/items", "192.168.1.21"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("other address status = %d, want 401", rec.Code)
	}
}

func TestSessionExpiresWhenIdle(t *testing.T) {
	service := testService(t, &fakeSource{})
	now := time.Now()
	service.now = func() time.Time { return now }
	cookie := redeem(t, service, "192.168.1.20")
	now = now.Add(idleTimeout + time.Second)
	if rec := authed(t, service, cookie, "/api/items", "192.168.1.20"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired session status = %d, want 401", rec.Code)
	}
}

func TestSessionStopsAfterLifetime(t *testing.T) {
	service := testService(t, &fakeSource{})
	now := time.Now()
	expires := now.Add(lifetime)
	service.now = func() time.Time { return now }
	cookie := redeem(t, service, "192.168.1.20")
	// Keep making active requests until just before the absolute cap.
	for i := 0; now.Add(idleTimeout - time.Minute).Before(expires); i++ {
		now = now.Add(idleTimeout - time.Minute)
		if rec := authed(t, service, cookie, "/api/items", "192.168.1.20"); rec.Code != http.StatusOK {
			t.Fatalf("poll %d status = %d", i, rec.Code)
		}
	}
	now = expires
	if rec := authed(t, service, cookie, "/api/items", "192.168.1.20"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old session status = %d, want 401", rec.Code)
	}
}

func TestBadTokenThrottles(t *testing.T) {
	service := testService(t, &fakeSource{})
	for i := 0; i < failLimit; i++ {
		if rec := redeemCode(service, "nope", "192.168.1.20"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("bad code status = %d, want 401", rec.Code)
		}
	}
	if rec := redeemCode(service, service.IssueToken(), "192.168.1.20"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("throttled status = %d, want 429", rec.Code)
	}
	// Another address is unaffected by that phone's failures.
	if rec := redeemCode(service, service.IssueToken(), "192.168.1.21"); rec.Code != http.StatusNoContent {
		t.Fatalf("other address status = %d", rec.Code)
	}
}

func TestNonPhysicalAddressRejected(t *testing.T) {
	service := testService(t, &fakeSource{})
	if rec := get(service, "/", "10.0.0.9"); rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestItemsAndContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.pdf")
	if err := os.WriteFile(path, []byte("pdf-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	source := &fakeSource{
		items: []Item{{ID: "one", Kind: "text", Title: "hello", At: 1}},
		text:  map[string]string{"one": "hello"},
		thumb: map[string][]byte{"img": []byte("thumb-png")},
		image: map[string][]byte{"img": []byte("full-png")},
		files: map[string][]File{"doc": {{Name: "report.pdf", Size: 9, Path: path}}},
	}
	service := testService(t, source)
	cookie := redeem(t, service, "192.168.1.20")

	rec := authed(t, service, cookie, "/api/items", "192.168.1.20")
	var listing struct {
		Items []Item `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listing); err != nil || len(listing.Items) != 1 || listing.Items[0].ID != "one" {
		t.Fatalf("items = %s, err = %v", rec.Body.String(), err)
	}

	rec = authed(t, service, cookie, "/api/text/one", "192.168.1.20")
	var text struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &text); err != nil || text.Text != "hello" {
		t.Fatalf("text = %s, err = %v", rec.Body.String(), err)
	}

	rec = authed(t, service, cookie, "/api/thumb/img", "192.168.1.20")
	if rec.Code != http.StatusOK || rec.Body.String() != "thumb-png" || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("thumb = %q status %d", rec.Body.String(), rec.Code)
	}

	rec = authed(t, service, cookie, "/api/image/img", "192.168.1.20")
	if rec.Code != http.StatusOK || rec.Body.String() != "full-png" {
		t.Fatalf("image = %q status %d", rec.Body.String(), rec.Code)
	}
	if got := rec.Header().Get("Content-Disposition"); got != "" {
		t.Fatalf("inline image set a disposition: %q", got)
	}

	rec = authed(t, service, cookie, "/api/image/img?download=1", "192.168.1.20")
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, "attachment") {
		t.Fatalf("download image disposition = %q", got)
	}

	rec = authed(t, service, cookie, "/api/files/doc", "192.168.1.20")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "report.pdf") {
		t.Fatalf("files = %s status %d", rec.Body.String(), rec.Code)
	}

	rec = authed(t, service, cookie, "/api/file/doc/0", "192.168.1.20")
	if rec.Code != http.StatusOK {
		t.Fatalf("file status = %d", rec.Code)
	}
	body, err := io.ReadAll(rec.Result().Body)
	if err != nil || string(body) != "pdf-bytes" {
		t.Fatalf("file body = %q, err = %v", body, err)
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, "attachment") || !strings.Contains(got, "report.pdf") {
		t.Fatalf("content-disposition = %q", got)
	}

	if rec := authed(t, service, cookie, "/api/file/doc/3", "192.168.1.20"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing index status = %d", rec.Code)
	}
}

func TestImageFallsBackToOriginalForThumb(t *testing.T) {
	source := &fakeSource{image: map[string][]byte{"old": []byte("original-png")}}
	service := testService(t, source)
	cookie := redeem(t, service, "192.168.1.20")
	rec := authed(t, service, cookie, "/api/thumb/old", "192.168.1.20")
	if rec.Code != http.StatusOK || rec.Body.String() != "original-png" {
		t.Fatalf("status = %d body = %q", rec.Code, rec.Body.String())
	}
}

func TestMissingContentIsNotFound(t *testing.T) {
	service := testService(t, &fakeSource{})
	cookie := redeem(t, service, "192.168.1.20")
	for _, target := range []string{"/api/text/gone", "/api/thumb/gone", "/api/image/gone", "/api/files/gone", "/api/file/gone/0"} {
		if rec := authed(t, service, cookie, target, "192.168.1.20"); rec.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404", target, rec.Code)
		}
	}
}

func TestRevokeAllEndsSessions(t *testing.T) {
	service := testService(t, &fakeSource{})
	cookie := redeem(t, service, "192.168.1.20")
	if got := service.Sessions(); got != 1 {
		t.Fatalf("sessions = %d", got)
	}
	if rec := authed(t, service, cookie, "/api/items", "192.168.1.20"); rec.Code != http.StatusOK {
		t.Fatalf("status before revoke = %d", rec.Code)
	}
	service.RevokeAll()
	if got := service.Sessions(); got != 0 {
		t.Fatalf("sessions after revoke = %d", got)
	}
	if rec := authed(t, service, cookie, "/api/items", "192.168.1.20"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status after revoke = %d", rec.Code)
	}
}

func TestSessionsReportedToTheApp(t *testing.T) {
	counts := make([]int, 0, 2)
	service := testService(t, &fakeSource{})
	service.onSessions = func(count int) { counts = append(counts, count) }
	cookie := redeem(t, service, "192.168.1.20")
	service.RevokeAll()
	if len(counts) != 2 || counts[0] != 1 || counts[1] != 0 {
		t.Fatalf("counts = %v", counts)
	}
	if rec := authed(t, service, cookie, "/api/items", "192.168.1.20"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestAddressPicksPhysicalInterface(t *testing.T) {
	service := testService(t, &fakeSource{})
	service.mu.Lock()
	service.running, service.port = true, DefaultPort
	service.mu.Unlock()
	if got := service.Address(); got != "http://192.168.1.5:53350" {
		t.Fatalf("address = %q", got)
	}
	service.Stop()
	if got := service.Address(); got != "" {
		t.Fatalf("stopped address = %q", got)
	}
}

func TestLocalAddressSkipsVirtual(t *testing.T) {
	_, network, _ := net.ParseCIDR("100.64.0.0/10")
	ip := localAddress([]lan.Addr{
		{Virtual: true, IP: net.ParseIP("100.101.1.2"), Net: network},
		{IP: net.ParseIP("192.168.1.7"), Net: network},
	}, "", nil)
	if ip == nil || ip.String() != "192.168.1.7" {
		t.Fatalf("address = %v", ip)
	}
}

func TestLocalAddressPrefersSavedAndAllowedSegment(t *testing.T) {
	_, wiredNet, _ := net.ParseCIDR("10.0.0.0/24")
	_, wifiNet, _ := net.ParseCIDR("172.16.80.0/21")
	_, hotspotNet, _ := net.ParseCIDR("192.168.137.0/24")
	addrs := []lan.Addr{
		{Name: "eth0", IP: net.ParseIP("10.0.0.2"), Net: wiredNet},
		{Name: "wlan0", IP: net.ParseIP("172.16.82.10"), Net: wifiNet},
		{Name: "hotspot0", IP: net.ParseIP("192.168.137.1"), Net: hotspotNet},
	}
	// A saved segment wins over both the default route and the discovery filter.
	hotspotKey := lan.SegmentKey(addrs[2])
	ip := localAddress(addrs, hotspotKey, func(a lan.Addr) bool {
		return a.Name == "wlan0"
	})
	if ip == nil || ip.String() != "192.168.137.1" {
		t.Fatalf("saved segment address = %v, want 192.168.137.1", ip)
	}
	// When the saved segment is absent, fall back to the discovery filter.
	ip = localAddress(addrs, "missing/192.168.99.0/24", func(a lan.Addr) bool {
		return a.Name == "wlan0"
	})
	if ip == nil || ip.String() != "172.16.82.10" {
		t.Fatalf("allowed fallback address = %v, want 172.16.82.10", ip)
	}
	// When only the hotspot segment is allowed, it wins even if another
	// adapter appears first or holds the default route.
	ip = localAddress(addrs, "", func(a lan.Addr) bool {
		return a.Name == "hotspot0"
	})
	if ip == nil || ip.String() != "192.168.137.1" {
		t.Fatalf("allowed segment address = %v, want 192.168.137.1", ip)
	}
	// When no current physical interface matches, fall back instead of
	// returning empty.
	ip = localAddress(addrs, "", func(lan.Addr) bool { return false })
	if ip == nil {
		t.Fatal("expected fallback address when no segment matches")
	}
}

func TestPhysicalAddrsFiltersVirtualAndLoopback(t *testing.T) {
	_, lanNet, _ := net.ParseCIDR("192.168.1.0/24")
	_, vpnNet, _ := net.ParseCIDR("100.64.0.0/10")
	_, loNet, _ := net.ParseCIDR("127.0.0.0/8")
	s := New(Options{})
	s.addrs = func() []lan.Addr {
		return []lan.Addr{
			{Name: "lo0", IP: net.ParseIP("127.0.0.1"), Net: loNet},
			{Name: "utun0", Virtual: true, IP: net.ParseIP("100.64.0.1"), Net: vpnNet},
			{Name: "en0", IP: nil, Net: lanNet},
			{Name: "en1", IP: net.ParseIP("2001:db8::1")},
			{Name: "en0", IP: net.ParseIP("192.168.1.10"), Net: lanNet},
		}
	}
	got := s.PhysicalAddrs()
	if len(got) != 1 || got[0].Name != "en0" || got[0].IP.String() != "192.168.1.10" {
		t.Fatalf("PhysicalAddrs = %+v", got)
	}
}

func TestSessionPoolIsBounded(t *testing.T) {
	service := testService(t, &fakeSource{})
	cookies := make([]*http.Cookie, 0, maxSessions+2)
	for i := 0; i < maxSessions+2; i++ {
		cookies = append(cookies, redeem(t, service, "192.168.1.20"))
	}
	if got := service.Sessions(); got > maxSessions {
		t.Fatalf("sessions = %d, want at most %d", got, maxSessions)
	}
	if rec := authed(t, service, cookies[len(cookies)-1], "/api/items", "192.168.1.20"); rec.Code != http.StatusOK {
		t.Fatalf("newest status = %d", rec.Code)
	}
	if rec := authed(t, service, cookies[0], "/api/items", "192.168.1.20"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("oldest status = %d, want 401", rec.Code)
	}
}

func TestPageIsNotServedForOtherPaths(t *testing.T) {
	service := testService(t, &fakeSource{})
	rec := get(service, "/index.html", "192.168.1.20")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("<html")) {
		t.Fatal("page HTML served for an unknown path")
	}
}

func TestPageStaysOfflineAndUsesKnownRoutes(t *testing.T) {
	service := testService(t, &fakeSource{})
	page := get(service, "/", "192.168.1.20").Body.String()
	for _, route := range []string{"/api/session", "/api/items", "/api/text/", "/api/thumb/", "/api/image/", "/api/files/", "/api/file/"} {
		if !strings.Contains(page, route) {
			t.Fatalf("page is missing %q", route)
		}
	}
	// Everything loads from this server, so a LAN without internet still works.
	for _, external := range []string{"http://", "https://", "//cdn"} {
		if strings.Contains(page, external) {
			t.Fatalf("page references %q", external)
		}
	}
}

func TestStartServesOnLoopback(t *testing.T) {
	service := New(Options{
		Source: &fakeSource{items: []Item{{ID: "one", Kind: "text", Title: "hello"}}},
		Lang:   func() string { return "zh" },
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := service.Start(ctx); err != nil {
		t.Skipf("listener unavailable: %v", err)
	}
	defer service.Stop()

	port := service.Port()
	if !service.Running() || port == 0 {
		t.Fatalf("running = %v, port = %d", service.Running(), port)
	}
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	// The address handed to the phone is the LAN one, never loopback.
	if address := service.Address(); address != "" {
		if !strings.HasPrefix(address, "http://") || strings.Contains(address, "127.0.0.1") {
			t.Fatalf("address = %q", address)
		}
	}
}

func TestRestartIgnoresPreviousCancellation(t *testing.T) {
	s := testService(t, &fakeSource{})
	if err := s.Start(t.Context()); err != nil {
		t.Skip(err)
	}
	old := s.server
	s.Stop()
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.stop(old)
	if !s.Running() {
		t.Fatal("stale cancellation stopped new listener")
	}
}

func TestRefreshRevokeAndRescan(t *testing.T) {
	s := testService(t, &fakeSource{})
	ip := net.ParseIP("192.168.1.20")
	stale := s.IssueToken()
	current := s.IssueToken()
	if _, err := s.redeem(stale, ip, ""); err == nil {
		t.Fatal("previous code still works")
	}
	first, err := s.redeem(current, ip, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.redeem(s.IssueToken(), ip, first); err != nil || s.Sessions() != 1 || s.checkSession(first, ip, true) {
		t.Fatal("rescan left a stale session")
	}
	pending := s.IssueToken()
	s.RevokeAll()
	if _, err := s.redeem(pending, ip, ""); err == nil {
		t.Fatal("pending code survived disconnect")
	}
}

func TestRejectOtherLocalInterface(t *testing.T) {
	s := testService(t, &fakeSource{})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "192.168.1.5:53350"
	req.RemoteAddr = "192.168.1.20:1234"
	ctx := context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("100.64.0.1")})
	if rec := serve(s, req.WithContext(ctx)); rec.Code != http.StatusForbidden {
		t.Fatal(rec.Code)
	}
}

func TestDownloadKeepsOriginalIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "demo")
	if err := os.WriteFile(path, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	s := testService(t, &fakeSource{files: map[string][]File{"doc": {{Index: 1, Name: "demo", Path: path}}}})
	const remote = "192.168.1.20"
	cookie := redeem(t, s, remote)
	if rec := authed(t, s, cookie, "/api/file/doc/0", remote); rec.Code != 404 {
		t.Fatal("missing slot returned another file")
	}
	if rec := authed(t, s, cookie, "/api/file/doc/1", remote); rec.Body.String() != "ok" {
		t.Fatal(rec.Code)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(path, link); err != nil {
		t.Skip(err)
	}
	s.source = &fakeSource{files: map[string][]File{"doc": {{Path: link}}}}
	if rec := authed(t, s, cookie, "/api/file/doc/0", remote); rec.Code != 404 {
		t.Fatal("followed symlink")
	}
}

func TestPollingDoesNotRenewSession(t *testing.T) {
	s := testService(t, &fakeSource{})
	now := time.Now()
	s.now = func() time.Time { return now }
	const remote = "192.168.1.20"
	cookie := redeem(t, s, remote)
	now = now.Add(idleTimeout - time.Second)
	if rec := authed(t, s, cookie, "/api/items?poll=1", remote); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	now = now.Add(time.Second)
	if rec := authed(t, s, cookie, "/api/items", remote); rec.Code != 401 {
		t.Fatal(rec.Code)
	}
}

func TestSessionRejectsMissingHeaderOrContentType(t *testing.T) {
	s := testService(t, &fakeSource{})
	token := s.IssueToken()
	send := func(header, origin, contentType string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/session", strings.NewReader(`{"t":"`+token+`"}`))
		req.Host = "192.168.1.5:53350"
		req.RemoteAddr = "192.168.1.20:50000"
		if header != "" {
			req.Header.Set("X-Snapover", header)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		return serve(s, req).Code
	}
	if code := send("", "", "application/json"); code != http.StatusForbidden {
		t.Fatalf("missing X-Snapover status = %d, want 403", code)
	}
	if code := send("1", "http://evil.example", "application/json"); code != http.StatusForbidden {
		t.Fatalf("mismatched Origin status = %d, want 403", code)
	}
	if code := send("1", "", "text/plain"); code != http.StatusUnsupportedMediaType {
		t.Fatalf("wrong Content-Type status = %d, want 415", code)
	}
	if code := send("1", "http://192.168.1.5:53350", "application/json; charset=utf-8"); code != http.StatusNoContent {
		t.Fatalf("valid session status = %d, want 204", code)
	}
}

func TestHostHeaderRejectsDomains(t *testing.T) {
	s := testService(t, &fakeSource{})
	check := func(host, remote string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Host = host
		req.RemoteAddr = net.JoinHostPort(remote, "50000")
		if got := serve(s, req).Code; got != want {
			t.Fatalf("host=%q remote=%q got %d want %d", host, remote, got, want)
		}
	}
	check("evil.example", "192.168.1.20", http.StatusForbidden)
	check("evil.example:53350", "127.0.0.1", http.StatusForbidden)
	check("10.0.0.5:53350", "192.168.1.20", http.StatusForbidden)
	check("127.0.0.1:53350", "192.168.1.20", http.StatusForbidden)
	check("192.168.1.5:53350", "192.168.1.20", http.StatusOK)
	check("127.0.0.1:53350", "127.0.0.1", http.StatusOK)

	// With LocalAddrContextKey set, a LAN connection must match the local interface IP.
	lanReq := httptest.NewRequest(http.MethodGet, "/", nil)
	lanReq.Host = "127.0.0.1:53350"
	lanReq.RemoteAddr = "192.168.1.20:50000"
	lanCtx := context.WithValue(lanReq.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("192.168.1.5")})
	if got := serve(s, lanReq.WithContext(lanCtx)).Code; got != http.StatusForbidden {
		t.Fatalf("lan local addr with loopback host got %d want 403", got)
	}
}

func TestImageConcurrencyBounded(t *testing.T) {
	s := testService(t, &fakeSource{image: map[string][]byte{"a": []byte("png")}, thumb: map[string][]byte{"a": []byte("png")}})
	cookie := redeem(t, s, "192.168.1.20")
	for i := 0; i < cap(s.imageBusy); i++ {
		s.imageBusy <- struct{}{}
	}
	if rec := authed(t, s, cookie, "/api/image/a", "192.168.1.20"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("image over limit status = %d, want 429", rec.Code)
	}
	if rec := authed(t, s, cookie, "/api/thumb/a", "192.168.1.20"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("thumb over limit status = %d, want 429", rec.Code)
	}
	<-s.imageBusy
	if rec := authed(t, s, cookie, "/api/image/a", "192.168.1.20"); rec.Code != http.StatusOK {
		t.Fatalf("image with free slot status = %d, want 200", rec.Code)
	}
}
