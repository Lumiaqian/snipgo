package main

import (
	"fmt"
	"image"
	"image/color"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/beautify"
	"snipgo/locales"
)

func (a *app) paintPalettePinOverlay(p *pinWin, w, h float32) {
	if p == nil || len(p.paletteColors) == 0 || p.collapsed || p.editMode || p.rulerMode || p.compareMode || p.clickThrough {
		return
	}
	copyAndToast := func(val string) {
		a.copyTextToClipboard(val)
		p.setPinNotice(locales.CopiedValue(val))
	}

	renderHitBtn := func(key string, r image.Rectangle, sx, sy float32, radius float32, label, tip, val string) {
		ui.ButtonBase().Key(key).Label(label).Tooltip(tip).
			Style(s.Position(s.Absolute), s.Left(float32(r.Min.X)*sx), s.Top(float32(r.Min.Y)*sy),
				s.Width(max(12, float32(r.Dx())*sx)), s.Height(max(12, float32(r.Dy())*sy)),
				s.Radius(radius), s.ZIndex(2), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.RGBA(255, 255, 255, .08)),
					s.BorderWidth(1.5), s.BorderColor(s.Palette.Accent.Alpha(.9)))).
			ContextMenu(func(menu *ui.Menu) { buildPinMenu(menu, a.pinMenuItems(p), p.win) }).OnClick(func() { copyAndToast(val) })
	}

	if len(p.paletteColors) == 1 {
		col := p.paletteColors[0]
		dipW, dipH, rows := beautify.SwatchCardRowRects()
		sx := w / float32(max(1, dipW))
		sy := h / float32(max(1, dipH))
		fmts := [4]beautify.ColorFormat{beautify.ColorHEX, beautify.ColorRGB, beautify.ColorOKLCH, beautify.ColorTailwind}
		for i, f := range fmts {
			val := beautify.FormatColor(col, f)
			lbl := locales.CopyColorValue(beautify.ColorFormatName(f))
			renderHitBtn(fmt.Sprintf("pin-swatch-row-%d", i), rows[i], sx, sy, 8, lbl, locales.ClickCopyValue(val), val)
		}
	} else {
		dipW, dipH, rects := beautify.PaletteCardLayout(len(p.paletteColors))
		sx := w / float32(max(1, dipW))
		sy := h / float32(max(1, dipH))
		for i, r := range rects {
			if i >= len(p.paletteColors) {
				break
			}
			col := p.paletteColors[i]
			val := beautify.FormatColor(col, p.paletteFmt)
			lbl := locales.CopyColorSwatch(i+1, val)
			tip := locales.CopySwatchTip(val)
			renderHitBtn(fmt.Sprintf("pin-palette-swatch-%d", i), r, sx, sy, 10, lbl, tip, val)
		}
	}
}

func (p *pinWin) paintPinNoticeOverlay() {
	ui.DynamicOn(func() string { return p.paletteToast.Text(p.paletteToastFallback) }, func(text string) {
		if text != "" {
			ui.Row().Key("pin-palette-toast-wrap").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(8),
				s.Justify(s.Center), s.ZIndex(9)).IgnoreInput(true).Children(func() {
				tahoe.StatusBadge(text, true)
			})
		}
	})
}

func (p *pinWin) setPinNotice(msg string) {
	if p == nil {
		return
	}
	var fallback *string
	if p.win == nil {
		fallback = &p.paletteToastFallback
	}
	p.paletteToast.Set(msg, p.win, fallback)
	p.repaint()
}

func (a *app) copyPaletteCSS(p *pinWin) {
	if p == nil || len(p.paletteColors) == 0 {
		return
	}
	a.copyTextToClipboard(beautify.FormatPaletteCSS(p.paletteColors, p.paletteFmt))
	p.setPinNotice(locales.CopiedCSS())
}

func cloneColorSlice(colors []color.NRGBA) []color.NRGBA {
	if len(colors) == 0 {
		return nil
	}
	out := make([]color.NRGBA, len(colors))
	copy(out, colors)
	return out
}
