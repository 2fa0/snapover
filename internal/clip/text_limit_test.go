package clip

import (
	"strings"
	"testing"
	"unicode/utf16"
)

func utf16Bytes(units ...uint16) []byte {
	raw := make([]byte, len(units)*2)
	for i, u := range units {
		raw[i*2] = byte(u)
		raw[i*2+1] = byte(u >> 8)
	}
	return raw
}

func TestDecodeUTF16LimitedStopsBeforeAllocatingOutput(t *testing.T) {
	units := utf16.Encode([]rune(strings.Repeat("字", 8)))
	raw := make([]byte, len(units)*2+2)
	for i, u := range units {
		raw[i*2] = byte(u)
		raw[i*2+1] = byte(u >> 8)
	}
	got, err := decodeUTF16Limited(raw, 6)
	if err == nil || got != "" {
		t.Fatalf("got %q %v", got, err)
	}
	text, err := decodeUTF16Limited(raw, 64)
	if err != nil || text != strings.Repeat("字", 8) {
		t.Fatalf("got %q %v", text, err)
	}
}

func TestDecodeUTF16LimitedSurrogates(t *testing.T) {
	tests := []struct {
		name string
		raw  []byte
		want string
	}{
		{
			name: "lone high surrogate before ascii",
			raw:  utf16Bytes(0xD800, 'A', 0),
			want: "\uFFFDA",
		},
		{
			name: "lone low surrogate before ascii",
			raw:  utf16Bytes(0xDC00, 'A', 0),
			want: "\uFFFDA",
		},
		{
			name: "lone high surrogate before nul terminator",
			raw:  utf16Bytes(0xD800, 0, 'B', 0),
			want: "\uFFFD",
		},
		{
			name: "lone high surrogate before valid pair",
			raw:  utf16Bytes(0xD800, 0xD83D, 0xDE00, 0),
			want: "\uFFFD😀",
		},
		{
			name: "valid surrogate pair",
			raw:  utf16Bytes(0xD83D, 0xDE00, '!', 0),
			want: "😀!",
		},
		{
			name: "trailing lone high surrogate",
			raw:  utf16Bytes('A', 0xD800),
			want: "A\uFFFD",
		},
		{
			name: "trailing lone low surrogate",
			raw:  utf16Bytes('A', 0xDC00),
			want: "A\uFFFD",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeUTF16Limited(tt.raw, 64)
			if err != nil || got != tt.want {
				t.Fatalf("got %q, %v; want %q, nil", got, err, tt.want)
			}
		})
	}
}

func TestDecodeUTF16LimitedPrefixBoundary(t *testing.T) {
	const limit = 4
	maxBytes := limit*2 + 2

	// Exact limit ASCII + NUL + trailing heap slack up to maxBytes.
	exact := utf16Bytes('a', 'b', 'c', 'd', 0)
	if got, err := decodeUTF16Limited(exact, limit); err != nil || got != "abcd" {
		t.Fatalf("exact got %q, %v", got, err)
	}

	// Over-limit ASCII truncated to limit+1 UTF-16 units without NUL.
	overASCII := utf16Bytes('a', 'b', 'c', 'd', 'e')
	if len(overASCII) != maxBytes {
		t.Fatalf("len(overASCII) = %d, want %d", len(overASCII), maxBytes)
	}
	if got, err := decodeUTF16Limited(overASCII, limit); err == nil || got != "" {
		t.Fatalf("overASCII got %q, %v; want TextTooLarge", got, err)
	}

	// (limit-1) ASCII + valid surrogate pair fills maxBytes without NUL.
	overPair := utf16Bytes('a', 'b', 'c', 0xD83D, 0xDE00)
	if len(overPair) != maxBytes {
		t.Fatalf("len(overPair) = %d, want %d", len(overPair), maxBytes)
	}
	if got, err := decodeUTF16Limited(overPair, limit); err == nil || got != "" {
		t.Fatalf("overPair got %q, %v; want TextTooLarge", got, err)
	}
}
