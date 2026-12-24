//go:build darwin

package front

import (
	"runtime"
	"sync"
	"unicode/utf8"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var (
	selNew             = objc.RegisterName("new")
	selDrain           = objc.RegisterName("drain")
	selSharedWorkspace = objc.RegisterName("sharedWorkspace")
	selFrontmost       = objc.RegisterName("frontmostApplication")
	selLocalizedName   = objc.RegisterName("localizedName")
	selBundleID        = objc.RegisterName("bundleIdentifier")
	selUTF8String      = objc.RegisterName("UTF8String")
)

var worker = struct {
	once sync.Once
	jobs chan func()
}{}

func onWorker(job func()) {
	worker.once.Do(func() {
		worker.jobs = make(chan func())
		go func() {
			runtime.LockOSThread()
			_, _ = purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
			for job := range worker.jobs {
				pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(selNew)
				job()
				pool.Send(selDrain)
			}
		}()
	})
	done := make(chan struct{})
	worker.jobs <- func() {
		defer close(done)
		job()
	}
	<-done
}

// CurrentSource is the app in front.
// It does not need Accessibility permission. Zero means unknown.
func CurrentSource() Source {
	var out Source
	onWorker(func() {
		ws := objc.ID(objc.GetClass("NSWorkspace")).Send(selSharedWorkspace)
		if ws == 0 {
			return
		}
		out = describe(ws.Send(selFrontmost))
	})
	return out
}

// describe names a running application, preferring its localized name and
// falling back to the identifier when it has none.
func describe(app objc.ID) Source {
	if app == 0 {
		return Source{}
	}
	s := Source{Name: nsString(app.Send(selLocalizedName)), ID: nsString(app.Send(selBundleID))}
	if s.Name == "" {
		s.Name = s.ID
	}
	return s
}

// nsString copies what a string answers with: the buffer belongs to the
// autorelease pool it was made in, so a string that aliased it would change
// with whatever that memory is used for next.
func nsString(id objc.ID) string {
	if id == 0 {
		return ""
	}
	ptr := objc.Send[unsafe.Pointer](id, selUTF8String)
	if ptr == nil {
		return ""
	}
	var n int
	for *(*byte)(unsafe.Add(ptr, n)) != 0 {
		n++
		if n == 512 {
			break
		}
	}
	raw := unsafe.Slice((*byte)(ptr), n)
	if n == 512 {
		raw = trimTrailingPartialUTF8(raw)
	}
	return string(raw)
}

func trimTrailingPartialUTF8(b []byte) []byte {
	for i := 1; i <= min(len(b), utf8.UTFMax-1); i++ {
		if utf8.RuneStart(b[len(b)-i]) {
			if !utf8.FullRune(b[len(b)-i:]) {
				return b[:len(b)-i]
			}
			return b
		}
	}
	return b
}
