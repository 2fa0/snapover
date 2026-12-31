//go:build !darwin && !windows

package filetransfer

import "os"

func publishFile(from, to string) error {
	return os.Link(from, to)
}

func publishDir(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return os.ErrExist
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Rename(from, to)
}
