//go:build darwin

package front

import (
	"runtime"
	"strings"
	"sync"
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
	err  error
}{}

func onWorker(job func()) {
	worker.once.Do(func() {
		worker.jobs = make(chan func())
		go func() {
			runtime.LockOSThread()
			if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
				worker.err = err
			}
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
	return strings.Clone(unsafe.String((*byte)(ptr), n))
}
