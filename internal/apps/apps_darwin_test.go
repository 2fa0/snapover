//go:build darwin

package apps

import (
	"encoding/binary"
	"hash/crc32"
	"strings"
	"testing"
	"unicode/utf8"
)

// A name is read from a string whose buffer the autorelease pool owns: the
// list shows it long after the pool drained, so it has to be a copy, and one
// that a label can be drawn with.
func TestRunningAppsHaveUsableNames(t *testing.T) {
	list := Running()
	if len(list) == 0 {
		t.Skip("no app is running with a user interface")
	}
	for _, entry := range list {
		// A regular process without a bundle identifier is keyed by name.
		if entry.Name == "" {
			t.Fatalf("%s has no name", entry.ID)
		}
		if !utf8.ValidString(entry.Name) {
			t.Fatalf("%s has an invalid name: %q", entry.ID, entry.Name)
		}
		if strings.IndexFunc(entry.Name, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
			t.Fatalf("%s has a name a label cannot show: %q", entry.ID, entry.Name)
		}
	}
}

func TestPrintableDropsControlCharacters(t *testing.T) {
	if got := printable("\x00\x00\x00"); got != "" {
		t.Fatalf("printable kept control characters: %q", got)
	}
	if got := printable("访达"); got != "访达" {
		t.Fatalf("printable changed a name: %q", got)
	}
}

func TestRunningAppKeyFallsBackToName(t *testing.T) {
	app := App{Name: "demo-app", ID: "com.example.demo"}
	if runningAppKey(app) != app.ID {
		t.Fatal("bundle identifier ignored")
	}
	app.ID = ""
	if runningAppKey(app) != app.Name {
		t.Fatal("missing name fallback")
	}
}

func TestTrimTrailingPartialUTF8(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want string
	}{
		{"complete ascii", []byte("abc"), "abc"},
		{"complete cjk", []byte("访达"), "访达"},
		{"partial 3-byte char", []byte("ab\xe4\xb8"), "ab"},
		{"partial 4-byte emoji", []byte("ab\xf0\x9f\x98"), "ab"},
		{"complete 4-byte emoji", []byte("ab😀"), "ab😀"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := string(trimTrailingPartialUTF8(tt.in))
			if got != tt.want || !utf8.ValidString(got) {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSmallPNGRejectsOversizedDimensions(t *testing.T) {
	// Minimal PNG header (IHDR only) declaring 4097x1 pixels.
	var raw []byte
	raw = append(raw, "\x89PNG\r\n\x1a\n"...)
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], maxIconDimension+1)
	binary.BigEndian.PutUint32(ihdr[4:8], 1)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 6 // RGBA
	chunk := append([]byte("IHDR"), ihdr...)
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(ihdr)))
	var crc [4]byte
	binary.BigEndian.PutUint32(crc[:], crc32.ChecksumIEEE(chunk))
	raw = append(raw, length[:]...)
	raw = append(raw, chunk...)
	raw = append(raw, crc[:]...)
	if got := smallPNG(raw); got != nil {
		t.Fatalf("expected nil for oversized PNG, got %d bytes", len(got))
	}
}
