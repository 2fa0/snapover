//go:build windows

package clip

import (
	"fmt"
	"runtime"
	"time"

	"github.com/2fa0/snapover/internal/crashlog"
)

const cfUnicodeText = 13

func readLimitedClipboardText(limit int) (string, error) {
	limit = normalizeTextLimit(limit)
	started := time.Now()
	defer func() {
		crashlog.Breadcrumb("读取剪贴板文本耗时 " + time.Since(started).Round(time.Millisecond).String())
	}()
	// Win32 clipboard reads stay off MyGo's UI thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ok, _, _ := openClipboard.Call(0)
	if ok == 0 {
		return "", ErrClipboardBusy
	}
	defer closeClipboard.Call()
	handle, _, _ := getClipboardData.Call(cfUnicodeText)
	if handle == 0 {
		return "", nil
	}
	size, _, _ := globalSize.Call(handle)
	if size <= 2 {
		return "", nil
	}
	// UTF-8 is at least half the UTF-16 byte count for BMP text (and equal for
	// surrogate pairs). Cap the copy at limit+1 UTF-16 units so heap alignment
	// slack never rejects valid text while over-limit text still exceeds limit.
	maxBytes := uintptr(limit)*2 + 2
	if size > maxBytes {
		size = maxBytes
	}
	address, _, err := globalLock.Call(handle)
	if address == 0 {
		return "", fmt.Errorf("读取剪贴板文本: %w", err)
	}
	defer globalUnlock.Call(handle)
	raw := make([]byte, int(size))
	copy(raw, nativeClipboardBytes(address, int(size)))
	return decodeUTF16Limited(raw, limit)
}
