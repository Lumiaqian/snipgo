package session

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"snipgo/internal/capturediag"
	"snipgo/internal/crop"
)

type diagnosticUI struct {
	fakeUI
	onHide func()
}

func (u *diagnosticUI) HideSelection() { u.onHide() }

func TestCaptureDiagnosticsCopy(t *testing.T) {
	for _, tc := range []struct {
		name      string
		behind    bool
		failWrite bool
		enabled   bool
	}{
		{"front", false, false, true},
		{"back after hide", true, false, true},
		{"write error", false, true, true},
		{"disabled", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), capturediag.Filename)
			var recorder capturediag.Recorder
			recorder.SetEnabled(path, tc.enabled)
			t.Cleanup(func() { recorder.SetEnabled(path, false) })
			old := []byte("old clipboard sentinel")
			clip := &fakeClip{data: old}
			if tc.failWrite {
				clip.err = errors.New("private platform error text")
			}
			front, back := color.NRGBA{R: 220, A: 255}, color.NRGBA{B: 220, A: 255}
			pixel := front
			ui := &diagnosticUI{onHide: func() {
				if tc.behind {
					pixel = back
				}
			}}
			done := make(chan struct{}, 1)
			samples := 0
			s := &Session{
				CaptureDiagnostics: &recorder,
				DiagnosticWindows: func(trace *capturediag.Trace, step string, rect image.Rectangle) {
					samples++
					id := uint32(80081)
					if pixel == back {
						id = 80082
					}
					trace.Windows(step, rect, []capturediag.Window{{ID: id, Layer: 3, Visible: true}})
				},
				Live: func() (Snapshot, error) {
					return Snapshot{Frames: []crop.Screen{{Bounds: image.Rect(0, 0, 90, 70), Scale: 1}}}, nil
				},
				CaptureRect: func(ctx context.Context, sel image.Rectangle) (*image.NRGBA, error) {
					if capturediag.FromContext(ctx).Active() != tc.enabled {
						return nil, errors.New("unexpected trace state")
					}
					img := image.NewNRGBA(image.Rect(0, 0, sel.Dx(), sel.Dy()))
					img.SetNRGBA(0, 0, pixel)
					return img, nil
				},
				Clip:   clip,
				UI:     ui,
				OnMain: func(fn func()) { fn(); done <- struct{}{} },
			}
			s.StartLive()
			s.BeginDrag(0, 3, 5)
			s.MoveDrag(0, 35, 25)
			s.EndDrag()
			s.Copy()
			waitDone(t, done)
			if tc.failWrite && (!bytes.Equal(clip.data, old) || ui.status == "") {
				t.Fatal("failed write lost clipboard sentinel or feedback")
			}
			if !tc.enabled {
				if _, err := os.Stat(path); !os.IsNotExist(err) || samples != 0 {
					t.Fatalf("disabled diagnostics performed work: %v, %d samples", err, samples)
				}
				return
			}
			var b []byte
			deadline := time.Now().Add(time.Second)
			for time.Now().Before(deadline) {
				b, _ = os.ReadFile(path)
				if bytes.Contains(b, []byte("clipboard_write_end")) {
					break
				}
				time.Sleep(time.Millisecond)
			}
			result := "ok"
			if tc.failWrite {
				result = "error"
			}
			for _, expected := range []string{`"source":"live"`, "windows_before_hide", "windows_after_hide", "encode_end", `"step":"clipboard_write_end","result":"` + result + `"`} {
				if !strings.Contains(string(b), expected) {
					t.Fatalf("missing %q in diagnostic log: %s", expected, b)
				}
			}
			if strings.Contains(string(b), "80081") || strings.Contains(string(b), "private platform error text") {
				t.Fatal("diagnostics retained native identity or platform error text")
			}
			if !tc.failWrite && !strings.Contains(string(b), fmt.Sprintf("%x", sha256.Sum256(clip.data))) {
				t.Fatal("diagnostic output digest does not match the clipboard PNG")
			}
		})
	}
}
