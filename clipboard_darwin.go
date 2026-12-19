//go:build darwin

package main

import (
	"net/url"
	"os"
	"path/filepath"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"snipgo/internal/cliplog"
)

var (
	selChange = objc.RegisterName("changeCount")
	selUTF8   = objc.RegisterName("UTF8String")
	selAt     = objc.RegisterName("objectAtIndex:")
	selCount  = objc.RegisterName("count")
)

func generalBoard() objc.ID {
	return objc.ID(objc.GetClass("NSPasteboard")).Send(objc.RegisterName("generalPasteboard"))
}

func boardChange() int { return int(generalBoard().Send(selChange)) }

func frontApplication() objc.ID {
	return objc.ID(objc.GetClass("NSWorkspace")).Send(objc.RegisterName("sharedWorkspace")).Send(objc.RegisterName("frontmostApplication"))
}

func frontPID() int32 {
	return int32(frontApplication().Send(objc.RegisterName("processIdentifier")))
}

func stringValue(v objc.ID) string {
	if v == 0 {
		return ""
	}
	return objc.Send[string](v, selUTF8)
}

func readBoard(excluded string) cliplog.Sample {
	front := frontApplication()
	app := stringValue(front.Send(objc.RegisterName("localizedName")))
	bundle := stringValue(front.Send(objc.RegisterName("bundleIdentifier")))
	if int(front.Send(objc.RegisterName("processIdentifier"))) == os.Getpid() || bundle == appBundleID || cliplog.Excluded(app, bundle, excluded) {
		return cliplog.Sample{}
	}
	return readBoardItems(generalBoard(), app)
}

// Inspect all declared types before asking any provider for payload data.
func readBoardItems(board objc.ID, app string) cliplog.Sample {
	empty := cliplog.Sample{}
	items := board.Send(objc.RegisterName("pasteboardItems"))
	n := int(items.Send(selCount))
	if n < 1 || n > 128 {
		return empty
	}
	formats := make([]map[string]objc.ID, n)
	for i := range n {
		types := items.Send(selAt, i).Send(objc.RegisterName("types"))
		formats[i] = map[string]objc.ID{}
		for j := 0; j < int(types.Send(selCount)); j++ {
			kind := types.Send(selAt, j)
			name := stringValue(kind)
			if cliplog.PrivateType(name) {
				return empty
			}
			formats[i][name] = kind
		}
	}
	v := cliplog.Sample{App: app}
	if formats[0]["public.file-url"] != 0 {
		for i, types := range formats {
			if types["public.file-url"] == 0 {
				return empty
			}
			raw := items.Send(selAt, i).Send(objc.RegisterName("stringForType:"), types["public.file-url"])
			u, err := url.Parse(stringValue(raw))
			if err != nil || u.Scheme != "file" || u.Host != "" && u.Host != "localhost" || !filepath.IsAbs(u.Path) {
				return empty
			}
			v.Files = append(v.Files, u.Path)
		}
		return v
	}
	item := items.Send(selAt, 0)
	for _, name := range []string{"public.utf8-plain-text", "public.url", "public.png", "public.jpeg", "public.tiff"} {
		kind := formats[0][name]
		if kind == 0 {
			continue
		}
		if name == "public.utf8-plain-text" || name == "public.url" {
			value := item.Send(objc.RegisterName("stringForType:"), kind)
			if int(value.Send(objc.RegisterName("lengthOfBytesUsingEncoding:"), nsUTF8StringEncoding)) > cliplog.MaxText {
				return empty
			}
			v.Text = stringValue(value)
			return v
		}
		data := item.Send(objc.RegisterName("dataForType:"), kind)
		size := int(data.Send(objc.RegisterName("length")))
		if size < 1 || size > cliplog.MaxImage {
			return empty
		}
		v.Image = make([]byte, size)
		data.Send(objc.RegisterName("getBytes:length:"), unsafe.Pointer(&v.Image[0]), size)
		return v
	}
	return empty
}

// Target the app that was frontmost before opening history. Never post a
// global keystroke or prompt for Accessibility access in the background.
func activatePasteTarget(pid int32) bool {
	if pid <= 0 || pid == int32(os.Getpid()) {
		return false
	}
	var allowed func() bool
	purego.RegisterLibFunc(&allowed, purego.RTLD_DEFAULT, "CGPreflightPostEventAccess")
	if !allowed() {
		return false
	}
	target := objc.ID(objc.GetClass("NSRunningApplication")).Send(objc.RegisterName("runningApplicationWithProcessIdentifier:"), pid)
	return objc.Send[bool](target, objc.RegisterName("activateWithOptions:"), uintptr(2))
}

func sendPaste(pid int32) {
	var key func(uintptr, uint16, bool) uintptr
	var flags func(uintptr, uint64)
	var post func(int32, uintptr)
	var release func(uintptr)
	purego.RegisterLibFunc(&key, purego.RTLD_DEFAULT, "CGEventCreateKeyboardEvent")
	purego.RegisterLibFunc(&flags, purego.RTLD_DEFAULT, "CGEventSetFlags")
	purego.RegisterLibFunc(&post, purego.RTLD_DEFAULT, "CGEventPostToPid")
	purego.RegisterLibFunc(&release, purego.RTLD_DEFAULT, "CFRelease")
	for _, down := range []bool{true, false} {
		event := key(0, 9, down) // kVK_ANSI_V
		if event != 0 {
			flags(event, 1<<20)
			post(pid, event)
			release(event)
		}
	}
}
