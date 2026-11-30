//go:build darwin

package clip

import (
	"errors"
	"sync"

	"github.com/ebitengine/purego/objc"
)

// MyGo does not expose pasteboard changeCount. Polling it is cheap and
// avoids decoding an image every 300ms. MyGo owns the AppKit loop, so this
// process must not install its own clipboard listener window.
// NSPasteboard is an AppKit singleton and not thread-safe, so changeCount must
// run on the main clipboard thread to serialize with MyGo's writes and stay
// inside the main thread's autorelease pool.
var (
	seqOnce              sync.Once
	selGeneralPasteboard objc.SEL
	selChangeCount       objc.SEL
	readDarwinSequence   = readNativeDarwinSequence
)

func platformSequence() (uint64, error) {
	var seq uint64
	err := errors.New("剪贴板线程已停止")
	runOnClipboardThread(func() {
		seq, err = readDarwinSequence()
	})
	return seq, err
}

func readNativeDarwinSequence() (uint64, error) {
	seqOnce.Do(func() {
		selGeneralPasteboard = objc.RegisterName("generalPasteboard")
		selChangeCount = objc.RegisterName("changeCount")
	})
	cls := objc.GetClass("NSPasteboard")
	if cls == 0 {
		return 0, errors.New("NSPasteboard 不可用")
	}
	pb := objc.ID(cls).Send(selGeneralPasteboard)
	if pb == 0 {
		return 0, errors.New("generalPasteboard 不可用")
	}
	n := objc.Send[int64](pb, selChangeCount)
	if n < 0 {
		return 0, errors.New("changeCount 为负")
	}
	return uint64(n), nil
}
