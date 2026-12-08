//go:build darwin

package capture

import (
	"image"
	"os"

	"snipgo/internal/capturediag"
)

// DiagnosticWindows samples WindowServer order within the selected area.
// It does not read titles, capture pixels, or change window visibility.
func DiagnosticWindows(t *capturediag.Trace, step string, rect image.Rectangle) {
	if !t.Active() || rect.Empty() || !initWindowSymbols() {
		return
	}
	list := cgWindowListCopyWindowInfo(cgWindowListOptionOnScreenOnly|cgWindowListExcludeDesktopElements, 0)
	if list == 0 {
		t.Record(capturediag.Event{Step: step, Result: "unavailable", Rect: &rect})
		return
	}
	defer cfRelease(list)
	var windows []capturediag.Window
	for i, count := 0, cfArrayGetCount(list); i < count; i++ {
		row := cfArrayGetValueAtIndex(list, i)
		id, ok := dictInt32(row, keyWindowNumber)
		if !ok || id == 0 {
			continue
		}
		var data uintptr
		var bounds cgRect
		if !cfDictionaryGetValueIfPresent(row, keyWindowBounds, &data) ||
			!cgRectMakeWithDictionaryRepresentation(data, &bounds) ||
			!image.Rect(int(bounds.X), int(bounds.Y), int(bounds.X+bounds.W), int(bounds.Y+bounds.H)).Overlaps(rect) {
			continue
		}
		layer, _ := dictInt32(row, keyWindowLayer)
		pid, _ := dictInt32(row, keyWindowOwnerPID)
		windows = append(windows, capturediag.Window{ID: uint32(id), Layer: layer, Visible: true, Own: int(pid) == os.Getpid()})
	}
	t.Windows(step, rect, windows)
}
