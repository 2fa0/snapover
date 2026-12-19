// Package atomicfile replaces small persistent files in their own directory.
package atomicfile

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

// Write returns an error only if the replacement has not been committed.
func Write(path string, data []byte, perm os.FileMode) error {
	return write(path, data, perm, SyncDir)
}

func write(path string, data []byte, perm os.FileMode, syncDirectory func(string) error) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	// Rename has committed the new contents. A rollback by the caller
	// would now diverge from what the next process reads.
	if err := syncDirectory(dir); err != nil {
		slog.Warn("文件已替换，但目录同步失败，断电后可能无法保留", "file", filepath.Base(path), "err", err)
	}
	return nil
}

func SyncDir(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	err = d.Sync()
	closeErr := d.Close()
	if err != nil && (errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EINVAL)) {
		return closeErr
	}
	return errors.Join(err, closeErr)
}
