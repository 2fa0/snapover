package filetransfer

import (
	"fmt"
	"math"

	"golang.org/x/sys/unix"
)

func checkAvailableSpace(dir string, size int64) error {
	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return fmt.Errorf("无法检查接收磁盘：%w", err)
	}
	available := stat.Bavail
	if stat.Bsize > 0 {
		available = saturatingMul(available, uint64(stat.Bsize))
	}
	return checkAvailable(size, available)
}

func checkDiskSpace(dir string, size int64) error {
	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return fmt.Errorf("无法检查接收磁盘：%w", err)
	}
	available := stat.Bavail
	if stat.Bsize > 0 {
		available = saturatingMul(available, uint64(stat.Bsize))
	}
	return checkSpace(size, available, unix.ByteSliceToString(stat.Fstypename[:]))
}

func saturatingMul(a, b uint64) uint64 {
	if b > 0 && a > math.MaxUint64/b {
		return math.MaxUint64
	}
	return a * b
}
