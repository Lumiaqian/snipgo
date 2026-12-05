package session

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"

	"snipgo/internal/crop"
)

func TestPreviewStartupFrameAcrossDisplays(t *testing.T) {
	topology := []crop.Screen{
		{Bounds: image.Rect(-40, 0, 0, 40), Scale: 1},
		{Bounds: image.Rect(0, 0, 40, 40), Scale: 2},
	}
	captured := append([]crop.Screen(nil), topology...)
	left, right := color.NRGBA{R: 255, A: 255}, color.NRGBA{G: 255, A: 255}
	for i, col := range []color.NRGBA{left, right} {
		f := &captured[i]
		w, h := crop.PixelSize([]crop.Screen{*f}, f.Bounds)
		f.Pixels = image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(f.Pixels, f.Pixels.Bounds(), image.NewUniform(col), image.Point{}, draw.Src)
	}
	ui := &fakeUI{}
	var request int
	s := &Session{
		UI:               ui,
		Live:             func() (Snapshot, error) { return Snapshot{Frames: topology}, nil },
		KeepStartupFrame: func() bool { return true },
		Launch:           func(gen int) { request = gen },
		CaptureRect: func(_ context.Context, _ image.Rectangle) (*image.NRGBA, error) {
			t.Error("startup save must not resample the screen")
			return nil, errors.New("unexpected capture")
		},
	}
	s.StartLive()
	if request == 0 || ui.shown != 0 || s.Phase() != PhaseCapturing {
		t.Fatal("capture must start before the overlay is shown")
	}
	s.Deliver(request, Snapshot{Frames: captured}, nil)
	if s.IsLive() || !s.HasStartupFrame() || ui.shown != 1 || s.frames[0].Pixels != captured[0].Pixels {
		t.Fatal("the first selection overlay must display the captured startup frame")
	}
	s.BeginDrag(0, -10, 4)
	s.MoveDrag(0, 10, 20)
	if s.SetStartupPreview(false) != nil {
		t.Fatal("source changed during a drag")
	}
	s.EndDrag()
	if frames := s.SetStartupPreview(false); len(frames) != 2 || frames[0].Pixels != nil || !s.IsLive() {
		t.Fatal("expected transparent live views on both displays")
	}
	if !s.Nudge(2, 2, false) {
		t.Fatal("could not move the cross-display selection")
	}
	if frames := s.SetStartupPreview(true); len(frames) != 2 || frames[1].Pixels != captured[1].Pixels || s.IsLive() {
		t.Fatal("expected the retained frame back on both displays")
	}
	if got, locked, ok := s.ActiveRect(); !ok || !locked || got != image.Rect(-8, 6, 12, 22) || ui.shown != 1 {
		t.Fatalf("switch changed the selected region or reopened its window: %v, %v, %v", got, locked, ok)
	}
	s.Save()
	if len(ui.saved) != 1 {
		t.Fatalf("saved %d images", len(ui.saved))
	}
	img, err := png.Decode(bytes.NewReader(ui.saved[0]))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Size() != image.Pt(40, 32) || color.NRGBAModel.Convert(img.At(0, 0)) != left || color.NRGBAModel.Convert(img.At(39, 31)) != right {
		t.Fatalf("unexpected cross-display crop: %v, %v, %v", img.Bounds(), img.At(0, 0), img.At(39, 31))
	}
	if s.HasStartupFrame() || s.Phase() != PhaseIdle {
		t.Fatal("saving must release the startup frame and close the session")
	}
}

func TestStartupCaptureFailuresAndCancellation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result Snapshot
		err    error
		cancel bool
	}{
		{name: "capture error", err: errors.New("capture failed")},
		{name: "changed displays", result: Snapshot{Frames: []crop.Screen{redScreen()}}},
		{name: "late completion", cancel: true, result: Snapshot{Frames: []crop.Screen{redScreen()}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ui := &fakeUI{}
			var request, unavailable int
			optedIn := true
			s := &Session{
				UI: ui,
				Live: func() (Snapshot, error) {
					return Snapshot{Frames: []crop.Screen{{Bounds: image.Rect(0, 0, 30, 30), Scale: 1}}}, nil
				},
				KeepStartupFrame:          func() bool { return optedIn },
				OnStartupFrameUnavailable: func() { unavailable++ },
				Launch:                    func(gen int) { request = gen },
			}
			s.StartLive()
			if tc.cancel {
				s.Cancel()
				optedIn = false
				s.StartLive()
			}
			s.Deliver(request, tc.result, tc.err)
			if !s.IsLive() || s.HasStartupFrame() || ui.shown != 1 || s.startupLive != nil {
				t.Fatal("live selection should be usable without a stale startup frame")
			}
			if tc.cancel && unavailable != 0 || !tc.cancel && unavailable != 1 {
				t.Fatalf("unexpected startup failure notifications: %d", unavailable)
			}
		})
	}
}

func TestStartupPreviewDisablesIndependentWindowCapture(t *testing.T) {
	captured := redScreen()
	win := captured.Bounds.Inset(6)
	realtime := captured
	realtime.Pixels = nil
	s := &Session{
		UI:               &fakeUI{},
		KeepStartupFrame: func() bool { return true },
		Live: func() (Snapshot, error) {
			return Snapshot{Frames: []crop.Screen{realtime}, Windows: []image.Rectangle{win},
				WindowInfos: []WinTarget{{ID: 42, Bounds: win}}}, nil
		},
		CaptureWindow: func(context.Context, uint32, float64) (*image.NRGBA, error) {
			t.Error("unexpected window capture")
			return nil, nil
		},
	}
	s.Launch = func(gen int) { s.Deliver(gen, Snapshot{Frames: []crop.Screen{captured}}, nil) }
	s.StartLive()
	s.BeginDrag(0, float64(win.Min.X+3), float64(win.Min.Y+3))
	s.EndDrag()
	if got, locked, ok := s.ActiveRect(); !ok || !locked || got != win || s.ToggleWindowOnly() {
		t.Fatal("startup preview should crop the clicked window's region from the displayed pixels")
	}
	s.SetStartupPreview(false)
	if !s.ToggleWindowOnly() || !s.WindowOnly() {
		t.Fatal("live mode should allow independent window capture")
	}
	s.SetStartupPreview(true)
	if s.WindowOnly() || s.ToggleWindowOnly() {
		t.Fatal("switching back must use the startup image for this window region")
	}
}
