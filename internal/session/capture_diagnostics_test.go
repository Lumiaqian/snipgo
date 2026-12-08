package session

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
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
					windows := []capturediag.Window{
						{ID: 80081, Layer: 3, Visible: true, Own: true},
						{ID: 80082, Layer: 2, Visible: true},
					}
					if pixel == back {
						windows = windows[1:]
					}
					trace.Windows(step, rect, windows)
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
			if tc.failWrite {
				if !bytes.Equal(clip.data, old) || ui.status == "" {
					t.Fatal("failed write lost clipboard sentinel or feedback")
				}
			} else {
				img, err := png.Decode(bytes.NewReader(clip.data))
				if err != nil {
					t.Fatal(err)
				}
				want := front
				if tc.behind {
					want = back
				}
				if got := color.NRGBAModel.Convert(img.At(0, 0)); got != want {
					t.Fatalf("copied pixel = %v, want %v", got, want)
				}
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
			events := map[string]capturediag.Event{}
			for _, line := range bytes.Split(bytes.TrimSpace(b), []byte{'\n'}) {
				var event capturediag.Event
				if err := json.Unmarshal(line, &event); err != nil {
					t.Fatal(err)
				}
				events[event.Step] = event
			}
			frontWindow := capturediag.Window{ID: 1, Layer: 3, Visible: true, Own: true}
			backWindow := capturediag.Window{ID: 2, Layer: 2, Visible: true}
			wantBefore := []capturediag.Window{frontWindow, backWindow}
			wantAfter := wantBefore
			if tc.behind {
				frontWindow.Visible = false
				wantAfter = []capturediag.Window{backWindow, frontWindow}
			}
			if got := events["windows_before_hide"].Windows; !slices.Equal(got, wantBefore) {
				t.Fatalf("windows before hide = %+v, want %+v", got, wantBefore)
			}
			if got := events["windows_after_hide"].Windows; !slices.Equal(got, wantAfter) {
				t.Fatalf("windows after hide = %+v, want %+v", got, wantAfter)
			}
			written := "ok"
			if tc.failWrite {
				written = "error"
			}
			if events["confirm"].Source != "live" || events["encode_end"].Result != "ok" || events["clipboard_write_end"].Result != written {
				t.Fatalf("unexpected capture or output diagnostics: %s", b)
			}
			if bytes.Contains(b, []byte("private platform error text")) {
				t.Fatal("diagnostics retained platform error text")
			}
			if !tc.failWrite && events["encode_end"].SHA256 != fmt.Sprintf("%x", sha256.Sum256(clip.data)) {
				t.Fatal("diagnostic output digest does not match the clipboard PNG")
			}
		})
	}
}
