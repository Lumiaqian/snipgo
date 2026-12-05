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

func TestSaveStartupFrameAcrossDisplays(t *testing.T) {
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
	if !s.IsLive() || !s.CanSaveStartup() || ui.shown != 1 || s.frames[0].Pixels != nil {
		t.Fatal("the startup frame must be available while selection remains transparent and live")
	}
	s.BeginDrag(0, -10, 4)
	s.MoveDrag(0, 10, 20)
	s.EndDrag()
	s.SaveStartup()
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
	if s.CanSaveStartup() || s.startupFrames != nil || s.Phase() != PhaseIdle {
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
			if !s.IsLive() || s.CanSaveStartup() || ui.shown != 1 || s.startupLive != nil {
				t.Fatal("live selection should be usable without a stale startup frame")
			}
			if tc.cancel && unavailable != 0 || !tc.cancel && unavailable != 1 {
				t.Fatalf("unexpected startup failure notifications: %d", unavailable)
			}
		})
	}
}
