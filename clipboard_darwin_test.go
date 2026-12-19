//go:build darwin

package main

import (
	"runtime"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"snipgo/internal/cliplog"
)

func TestPrivatePasteboard(t *testing.T) {
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL|purego.RTLD_LAZY); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))
	board := objc.ID(objc.GetClass("NSPasteboard")).Send(objc.RegisterName("pasteboardWithUniqueName"))
	if board == 0 {
		t.Skip("no pasteboard service")
	}
	defer board.Send(objc.RegisterName("releaseGlobally"))
	str := func(s string) objc.ID {
		return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), s)
	}
	set := func(k, v string) {
		if !objc.Send[bool](board, objc.RegisterName("setString:forType:"), str(v), str(k)) {
			t.Fatal("test pasteboard write")
		}
	}
	change := func() int { return int(board.Send(selChange)) }
	read := func(string) cliplog.Sample { return readBoardItems(board, "Fixture") }
	set("public.utf8-plain-text", "before")
	h := clipboardHistory{last: change()}
	if h.poll(change, read, "").Text != "" {
		t.Fatal("replayed old content")
	}
	board.Send(objc.RegisterName("clearContents"))
	set("public.utf8-plain-text", "你好 clipboard")
	if h.poll(change, read, "").Text != "你好 clipboard" || h.poll(change, read, "").Text != "" {
		t.Fatal("change not captured once")
	}
	h.last = change() - 1
	if v := h.poll(change, func(s string) cliplog.Sample { v := read(s); board.Send(objc.RegisterName("clearContents")); return v }, ""); v.Text != "" {
		t.Fatal("mixed clipboard generations")
	}
	set("public.utf8-plain-text", "hidden")
	set("org.nspasteboard.ConcealedType", "1")
	if read("").Text != "" {
		t.Fatal("concealed text")
	}
	board.Send(objc.RegisterName("clearContents"))
	set("public.file-url", "file:///tmp/hello%20world")
	if v := read(""); len(v.Files) != 1 || v.Files[0] != "/tmp/hello world" {
		t.Fatal("file URL")
	}
	board.Send(objc.RegisterName("clearContents"))
	raw := testHistoryPNG(5, 4)
	data := objc.ID(objc.GetClass("NSData")).Send(objc.RegisterName("dataWithBytes:length:"), &raw[0], len(raw))
	board.Send(objc.RegisterName("setData:forType:"), data, str("public.png"))
	if len(read("").Image) != len(raw) {
		t.Fatal("missing PNG")
	}
}
