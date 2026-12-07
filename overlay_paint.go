package main

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"github.com/Lumiaqian/mygo-ui-sdk/behaviors"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/annotate"
	"snipgo/internal/beautify"
	"snipgo/internal/session"
	"snipgo/locales"
)

func (a *app) paintMask(o *overlay, canvasHovered bool) {
	hole := image.Rectangle{}
	rect, locked, hasRect := a.session.ActiveRect()
	if hasRect {
		hole = localSelection(o.bounds, rect)
	}
	win := image.Rect(0, 0, o.bounds.Dx(), o.bounds.Dy())
	_, border := dimBands(win, hole)
	accent := tahoe.CurrentPalette().Accent
	if a.session.WindowOnly() {
		accent = s.RGB(52, 199, 89)
	}
	if !border.Empty() {
		strokeW := float32(1.5)
		if !locked && !a.session.Dragging() {
			strokeW = 2
		}
		// Borders draw inward. Expand both outlines so the bright inner edge meets the actual selection.
		for i, outline := range []struct {
			width float32
			color s.Color
		}{
			{strokeW + 1.25, s.RGB(18, 24, 32)},
			{strokeW, accent.Mix(s.RGB(255, 255, 255), .8)},
		} {
			left := max(0, float32(border.Min.X)-outline.width)
			top := max(0, float32(border.Min.Y)-outline.width)
			width := min(float32(win.Max.X), float32(border.Max.X)+outline.width) - left
			height := min(float32(win.Max.Y), float32(border.Max.Y)+outline.width) - top
			ui.Box().Key(fmt.Sprintf("overlay-sel-border-%d", i)).Style(s.Position(s.Absolute), s.Left(left), s.Top(top), s.ZIndex(3),
				s.Width(width), s.Height(height), s.BorderWidth(outline.width), s.BorderColor(outline.color)).IgnoreInput(true)
		}

		if locked {
			a.paintAnnotations(o, border, canvasHovered)
		}
	}
	if locked && !a.session.Dragging() && a.session.Annotations().Tool == annotate.ToolNone {
		for idx, gp := range session.HandlePoints(rect) {
			lx := gp.X - o.bounds.Min.X
			ly := gp.Y - o.bounds.Min.Y
			if lx < -4 || lx > win.Max.X+4 || ly < -4 || ly > win.Max.Y+4 {
				continue
			}
			ui.Box().Key(fmt.Sprintf("overlay-handle-%d", idx)).Style(s.Position(s.Absolute), s.Left(float32(lx)-4.5), s.Top(float32(ly)-4.5),
				s.ZIndex(4), s.Width(9), s.Height(9), s.Radius(4.5), s.Background(accent), s.BorderWidth(1.5), s.BorderColor(s.RGB(255, 255, 255)),
				s.Shadow(s.BoxShadow{Spread: 1, Color: s.RGB(18, 24, 32)})).IgnoreInput(true)
		}
	}
	nativeGlass := o.bitmap == nil
	pal := tahoe.CurrentPalette()
	if hasRect && !border.Empty() && a.ownsPoint(o, rect.Min) {
		pxW, pxH := a.session.PixelSize(rect)
		if label := formatSizeLabel(rect.Dx(), rect.Dy(), pxW, pxH); label != "" {
			if a.session.WindowOnly() {
				label = locales.SingleWindowSize(label)
			}
			labelStyle := s.Of(s.FontSize(tahoe.TextSize(12)), s.FontWeight(600), s.NoWrap(true))
			ink := ui.Current().ShapeText(label, labelStyle, 0)
			pos := hudTopLeft(win, border, int(math.Ceil(float64(ink.Width+20))), int(math.Ceil(float64(ink.Height+8))))
			ui.Row().Key("overlay-size-hud").IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(float32(pos.X)),
				s.Top(float32(pos.Y)), s.ZIndex(5), s.Radius(999), s.Padding(3, 9), s.Background(s.RGB(18, 24, 32)),
				s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, .42)), s.TextColor(s.RGB(255, 255, 255))).Children(func() {
				ui.Text(label).Style(labelStyle)
			})
		}
	}
	if a.session.AutoOCR() && a.ownsCursorDisplay(o) {
		ui.Row().Key("overlay-ocr-banner-wrap").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(44), s.Justify(s.Center), s.ZIndex(6)).IgnoreInput(true).
			Children(func() {
				liquidGlassCapsule(

					ui.Row().Key("overlay-ocr-banner").
						Style(s.MinHeight(34), s.MaxWidth(float32(max(1, win.Dx()-24))), s.Padding(6, 14), s.Gap(7), s.Align(s.Center)),
					17,
					nativeGlass,
				).Children(func() {
					ui.Icon(iconOCR).Style(s.FontSize(14), s.TextColor(pal.Accent))
					ui.Text(locales.OcrOverlayHint()).
						Style(s.FontSize(tahoe.TextSize(12)), s.FontWeight(500), s.TextColor(pal.Text))
				})
			})
	}
	if a.session.ColorPickerMode() && len(a.session.PickedColors()) == 0 && a.ownsCursorDisplay(o) {
		ui.Row().Key("overlay-picker-banner-wrap").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(44), s.Justify(s.Center), s.ZIndex(6)).IgnoreInput(true).
			Children(func() {
				liquidGlassCapsule(

					ui.Row().Key("overlay-picker-banner").
						Style(s.MinHeight(34), s.MaxWidth(float32(max(1, win.Dx()-24))), s.Padding(6, 14), s.Gap(7), s.Align(s.Center)),
					17,
					nativeGlass,
				).Children(func() {
					ui.Icon(iconPalette).Style(s.FontSize(14), s.TextColor(pal.Accent))
					ui.Text(locales.PickerOverlayHint()).
						Style(s.FontSize(tahoe.TextSize(12)), s.FontWeight(500), s.TextColor(pal.Text))
				})
			})
	}
	if a.session.MeasureMode() {
		a.paintRuler(o, win)
	} else if a.session.ShowLoupe() {
		a.paintLoupe(o, win)
	}
}

func subtractRects(bands []image.Rectangle, holes []image.Rectangle) []image.Rectangle {
	for _, h := range holes {
		h = h.Canon()
		if h.Empty() {
			continue
		}
		var next []image.Rectangle
		for _, b := range bands {
			inter := b.Intersect(h)
			if inter.Empty() {
				next = append(next, b)
				continue
			}
			if inter.Min.Y > b.Min.Y {
				next = append(next, image.Rect(b.Min.X, b.Min.Y, b.Max.X, inter.Min.Y))
			}
			if inter.Max.Y < b.Max.Y {
				next = append(next, image.Rect(b.Min.X, inter.Max.Y, b.Max.X, b.Max.Y))
			}
			if inter.Min.X > b.Min.X {
				next = append(next, image.Rect(b.Min.X, inter.Min.Y, inter.Min.X, inter.Max.Y))
			}
			if inter.Max.X < b.Max.X {
				next = append(next, image.Rect(inter.Max.X, inter.Min.Y, b.Max.X, inter.Max.Y))
			}
		}
		bands = next
	}
	return bands
}

func paintAnnotTextEditor(
	boxID, inputID string,
	anchorX, anchorY, areaW, areaH float32,
	col color.NRGBA,
	buf *string,
	nativeGlass bool,
	onCommit func(),
) {
	draft := ui.NewSignal(*buf)
	width := func() float32 {
		maxWidth := max(1, areaW-16)
		desired := 76 + float32(len([]rune(draft.Get())))*13
		return min(maxWidth, max(220, desired))
	}
	left := func() float32 { return max(8, min(anchorX, max(8, areaW-width()-8))) }
	top := max(8, min(anchorY, max(8, areaH-42)))
	liquidGlassCapsule(ui.Row().Key(boxID).Style(s.Position(s.Absolute), s.Left(left), s.Top(top), s.Width(width),
		s.ZIndex(12), s.Padding(4, 6), s.Gap(6), s.Align(s.Center)), 12, nativeGlass).
		Style(s.BorderWidth(1.5), s.BorderColor(s.RGB(col.R, col.G, col.B))).Children(func() {
		input := tahoe.TextInput(draft).Placeholder(locales.AnnotationPlaceholder()).
			OnChange(func() { *buf = draft.Peek() }).OnSubmit(func() {
			*buf = draft.Peek()
			if onCommit != nil {
				onCommit()
			}
		})
		input.Key(inputID).Label(locales.AnnotationInput()).AutoFocus().
			Style(s.Grow(1), s.MinWidth(0), s.Radius(8))
	})
}

func (a *app) paintTextEditor(o *overlay) {
	if !a.textEditing {
		return
	}
	pt := image.Pt(int(math.Floor(a.textEditX)), int(math.Floor(a.textEditY)))
	if !a.ownsPoint(o, pt) {
		return
	}
	paintAnnotTextEditor(

		"overlay-text-editor",
		"annot-text-input",
		float32(pt.X-o.bounds.Min.X),
		float32(pt.Y-o.bounds.Min.Y),
		float32(o.bounds.Dx()),
		float32(o.bounds.Dy()),
		a.session.Annotations().Color,
		&a.textEditBuf,
		o.bitmap == nil,
		func() {
			a.commitOrCloseTextEdit()
			a.invalidateAll()
		},
	)
}

func (a *app) paintRuler(o *overlay, win image.Rectangle) {
	c := ui.Current()
	rd, ok := a.session.SampleRuler()
	if !ok {
		return
	}
	pt := image.Pt(int(math.Floor(rd.OriginX)), int(math.Floor(rd.OriginY)))
	if !pt.In(o.bounds) {
		return
	}
	ox := float32(o.bounds.Min.X)
	oy := float32(o.bounds.Min.Y)
	cx := float32(rd.OriginX) - ox
	cy := float32(rd.OriginY) - oy
	x0 := float32(rd.LeftDIP) - ox
	x1 := float32(rd.RightDIP) - ox
	y0 := float32(rd.TopDIP) - oy
	y1 := float32(rd.BottomDIP) - oy

	ui.Box().Key("overlay-ruler-lines").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.ZIndex(6)).Style(s.Width(float32(win.Dx())), s.Height(float32(win.Dy()))).
		IgnoreInput(true).
		Draw(func(p *ui.Painter, r ui.Rect) {
			lineCol := s.RGB(255, 69, 58)
			p.Line(r.X+x0, r.Y+cy, r.X+x1, r.Y+cy, 1.5, lineCol)
			p.Line(r.X+cx, r.Y+y0, r.X+cx, r.Y+y1, 1.5, lineCol)
			// 两端止动短线
			p.Line(r.X+x0, r.Y+cy-5, r.X+x0, r.Y+cy+5, 1.5, lineCol)
			p.Line(r.X+x1, r.Y+cy-5, r.X+x1, r.Y+cy+5, 1.5, lineCol)
			p.Line(r.X+cx-5, r.Y+y0, r.X+cx+5, r.Y+y0, 1.5, lineCol)
			p.Line(r.X+cx-5, r.Y+y1, r.X+cx+5, r.Y+y1, 1.5, lineCol)
		})

	badge := locales.RulerMeasurements(rd.WidthPx, rd.WidthDIP, rd.HeightPx, rd.HeightDIP)
	fontSize := tahoe.TextSize(11)
	width := c.ShapeText(badge, s.FontSize(fontSize), 0).Width
	badgeWidth := min(float32(win.Dx()-16), max(240, width+20))
	pos := loupePos(win, image.Pt(int(cx), int(cy)), int(badgeWidth), 32)
	pal := tahoe.CurrentPalette()
	liquidGlassCapsule(

		ui.Row().Key("overlay-ruler-badge").Style(s.Position(s.Absolute), s.Left(float32(pos.X)), s.Top(float32(pos.Y)), s.ZIndex(7), s.MaxWidth(badgeWidth), s.Padding(5, 10), s.Gap(6), s.Align(s.Center)).
			IgnoreInput(true),
		13,
		o.bitmap == nil,
	).Children(func() {
		ui.Box().Style(s.Width(6), s.Height(6)).Style(s.Radius(3), s.NoShrink(true), s.Background(s.RGB(255, 69, 58)))
		ui.Text(badge).Style(s.FontSize(11.5), s.FontWeight(500), s.FontFeatures("tnum"), s.TextColor(pal.Text))
	})
}

func (a *app) paintLoupe(o *overlay, win image.Rectangle) {
	c := ui.Current()
	textSecondary := tahoe.CurrentPalette().TextSecondary
	gx, gy, ok := a.session.Cursor()
	if !ok {
		return
	}
	pt := image.Pt(int(math.Floor(gx)), int(math.Floor(gy)))
	if !pt.In(o.bounds) {
		return
	}
	loupe, ok := a.session.SampleLoupe(5)
	if !ok || loupe.Side <= 0 {
		return
	}

	const pad = float32(7)
	format := a.session.ColorFormat()
	value := beautify.FormatColor(loupe.Center, format)
	if format == beautify.ColorTailwind {
		value = beautify.FormatTailwindLabel(loupe.Center)
	}
	tag := beautify.ColorFormatName(format)
	hint := locales.LoupeHint(loupe.DIP.X, loupe.DIP.Y)
	grid := max(1, min(float32(win.Dx()-22), max(154, tahoe.TextSize(118))))
	width := grid + 2*pad
	tagText := s.Of(s.FontSize(tahoe.TextSize(9.5)), s.FontWeight(700))
	tagInk := c.ShapeText(tag, tagText, 0)
	valueHeight := c.ShapeText(value, s.Of(s.FontSize(tahoe.TextSize(11)), s.FontWeight(600)), max(1, grid-tagInk.Width-30)).Height
	hintHeight := c.ShapeText(hint, s.FontSize(tahoe.TextSize(9.5)), grid).Height
	height := int(math.Ceil(float64(grid + 2*pad + max(valueHeight, tagInk.Height+4) + hintHeight + 12)))
	pos := loupePos(win, pt.Sub(o.bounds.Min), int(width), height)
	liquidGlassCapsule(ui.Column().Key("overlay-loupe").Style(s.Position(s.Absolute),
		s.Left(float32(pos.X)), s.Top(float32(pos.Y)), s.ZIndex(6), s.Width(width),
		s.Padding(pad), s.Gap(4)).IgnoreInput(true), 16, o.bitmap == nil).Children(func() {
		colorPickerGlassBacking(16)
		ui.Box().Style(s.Width(grid), s.Height(grid), s.Radius(8), s.Overflow(s.Clip), s.Shrink(0)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				drawLoupeGrid(p, r, loupe, grid/float32(loupe.Side))
			})
		ui.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
			sw := loupe.Center
			ui.Box().Style(s.Width(12), s.Height(12), s.Radius(4), s.Shrink(0), s.Background(s.RGB(sw.R, sw.G, sw.B)),
				s.BorderWidth(1), s.BorderColor(swatchAdaptiveBorder(sw)))
			ui.Text(value).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(textSize(11)), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(s.Palette.Text))
			ui.Row().Style(s.Align(s.Center), s.Padding(2, 5), s.Radius(99), s.Shrink(0),
				s.Background(s.LightDark(s.RGB(36, 45, 60), s.RGB(232, 237, 248))),
				s.TextColor(s.LightDark(s.RGB(255, 255, 255), s.RGB(20, 27, 39)))).Children(func() {
				ui.Text(tag).Style(s.FontSize(textSize(9.5)), s.FontWeight(700), s.NoWrap(true))
			})
		})
		ui.Text(hint).Style(s.FontSize(textSize(9.5)), s.FontFeatures("tnum"), s.TextColor(textSecondary))
	})
}

func colorPickerGlassBacking(radius float32) {
	// Keep small labels legible even when a sampled color behind the glass
	// matches the foreground. Draw inside the rim, behind the contents.
	ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(1), s.Top(1), s.Right(1), s.Bottom(1),
		s.Radius(radius-1), s.Background(s.LightDark(s.RGBA(251, 252, 255, .88), s.RGBA(24, 29, 37, .88))))
}

func (a *app) ownsCursorDisplay(o *overlay) bool {
	if o == nil {
		return false
	}
	if gx, gy, ok := a.session.Cursor(); ok {
		return a.ownsPoint(o, image.Pt(int(math.Floor(gx)), int(math.Floor(gy))))
	}
	return len(a.overlays) > 0 && o == a.overlays[0]
}

func (a *app) paintPickedPaletteBar(o *overlay, win image.Rectangle) {
	ui.Dynamic(func() {
		_ = o.changed.Get()
		if a.ownsCursorDisplay(o) {
			a.paintPaletteColors(o, win)
		}
	})
}

func (a *app) paintPaletteColors(o *overlay, win image.Rectangle) {
	colors := a.session.PickedColors()
	if len(colors) == 0 {
		return
	}
	format := a.session.ColorFormat()
	ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(14), s.Justify(s.Center), s.ZIndex(11)).
		PassThrough(true).Children(func() {
		tb := behaviors.Toolbar(behaviors.ToolbarOptions{Label: locales.CollectedPalette()})
		liquidGlassCapsule(tb.Root.Key("overlay-palette-toolbar").Style(s.MinHeight(textSize(34)), s.MaxWidth(float32(win.Dx()-24)),
			s.Padding(4, 10), s.Gap(5), s.Align(s.Center), s.Wrap(true)).OnPointer(func(ui.PointerEvent) {}), 17, o.bitmap == nil).
			Children(func() {
				colorPickerGlassBacking(17)
				ui.Icon(iconPalette).AccessHidden(true).Style(s.FontSize(textSize(13.5)), s.TextColor(s.Palette.Accent))
				ui.Text(locales.PaletteSize(len(colors))).Style(s.FontSize(textSize(11.5)), s.FontWeight(500))
				for i, col := range colors {
					formatted := beautify.FormatColor(col, format)
					tip := locales.PaletteSwatchTip(locales.FormatSeparator(formatted, beautify.FormatTailwindLabel(col)))
					ui.ButtonBase().Key(i).Label(locales.CopyColorPoint(i+1, formatted)).Tooltip(tip).
						Style(s.Width(18), s.Height(18), s.Radius(9), s.Shrink(0), s.Background(s.RGB(col.R, col.G, col.B)),
							s.BorderWidth(1.5), s.BorderColor(swatchAdaptiveBorder(col)), s.Cursor(s.CursorPointer),
							s.Hover(s.Scale(1.12), s.BorderWidth(2), s.BorderColor(s.Palette.Accent))).
						OnPointer(func(ev ui.PointerEvent) {
							if ev.Kind == ui.PointerPress && (ev.Button == 1 || ev.Button == 0 && ev.Mods == ui.Ctrl) {
								if a.session.RemovePickedColor(i) {
									a.paletteBarNotice.Set("", o.win, &a.paletteNoticeText)
									a.invalidateAll()
								}
							}
						}).OnClick(func() {
						a.copyTextToClipboard(formatted)
						a.showColorToast(formatted, col)
						a.paletteBarNotice.Set(locales.CopiedValue(formatted), o.win, &a.paletteNoticeText)
					})
				}
				miniPillBtnLabeled(nil, beautify.ColorFormatName(format), locales.SwitchColorFormat(), false).OnClick(func() {
					a.session.CycleColorFormat()
					a.invalidateAll()
				})
				if len(colors) == 2 {
					grade := beautify.WCAGGrade(beautify.ContrastRatio(colors[0], colors[1]))
					tahoe.StatusBadge(beautify.FormatContrastSummary(colors[0], colors[1]), grade != "Fail").Tooltip(locales.WcagContrastTip())
				}
				ui.DynamicOn(func() string { return a.paletteBarNotice.Text(a.paletteNoticeText) }, func(text string) {
					tahoe.StatusBadge(text, true)
				})
				miniPillBtnLabeled(iconCopy, locales.CopyCode(), locales.CopyCSSVariables(), false).OnClick(func() {
					a.copyTextToClipboard(beautify.FormatPaletteCSS(colors, format))
					a.showColorToast(locales.CssVariables(), colors[0])
					a.paletteBarNotice.Set(locales.CopiedCSS(), o.win, &a.paletteNoticeText)
				})
				miniPillBtnLabeled(iconPin, locales.PinPaletteShortcut(), locales.PinPaletteTip(), true).
					OnClick(func() { a.deferUI(func() { a.session.PinPickedPalette() }) })
				miniPillBtnLabeled(iconClose, locales.Clear(), locales.ClearPaletteTip(), false).OnClick(func() {
					a.session.ClearPickedColors()
					a.paletteBarNotice.Set("", o.win, &a.paletteNoticeText)
					a.invalidateAll()
				})
			})
	})
}

func drawLoupeGrid(p *ui.Painter, r ui.Rect, loupe session.Loupe, cell float32) {
	side := loupe.Side
	for y := range side {
		for x := range side {
			px := loupe.Grid[y*side+x]
			cellRect := ui.Rect{
				X: r.X + float32(x)*cell,
				Y: r.Y + float32(y)*cell,
				W: cell,
				H: cell,
			}
			p.Fill(cellRect, s.RGB(px.R, px.G, px.B), 0)
		}
	}
	gridColor := s.RGBA(255, 255, 255, .18)
	if beautify.RelativeLuminance(loupe.Center) >= .35 {
		gridColor = s.RGBA(0, 0, 0, .18)
	}
	for i := 1; i < side; i++ {
		off := float32(i) * cell
		p.Line(r.X+off, r.Y, r.X+off, r.Y+r.H, 1, gridColor)
		p.Line(r.X, r.Y+off, r.X+r.W, r.Y+off, 1, gridColor)
	}
	mid := float32(side/2) * cell
	accent := s.RGBA(0, 168, 255, 0.9)
	p.Border(ui.Rect{X: r.X + mid, Y: r.Y + mid, W: cell, H: cell}, accent, 1.5, 0)
	p.Border(r, gridColor, 1, 0)
}

func (a *app) ownsPoint(o *overlay, pt image.Point) bool {
	if pt.In(o.bounds) {
		return true
	}
	for _, other := range a.overlays {
		if pt.In(other.bounds) {
			return false
		}
	}
	return len(a.overlays) > 0 && o == a.overlays[0]
}

func localSelection(bounds, sel image.Rectangle) image.Rectangle {
	return image.Rect(
		sel.Min.X-bounds.Min.X,
		sel.Min.Y-bounds.Min.Y,
		sel.Max.X-bounds.Min.X,
		sel.Max.Y-bounds.Min.Y,
	)
}

func hudTopLeft(win, border image.Rectangle, width, height int) image.Point {
	const gap = 6
	x := max(win.Min.X+gap, min(border.Min.X, win.Max.X-width-gap))
	y := border.Min.Y - height - gap
	if y < win.Min.Y+gap {
		y = border.Min.Y + gap
	}
	return image.Pt(x, max(win.Min.Y+gap, min(y, win.Max.Y-height-gap)))
}

const captureToolbarGap = 8

func placeCaptureToolbar(win, border image.Rectangle, barW, barH int) behaviors.PlacementResult {
	return behaviors.PlaceFloating(win, border, image.Pt(barW, barH), behaviors.PlacementOptions{
		PreferredSide:  behaviors.SideBottom,
		Align:          behaviors.AlignEnd,
		Gap:            captureToolbarGap,
		InsideFallback: true,
	})
}

func loupePos(win image.Rectangle, cursor image.Point, boxW, boxH int) image.Point {
	const offset = 20
	x := cursor.X + offset
	if x+boxW+8 > win.Max.X {
		x = cursor.X - boxW - offset
	}
	y := cursor.Y + offset
	if y+boxH+8 > win.Max.Y {
		y = cursor.Y - boxH - offset
	}
	x = max(win.Min.X+6, min(x, win.Max.X-boxW-6))
	y = max(win.Min.Y+6, min(y, win.Max.Y-boxH-6))
	return image.Pt(x, y)
}

func formatSizeLabel(dipW, dipH, pxW, pxH int) string {
	if dipW <= 0 || dipH <= 0 {
		return ""
	}
	if pxW <= 0 || pxH <= 0 || (pxW == dipW && pxH == dipH) {
		return fmt.Sprintf("%d × %d px", dipW, dipH)
	}
	return fmt.Sprintf("%d × %d (%d × %d px)", dipW, dipH, pxW, pxH)
}

func dimBands(win, hole image.Rectangle) (bands []image.Rectangle, border image.Rectangle) {
	win = win.Canon()
	hole = hole.Canon().Intersect(win)
	if hole.Empty() {
		if !win.Empty() {
			bands = append(bands, win)
		}
		return bands, image.Rectangle{}
	}
	if hole.Min.Y > win.Min.Y {
		bands = append(bands, image.Rect(win.Min.X, win.Min.Y, win.Max.X, hole.Min.Y))
	}
	if hole.Max.Y < win.Max.Y {
		bands = append(bands, image.Rect(win.Min.X, hole.Max.Y, win.Max.X, win.Max.Y))
	}
	if hole.Min.X > win.Min.X {
		bands = append(bands, image.Rect(win.Min.X, hole.Min.Y, hole.Min.X, hole.Max.Y))
	}
	if hole.Max.X < win.Max.X {
		bands = append(bands, image.Rect(hole.Max.X, hole.Min.Y, win.Max.X, hole.Max.Y))
	}
	return bands, hole
}
