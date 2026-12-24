//go:build darwin

package front

import (
	"sync"
	"testing"
	"unicode/utf8"
)

func TestCurrentSourceConcurrentOnWorker(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = CurrentSource()
			}
		}()
	}
	wg.Wait()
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
