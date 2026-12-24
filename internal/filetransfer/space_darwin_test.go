package filetransfer

import (
	"math"
	"testing"
)

func TestSaturatingMul(t *testing.T) {
	if got := saturatingMul(math.MaxUint64/2+1, 2); got != math.MaxUint64 {
		t.Fatalf("got %d, want MaxUint64", got)
	}
	if got := saturatingMul(1024, 4096); got != 1024*4096 {
		t.Fatalf("got %d, want %d", got, 1024*4096)
	}
	if got := saturatingMul(0, math.MaxUint64); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
}
