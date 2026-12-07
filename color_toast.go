package main

import (
	"image"
	"image/color"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/beautify"
	"snipgo/locales"
)

type colorToastWin struct {
	win      *mygo.Window
	gen      int
	text     string
	hasColor bool
	col      color.NRGBA
}

func (a *app) copyTextToClipboard(text string) {
	if text == "" {
		return
	}
	if a.clipboardTextHook != nil {
		a.clipboardTextHook(text)
		return
	}
	if mygo.App.IsReady() {
		mygo.Clipboard.WriteText(text)
	}
}

func swatchAdaptiveBorder(col color.NRGBA) s.Color {
	if beautify.RelativeLuminance(col) < 0.2 {
		return s.RGBA(255, 255, 255, 0.42)
	}
	return s.RGBA(0, 0, 0, 0.22)
}

func paintColorToast(text string, col color.NRGBA) {
	liquidGlassCapsule(ui.Row().Key("color-copy-toast").Style(s.Width(s.Fill), s.Height(s.Fill),
		s.Padding(0, 12), s.Gap(8), s.Align(s.Center)), 18, false).Children(func() {
		ui.Box().Key("color-toast-swatch").
			Style(s.Width(14), s.Height(14)).
			Style(s.Radius(7), s.NoShrink(true), s.Background(s.RGB(col.R, col.G, col.B)), s.BorderWidth(1), s.BorderColor(swatchAdaptiveBorder(col)))
		ui.Text(locales.CopiedValue(text)).
			Style(s.FontSize(textSize(12)), s.FontWeight(600), s.FontFeatures("tnum"), s.NoWrap(true), s.MaxLines(1), s.Ellipsis("…"), s.Grow(1), s.TextColor(s.Palette.Text))
	})
}

func toastWidthForText(displayText string) int {
	textW := 0
	for _, r := range displayText {
		if r > 127 {
			textW += 13
		} else {
			textW += 8
		}
	}
	return max(144, min(360, 56+textW))
}

func paintActionToast(text string) {
	liquidGlassCapsule(ui.Row().Key("action-copy-toast").Style(s.Width(s.Fill), s.Height(s.Fill),
		s.Padding(0, 12), s.Gap(7), s.Align(s.Center)), 18, false).Children(func() {
		ui.Icon(iconCheck).
			Style(s.FontSize(textSize(13.5)), s.TextColor(s.Palette.Accent))
		ui.Text(text).
			Style(s.FontSize(textSize(12)), s.FontWeight(600), s.FontFeatures("tnum"), s.NoWrap(true), s.MaxLines(1), s.Ellipsis("…"), s.Grow(1), s.TextColor(s.Palette.Text))
	})
}

func (a *app) showColorToast(text string, col color.NRGBA) {
	if text == "" {
		return
	}
	a.showToastWindow(text, true, col, nil)
}

func (a *app) showActionToast(text string) {
	if text == "" {
		return
	}
	a.showToastWindow(text, false, color.NRGBA{}, nil)
}

func (a *app) showMicrophoneSettingsToast() {
	a.showToastWindow(locales.MicUnavailable(), false, color.NRGBA{}, func() {
		go mygo.Shell.OpenExternal("x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone")
	})
}

func (a *app) showToastWindow(text string, hasColor bool, col color.NRGBA, settings func()) {
	if text == "" || !mygo.App.IsReady() {
		return
	}
	gen := 1
	if a.colorToast != nil {
		gen = a.colorToast.gen + 1
	}
	a.closeColorToast()

	displayText := text
	if hasColor {
		displayText = locales.CopiedValue(text)
	}
	scale := float32(max(1, mygo.Theme.Preferences().TextScale))
	w := int(float32(toastWidthForText(displayText)) * scale)
	lifetime := 1400 * time.Millisecond
	if settings != nil {
		w += int(110 * scale)
		lifetime = 8 * time.Second
	}
	h := int(36 * scale)
	pt := mygo.Screen.CursorScreenPoint()
	x, y := pt.X+16, pt.Y+18
	for _, d := range mygo.Screen.Displays() {
		db := image.Rect(d.Bounds.X, d.Bounds.Y, d.Bounds.X+d.Bounds.Width, d.Bounds.Y+d.Bounds.Height)
		if image.Pt(pt.X, pt.Y).In(db) {
			if x+w > db.Max.X-8 {
				x = pt.X - w - 12
			}
			if y+h > db.Max.Y-8 {
				y = pt.Y - h - 12
			}
			x = max(db.Min.X+8, min(x, db.Max.X-w-8))
			y = max(db.Min.Y+8, min(y, db.Max.Y-h-8))
			break
		}
	}

	col.A = 255
	toast := &colorToastWin{gen: gen, text: text, hasColor: hasColor, col: col}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:           locales.ActionToastTitle(),
		Width:           w,
		Height:          h,
		X:               x,
		Y:               y,
		Hidden:          true,
		Frameless:       true,
		Transparent:     true,
		Panel:           true,
		AlwaysOnTop:     true,
		SkipTaskbar:     true,
		DisableResize:   true,
		DisableMaximize: true,
		Content:         ui.View(func() { paintToastView(toast, settings) }),
	})
	toast.win = win
	a.colorToast = toast
	preparePinWindow(win)
	applyWindowAppearance(win, a.cfg.ThemeAppearance)
	win.SetIgnoreMouseEvents(settings == nil)
	if settings != nil {
		win.SetContentProtection(true)
	}
	win.ShowInactive()

	time.AfterFunc(lifetime, func() {
		mygo.RunOnMain(func() {
			if a.quitting || a.colorToast == nil || a.colorToast.gen != gen {
				return
			}
			a.closeColorToast()
		})
	})
}

func paintToastView(toast *colorToastWin, settings func()) {
	withAppTheme(func() {
		switch {
		case settings != nil:
			liquidGlassCapsule(ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 10), s.Align(s.Center), s.Gap(8)), 18, false).Children(func() {
				ui.Text(toast.text).Style(s.Grow(1), s.MinWidth(0), s.FontSize(textSize(12)), s.SingleLine(true), s.Ellipsis("…"))
				miniPillBtn(nil, locales.OpenSettings(), false).OnClick(settings)
			})
		case toast.hasColor:
			paintColorToast(toast.text, toast.col)
		default:
			paintActionToast(toast.text)
		}
	})
}

func (a *app) closeColorToast() {
	if a.colorToast == nil {
		return
	}
	w := a.colorToast.win
	a.colorToast.win = nil
	if w != nil && !w.IsDestroyed() {
		w.Close()
	}
}
