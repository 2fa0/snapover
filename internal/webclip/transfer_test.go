package webclip

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/2fa0/snapover/internal/filetransfer"
)

const phoneIP = "192.168.1.20"

func TestUploadPermissionsAndResults(t *testing.T) {
	s := testService(t, &fakeSource{})
	dir := t.TempDir()
	s.opts.ReceiveDir = func() string { return dir }
	s.opts.FileLimit = func() int64 { return 5 }
	s.opts.TextLimit = func() int { return 8 }
	var text string
	s.opts.ReceiveText = func(_ context.Context, v string, _ func() bool) error { text = v; return nil }
	cookie := redeem(t, s, phoneIP)
	send := func(kind, name, body string, header bool, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/send/"+kind, strings.NewReader(body))
		r.Host = "192.168.1.5:53350"
		r.RemoteAddr = phoneIP + ":50000"
		r.AddCookie(cookie)
		if header {
			r.Header.Set("X-Snapover", "1")
		}
		r.Header.Set("X-Filename", name)
		if got := serve(s, r).Code; got != want {
			t.Fatalf("%s got %d want %d", kind, got, want)
		}
	}
	send("file", "a", "123", true, 403)
	send("text", "", "secret", true, 403)
	s.SetReceive(true)
	send("text", "", "secret", false, 403)
	send("text", "", "123456789", true, 413)
	if text != "" {
		t.Fatal("blocked write")
	}
	send("text", "", "hello", true, 204)
	if text != "hello" {
		t.Fatal("text missing")
	}
	s.opts.ReceiveText = func(context.Context, string, func() bool) error { return errors.New("clipboard unavailable") }
	send("text", "", "hello", true, 409)
	send("file", "..%2Fa", "123", true, 400)
	send("file", "a", "123456", true, 413)
	send("file", "a.txt", "first", true, 204)
	send("file", "a.txt", "next", true, 204)
	for name, want := range map[string]string{"a.txt": "first", "a (1).txt": "next"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(data) != want {
			t.Fatalf("%s: %v", name, err)
		}
	}
	s.RevokeAll()
	send("file", "a", "123", true, 401)
}

type revokeReader struct {
	io.Reader
	revoke func()
}

func (r revokeReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.revoke()
	return n, err
}

func TestUploadRevocationDuringRead(t *testing.T) {
	s := testService(t, &fakeSource{})
	dir := t.TempDir()
	s.opts.ReceiveDir = func() string { return dir }
	s.opts.FileLimit = func() int64 { return 5 }
	s.SetReceive(true)
	r := httptest.NewRequest("POST", "/api/send/file", revokeReader{strings.NewReader("abc"), s.RevokeAll})
	r.Host = "192.168.1.5:53350"
	r.ContentLength = 3
	r.AddCookie(redeem(t, s, phoneIP))
	r.RemoteAddr = phoneIP + ":50000"
	r.Header.Set("X-Snapover", "1")
	r.Header.Set("X-Filename", "test.txt")
	if serve(s, r).Code == 204 {
		t.Fatal("accepted revoked upload")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatal("revoked upload left files")
	}
}

func TestPhoneOfferAndArchive(t *testing.T) {
	s := testService(t, &fakeSource{})
	s.opts.FileLimit = func() int64 { return 1024 }
	cookie := redeem(t, s, phoneIP)
	second := redeem(t, s, phoneIP)
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.OfferFile(cookie.Value, path); err != nil {
		t.Fatal(err)
	}
	target := "/api/offer/" + s.sessions[cookie.Value].offers[0].ID
	get := func(c *http.Cookie, path string) *httptest.ResponseRecorder { return authed(t, s, c, path, phoneIP) }
	if get(second, target).Code != 404 || strings.Contains(get(second, "/api/items").Body.String(), "a.txt") {
		t.Fatal("offer leaked")
	}
	if rec := get(cookie, target+"?transfer=one"); rec.Body.String() != "test" {
		t.Fatal(rec.Code)
	}
	state := get(cookie, "/api/items").Body.String()
	if strings.Contains(state, dir) || strings.Contains(state, cookie.Value) || !strings.Contains(state, `"state":"sent"`) {
		t.Fatal("wrong download state")
	}
	if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if get(cookie, target).Code != 404 {
		t.Fatal("served changed file")
	}
	s.opts.ArchivePaths = func(string) ([]string, error) { return []string{dir}, nil }
	rec := get(cookie, "/api/archive/item?transfer=two")
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	f, err := zr.Open(filepath.Base(dir) + "/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil || string(data) != "changed" {
		t.Fatal("wrong archive content")
	}
	s.RevokeAll()
	if s.OfferFile(cookie.Value, path) == nil {
		t.Fatal("stale selection succeeded")
	}
}

func TestPhoneOfferQueueAndBatch(t *testing.T) {
	s := testService(t, &fakeSource{})
	// Explicit offers must not be blocked by the clipboard sync limit.
	s.opts.FileLimit = func() int64 { return 2 }
	cookie := redeem(t, s, phoneIP)
	other := redeem(t, s, phoneIP)
	dir := t.TempDir()
	first := filepath.Join(dir, "one.txt")
	second := filepath.Join(dir, "two.txt")
	third := filepath.Join(dir, "three.txt")
	for path, body := range map[string]string{first: "first", second: "second", third: "third"} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.OfferFile(cookie.Value, first); err != nil {
		t.Fatalf("single offer above clipboard limit failed: %v", err)
	}
	if err := s.OfferFiles(cookie.Value, []string{second, third}); err != nil {
		t.Fatalf("batch offer failed: %v", err)
	}
	phones := s.Phones()
	var mine *Phone
	for i := range phones {
		if phones[i].ID == cookie.Value {
			mine = &phones[i]
		}
	}
	if mine == nil || mine.Pending != "one.txt" || mine.PendingCount != 3 {
		t.Fatalf("unexpected phone summary: %+v", mine)
	}

	firstID := s.sessions[cookie.Value].offers[0].ID
	batchID := s.sessions[cookie.Value].offers[1].ID
	get := func(c *http.Cookie, path string) *httptest.ResponseRecorder { return authed(t, s, c, path, phoneIP) }
	if get(other, "/api/offer/"+batchID+"/0").Code != 404 || get(other, "/api/offer/"+batchID+"/archive").Code != 404 {
		t.Fatal("batch offer leaked to another session")
	}
	if rec := get(cookie, "/api/offer/"+batchID+"/1"); rec.Code != 200 || rec.Body.String() != "third" {
		t.Fatalf("batch item = %d %q", rec.Code, rec.Body.String())
	}
	rec := get(cookie, "/api/offer/"+batchID+"/archive")
	if rec.Code != 200 {
		t.Fatalf("batch archive status = %d", rec.Code)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil || len(zr.File) != 2 {
		t.Fatalf("batch archive = %v (files=%d)", err, len(zr.File))
	}

	// Dismissing the first offer leaves the queued batch intact.
	req := httptest.NewRequest(http.MethodPost, "/api/dismiss/"+firstID, nil)
	req.Host = "192.168.1.5:53350"
	req.RemoteAddr = phoneIP + ":50000"
	req.Header.Set("X-Snapover", "1")
	req.AddCookie(cookie)
	if serve(s, req).Code != http.StatusNoContent {
		t.Fatal("dismiss failed")
	}
	if len(s.sessions[cookie.Value].offers) != 1 || s.sessions[cookie.Value].offers[0].ID != batchID {
		t.Fatalf("unexpected remaining offers: %+v", s.sessions[cookie.Value].offers)
	}
}

func TestEventStreamAndCancel(t *testing.T) {
	s := testService(t, &fakeSource{})
	cookie := redeem(t, s, phoneIP)
	change := make(chan struct{})
	s.opts.ListChanged = func() <-chan struct{} { return change }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.sessions[cookie.Value].download = &progress{ID: "one", cancel: cancel}
	req := httptest.NewRequest("POST", "/api/cancel/one", nil)
	req.Host = "192.168.1.5:53350"
	req.AddCookie(cookie)
	req.RemoteAddr = phoneIP + ":50000"
	req.Header.Set("X-Snapover", "1")
	if serve(s, req).Code != 204 || ctx.Err() == nil {
		t.Fatal("cancel failed")
	}

	server := httptest.NewServer(s.handler())
	defer server.Close()
	local := redeem(t, s, "127.0.0.1")
	request, _ := http.NewRequest("GET", server.URL+"/api/events", nil)
	request.AddCookie(local)
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	for i := 0; i < 2; i++ {
		buf := make([]byte, len("data: refresh\n\n"))
		if _, err := io.ReadFull(resp.Body, buf); err != nil || string(buf) != "data: refresh\n\n" {
			t.Fatalf("event %q %v", buf, err)
		}
		if i == 0 {
			change <- struct{}{}
		}
	}
}

func TestSinglePickupIsolation(t *testing.T) {
	src := &fakeSource{items: []Item{{ID: "other"}}, text: map[string]string{"one": "shared", "other": "private"}}
	s := testService(t, src)
	s.opts.Single = &Item{ID: "one", Kind: "text"}
	s.SetReceive(true)
	cookie := redeem(t, s, phoneIP)
	if cookie.Name == cookieName {
		t.Fatal("normal session cookie overwritten")
	}
	get := func(path string) *httptest.ResponseRecorder { return authed(t, s, cookie, path, phoneIP) }
	if rec := get("/api/items"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"single":true`) || strings.Contains(rec.Body.String(), "other") || strings.Contains(rec.Body.String(), `"receive":true`) {
		t.Fatalf("unexpected listing %s", rec.Body)
	}
	if rec := get("/api/text/one"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "shared") {
		t.Fatalf("cannot fetch item: %d", rec.Code)
	}
	for _, path := range []string{"/api/text/other", "/api/file/other/0", "/api/offer/one", "/api/archive/other", "/api/events", "/api/image/other", "/api/thumb/other", "/api/files/other"} {
		if get(path).Code != 404 {
			t.Errorf("accessible: %s", path)
		}
	}
	req := httptest.NewRequest("POST", "/api/send/text", strings.NewReader("test"))
	req.Host = "192.168.1.5:53350"
	req.Header.Set("X-Snapover", "1")
	req.RemoteAddr = phoneIP + ":50000"
	req.AddCookie(cookie)
	if serve(s, req).Code != 404 {
		t.Fatal("upload route registered")
	}
}

func TestPhonePermissionsIndependent(t *testing.T) {
	s := testService(t, &fakeSource{})
	s.opts.TextLimit = func() int { return 100 }
	s.opts.ReceiveText = func(context.Context, string, func() bool) error { return nil }
	a, b := redeem(t, s, phoneIP), redeem(t, s, phoneIP)
	send := func(cookie *http.Cookie) int {
		req := httptest.NewRequest("POST", "/api/send/text", strings.NewReader("test"))
		req.Host = "192.168.1.5:53350"
		req.Header.Set("X-Snapover", "1")
		req.RemoteAddr = phoneIP + ":50000"
		req.AddCookie(cookie)
		return serve(s, req).Code
	}
	s.SetReceive(true)
	s.SetPhoneReceive(a.Value, false)
	if send(a) != 403 || send(b) != 204 {
		t.Fatal("device permission not isolated")
	}
	s.SetPhoneReceive(a.Value, true)
	if send(a) != 204 {
		t.Fatal("permission not restored")
	}
	s.Disconnect(a.Value)
	if send(a) != 401 || send(b) != 204 {
		t.Fatal("disconnect not isolated")
	}
}

func TestArchiveSelection(t *testing.T) {
	s := testService(t, &fakeSource{})
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "one.txt"), filepath.Join(dir, "two.txt")}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s.opts.ArchivePaths = func(string) ([]string, error) { return paths, nil }
	s.opts.FileLimit = func() int64 { return 1024 }
	cookie := redeem(t, s, phoneIP)
	get := func(q string) *httptest.ResponseRecorder {
		return authed(t, s, cookie, "/api/archive/entry?pick="+q, phoneIP)
	}
	for _, bad := range []string{"", "-1", "2", "1,1", "../file"} {
		if get(bad).Code != 400 {
			t.Fatalf("accepted selection %q", bad)
		}
	}
	rec := get("1")
	z, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil || len(z.File) != 1 || z.File[0].Name != "two.txt" {
		t.Fatalf("wrong selection: %v", err)
	}
}

func TestPickupListenerEndsWithWindowContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := New(Options{Single: &Item{ID: "one", Kind: "text"}, Source: &fakeSource{}})
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	base := fmt.Sprintf("http://127.0.0.1:%d", s.Port())
	client := http.Client{Timeout: 2 * time.Second}
	token := s.IssueToken()
	redeem := func(want int) *http.Cookie {
		t.Helper()
		req, err := http.NewRequest("POST", base+"/api/session", strings.NewReader(`{"t":"`+token+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Snapover", "1")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("redeem status %d", res.StatusCode)
		}
		if want == 204 {
			return res.Cookies()[0]
		}
		return nil
	}
	cookie := redeem(204)
	redeem(401)
	req, err := http.NewRequest("GET", base+"/api/items", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(cookie)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	cancel()
	deadline := time.Now().Add(2 * time.Second)
	for s.Running() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if s.Running() || s.Sessions() != 0 {
		t.Fatal("pickup session survived close")
	}
}

type disconnectWriter struct {
	*httptest.ResponseRecorder
	revoke func()
}

func (w disconnectWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseRecorder.Write(p)
	w.revoke()
	return n, err
}

func TestDownloadRevocationWithoutProgress(t *testing.T) {
	data := bytes.Repeat([]byte("x"), 256<<10)
	for _, path := range []string{"/api/image/one", "/api/image/one?transfer=" + strings.Repeat("x", 65), "/api/image/one?transfer=job", "/api/thumb/one"} {
		s := testService(t, &fakeSource{image: map[string][]byte{"one": data}})
		cookie := redeem(t, s, phoneIP)
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "192.168.1.5:53350"
		r.AddCookie(cookie)
		r.RemoteAddr = phoneIP + ":50000"
		w := disconnectWriter{httptest.NewRecorder(), func() { s.Disconnect(cookie.Value) }}
		s.handler().ServeHTTP(w, r)
		if w.Body.Len() != 64<<10 {
			t.Fatalf("%s sent %d bytes after disconnect at first chunk", path, w.Body.Len())
		}
	}
}

// Return EOF with the last bytes so SaveStream has no further reads on
// which to discover a revocation before publishing.
type finalBytes struct{}

func (finalBytes) Read(p []byte) (int, error) { return copy(p, "demo"), io.EOF }

func TestUploadRevokedAfterLastRead(t *testing.T) {
	for _, mode := range []string{"phone", "global", "disconnect", "all", "expired"} {
		t.Run(mode, func(t *testing.T) {
			s := testService(t, &fakeSource{})
			s.SetReceive(true)
			cookie := redeem(t, s, phoneIP)
			req := httptest.NewRequest("POST", "/api/send/file", nil)
			req.AddCookie(cookie)
			r, finish := s.beginUpload(req)
			defer finish()
			dir := t.TempDir()
			_, err := filetransfer.SaveStream(r.Context(), dir, "demo.txt", 4, finalBytes{}, "", func(done, total int64) {
				switch mode {
				case "phone":
					s.SetPhoneReceive(cookie.Value, false)
					s.SetPhoneReceive(cookie.Value, true)
				case "global":
					s.SetReceive(false)
					s.SetReceive(true)
				case "disconnect":
					s.Disconnect(cookie.Value)
				case "all":
					s.RevokeAll()
				case "expired":
					s.now = func() time.Time { return time.Now().Add(lifetime) }
					s.Sessions()
				}
			})
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("save returned %v", err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Fatalf("files remain: %v %v", entries, err)
			}
		})
	}
}

type deadlineWriter struct {
	*httptest.ResponseRecorder
	deadlines chan time.Time
}

func (w deadlineWriter) SetReadDeadline(d time.Time) error { w.deadlines <- d; return nil }

func TestUploadRefreshesIdleDeadlineAndInterruptsRead(t *testing.T) {
	s := testService(t, &fakeSource{})
	s.SetReceive(true)
	s.opts.TextLimit = func() int { return 10 }
	s.opts.ReceiveText = func(context.Context, string, func() bool) error { return nil }
	cookie := redeem(t, s, phoneIP)
	reader, writer := io.Pipe()
	defer writer.Close()
	r := httptest.NewRequest("POST", "/api/send/text", reader)
	r.Host = "192.168.1.5:53350"
	r.ContentLength = 2
	r.RemoteAddr = phoneIP + ":50000"
	r.AddCookie(cookie)
	r.Header.Set("X-Snapover", "1")
	w := deadlineWriter{httptest.NewRecorder(), make(chan time.Time, 4)}
	done := make(chan struct{})
	go func() { defer close(done); s.handler().ServeHTTP(w, r) }()
	deadline := func() time.Time {
		t.Helper()
		select {
		case d := <-w.deadlines:
			return d
		case <-time.After(2 * time.Second):
			t.Fatal("missing read deadline")
			return time.Time{}
		}
	}
	first := deadline()
	if remaining := time.Until(first); remaining <= 0 || remaining > uploadIdleTimeout {
		t.Fatal("unexpected idle deadline")
	}
	if _, err := writer.Write([]byte("a")); err != nil {
		t.Fatal(err)
	}
	if deadline().Before(first) {
		t.Fatal("idle deadline shortened on progress")
	}
	s.Disconnect(cookie.Value)
	if deadline().After(time.Now()) {
		t.Fatal("blocked read not interrupted")
	}
	writer.Close()
	<-done
	if len(s.busy) != 0 || w.Code == 204 {
		t.Fatal("revoked upload accepted or slot retained")
	}
}

type writeDeadlineWriter struct {
	*httptest.ResponseRecorder
	deadlines chan time.Time
	onWrite   func()
}

func (w writeDeadlineWriter) SetWriteDeadline(d time.Time) error {
	w.deadlines <- d
	return nil
}

func (w writeDeadlineWriter) Write(p []byte) (int, error) {
	if w.onWrite != nil {
		w.onWrite()
	}
	return w.ResponseRecorder.Write(p)
}

func TestDownloadCancelSetsWriteDeadline(t *testing.T) {
	s := testService(t, &fakeSource{image: map[string][]byte{"one": bytes.Repeat([]byte("z"), 128<<10)}})
	cookie := redeem(t, s, phoneIP)
	r := httptest.NewRequest("GET", "/api/image/one?transfer=dl1", nil)
	r.Host = "192.168.1.5:53350"
	r.RemoteAddr = phoneIP + ":50000"
	r.AddCookie(cookie)
	deadlines := make(chan time.Time, 2)
	started := make(chan struct{})
	release := make(chan struct{})
	var once bool
	w := writeDeadlineWriter{
		ResponseRecorder: httptest.NewRecorder(),
		deadlines:        deadlines,
		onWrite: func() {
			if !once {
				once = true
				close(started)
				<-release
			}
		},
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.handler().ServeHTTP(w, r)
	}()
	<-started
	s.Disconnect(cookie.Value)
	select {
	case d := <-deadlines:
		if d.After(time.Now()) {
			t.Fatal("expected immediate write deadline on cancel")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing write deadline on cancel")
	}
	close(release)
	<-done
}

func TestArchiveReleasesSlotBeforeStreaming(t *testing.T) {
	s := testService(t, &fakeSource{})
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.opts.ArchivePaths = func(string) ([]string, error) { return []string{file}, nil }
	s.opts.FileLimit = func() int64 { return 1024 }
	cookie := redeem(t, s, phoneIP)
	r := httptest.NewRequest("GET", "/api/archive/item", nil)
	r.Host = "192.168.1.5:53350"
	r.RemoteAddr = phoneIP + ":50000"
	r.AddCookie(cookie)
	slotDuringWrite := make(chan int, 1)
	w := writeDeadlineWriter{
		ResponseRecorder: httptest.NewRecorder(),
		deadlines:        make(chan time.Time, 2),
		onWrite: func() {
			select {
			case slotDuringWrite <- len(s.archive):
			default:
			}
		},
	}
	s.handler().ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("archive status = %d", w.Code)
	}
	if got := <-slotDuringWrite; got != 0 {
		t.Fatalf("archive slot still held during streaming: %d", got)
	}
}
