//go:build unix

package webclip

import (
	"math"

	"golang.org/x/sys/unix"
)

func checkArchiveTempSpace(dir string) error {
	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return nil
	}
	if stat.Bsize <= 0 {
		return nil
	}
	bsize := uint64(stat.Bsize)
	if stat.Bavail <= math.MaxUint64/bsize && stat.Bavail*bsize < minArchiveFreeBytes {
		return errInsufficientTempSpace
	}
	return nil
}
