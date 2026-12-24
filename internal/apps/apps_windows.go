//go:build windows

package apps

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/sys/windows"
)

var (
	getWindowTextLength = windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowTextLengthW")
	enumMu              sync.Mutex
	enumState           struct {
		self string
		seen map[string]bool
		list []App
		buf  []uint16
	}
	enumCallback = windows.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		if !windows.IsWindowVisible(windows.HWND(hwnd)) {
			return 1
		}
		if length, _, _ := getWindowTextLength.Call(hwnd); length == 0 {
			return 1
		}
		entry, ok := sourceAtWithBuf(hwnd, &enumState.buf)
		if !ok || strings.EqualFold(entry.ID, enumState.self) {
			return 1
		}
		key := strings.ToLower(entry.ID)
		if enumState.seen[key] {
			return 1
		}
		enumState.seen[key] = true
		enumState.list = append(enumState.list, entry)
		return 1
	})
)

// running lists the processes that own a visible window with a title. A
// Windows process has no icon of its own here: the list shows names.
func running() []App {
	self, _ := os.Executable()
	enumMu.Lock()
	defer enumMu.Unlock()
	enumState.self = self
	enumState.seen = make(map[string]bool)
	enumState.list = nil
	enumState.buf = nil
	defer func() {
		enumState.self = ""
		enumState.seen = nil
		enumState.list = nil
		enumState.buf = nil
	}()
	if err := windows.EnumWindows(enumCallback, nil); err != nil {
		return nil
	}
	return enumState.list
}

func describe(path string) (App, error) {
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if name == "" {
		return App{}, errors.New("不是应用程序")
	}
	return App{Name: name, ID: path}, nil
}

// sourceAtWithBuf names the process behind a window, reusing buf across calls.
func sourceAtWithBuf(hwnd uintptr, buf *[]uint16) (App, bool) {
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid); err != nil || pid == 0 {
		return App{}, false
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return App{}, false
	}
	defer windows.CloseHandle(handle)
	const maxPathBuf = 32767
	if len(*buf) == 0 {
		*buf = make([]uint16, 260)
	}
	for {
		size := uint32(len(*buf))
		err := windows.QueryFullProcessImageName(handle, 0, &(*buf)[0], &size)
		if err == nil {
			if size == 0 {
				return App{}, false
			}
			path := windows.UTF16ToString((*buf)[:size])
			name := filepath.Base(path)
			return App{Name: strings.TrimSuffix(strings.TrimSuffix(name, ".exe"), ".EXE"), ID: path}, true
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) || len(*buf) >= maxPathBuf {
			return App{}, false
		}
		next := len(*buf) * 2
		if next > maxPathBuf {
			next = maxPathBuf
		}
		*buf = make([]uint16, next)
	}
}
