package clipboard

// Windows is asked directly: its command-line tools garble text that is not ASCII
// (clip.exe) or take too long to start (PowerShell).

import (
	"runtime"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	openClipboard    = user32.NewProc("OpenClipboard")
	closeClipboard   = user32.NewProc("CloseClipboard")
	emptyClipboard   = user32.NewProc("EmptyClipboard")
	getClipboardData = user32.NewProc("GetClipboardData")
	setClipboardData = user32.NewProc("SetClipboardData")
	globalAlloc      = kernel32.NewProc("GlobalAlloc")
	globalFree       = kernel32.NewProc("GlobalFree")
	globalLock       = kernel32.NewProc("GlobalLock")
	globalUnlock     = kernel32.NewProc("GlobalUnlock")
	globalSize       = kernel32.NewProc("GlobalSize")
	moveMemory       = kernel32.NewProc("RtlMoveMemory")
)

const (
	unicodeText = 13 // CF_UNICODETEXT
	moveable    = 2  // GMEM_MOVEABLE
	maxClip     = 16 << 20
)

// withClipboard runs f while holding the clipboard, which belongs to a thread and
// may be held by another program for a moment.
func withClipboard(f func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	until := time.Now().Add(timeout)
	for {
		if ok, _, _ := openClipboard.Call(0); ok != 0 {
			break
		}
		if time.Now().After(until) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	defer closeClipboard.Call()
	f()
}

// Read returns the clipboard's text; ok is false when it holds none.
func Read() (text string, ok bool) {
	withClipboard(func() {
		h, _, _ := getClipboardData.Call(unicodeText)
		if h == 0 {
			return
		}
		size, _, _ := globalSize.Call(h)
		p, _, _ := globalLock.Call(h)
		if p == 0 {
			return
		}
		defer globalUnlock.Call(h)
		if size < 2 || size > maxClip {
			return
		}
		buf := make([]uint16, size/2)
		moveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), p, uintptr(len(buf)*2))
		for i, c := range buf {
			if c == 0 {
				buf = buf[:i]
				break
			}
		}
		text = unixLines(string(utf16.Decode(buf)))
		ok = text != ""
	})
	return text, ok
}

// Write sets the clipboard's text.
func Write(text string) {
	// The text ends at a NUL there.
	buf := append(utf16.Encode([]rune(windowsLines(text))), 0)
	withClipboard(func() {
		h, _, _ := globalAlloc.Call(moveable, uintptr(len(buf)*2))
		if h == 0 {
			return
		}
		p, _, _ := globalLock.Call(h)
		if p == 0 {
			globalFree.Call(h)
			return
		}
		moveMemory.Call(p, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2))
		globalUnlock.Call(h)
		emptyClipboard.Call()
		// From here the memory is the system's.
		if ok, _, _ := setClipboardData.Call(unicodeText, h); ok == 0 {
			globalFree.Call(h)
		}
	})
}
