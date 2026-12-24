//go:build windows

package webclip

import "golang.org/x/sys/windows"

func checkArchiveTempSpace(dir string) error {
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return nil
	}
	var free, total, unused uint64
	if err := windows.GetDiskFreeSpaceEx(path, &free, &total, &unused); err != nil {
		return nil
	}
	if free < minArchiveFreeBytes {
		return errInsufficientTempSpace
	}
	return nil
}
