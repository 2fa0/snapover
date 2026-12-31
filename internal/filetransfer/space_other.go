//go:build !darwin && !windows

package filetransfer

func checkAvailableSpace(dir string, size int64) error { return nil }
func checkDiskSpace(dir string, size int64) error      { return nil }
