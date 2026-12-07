package main

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"

	"github.com/Lumiaqian/mygo-ui-sdk/behaviors"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/annotate"
	"snipgo/internal/measure"
	"snipgo/locales"
)

func (p *pinWin) togglePinEdit() {
	if p.editMode {
		p.finishPinEdit()
		return
	}
	p.rulerMode = false
	p.editMode = true
	if p.annot.Tool == annotate.ToolNone && !p.annot.HasItems() {
		p.annot.Tool = annotate.ToolArrow
	}
	if p.win != nil && !p.win.IsDestroyed() {
		p.win.Focus()
	}
	p.repaint()
}

func (p *pinWin) commitOrClosePinTextEdit() {
	commitCanvasTextEdit(p.annot, &p.textEditing, &p.textEditIdx, p.textEditX, p.textEditY, &p.textEditBuf)
}

func (p *pinWin) finishPinEdit() {
	p.commitOrClosePinTextEdit()
	p.editMode = false
	p.annotDrag = false
	p.annotEditDrg = false
	p.annot.CancelPointer()
	p.annot.ClearSelection()
	p.flattenEdits()
	p.repaint()
}

// flattenEdits 把 baseImg 与当前标注合成为 img/bmp/png，不退出编辑模式。
func (p *pinWin) flattenEdits() {
	if p.baseImg == nil {
		return
	}
	items := p.annot.Items()
	if len(items) == 0 {
		p.img = p.baseImg
		p.bmp = p.baseBmp
	} else {
		b := p.baseImg.Bounds()
		merged := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(merged, merged.Bounds(), p.baseImg, b.Min, draw.Src)
		annotate.Render(merged, image.Rect(0, 0, p.origW, p.origH), items)
		p.img = merged
		p.bmp = ui.NewBitmap(merged)
	}
	var buf bytes.Buffer
	if png.Encode(&buf, p.img) == nil {
		p.png = buf.Bytes()
	}
}

// exportPNG 返回用于复制/保存/拖出的 PNG；编辑模式下先合成进行中的标注。
func (p *pinWin) exportPNG() []byte {
	if p.editMode {
		p.flattenEdits()
	}
	return p.png
}

func (p *pinWin) paintPinEditLayer(hovered func() bool) {
	c := ui.Current()
	read := p.viewChanged.Get
	ui.Dynamic(func() {
		_ = read()
		p.paintPinAnnotations(float32(p.curW), float32(p.curH), hovered())
	})
	ui.Show(func() bool { _ = read(); return p.textEditing }, func() {
		z := max(.05, p.zoom)
		paintAnnotTextEditor("pin-text-editor", "pin-annot-text-input", float32(p.textEditX*z), float32(p.textEditY*z),
			float32(p.curW), float32(p.curH), p.annot.Color, &p.textEditBuf, false, func() { p.commitOrClosePinTextEdit(); p.repaint() })
	})
	choose := func(tool annotate.Tool) {
		p.commitOrClosePinTextEdit()
		if p.annot.Tool == tool {
			p.annot.Tool = annotate.ToolNone
		} else {
			p.annot.Tool = tool
		}
		p.annot.ClearSelection()
		p.repaint()
	}
	tools := []annotationTool{
		{iconRect, locales.Rectangle(), locales.RectangleShortcut(), annotate.ToolRect},
		{iconEllipse, locales.Ellipse(), locales.EllipseShortcut(), annotate.ToolEllipse},
		{iconArrow, locales.Arrow(), locales.ArrowShortcut(), annotate.ToolArrow},
		{iconHighlighter, locales.Highlighter(), locales.HighlighterShortcut(), annotate.ToolPen},
		{iconStep, locales.StepNumber(), locales.StepNumberShortcut(), annotate.ToolStep},
		{iconMosaic, locales.Pixelate(), locales.PixelateShortcut(), annotate.ToolMosaic},
		{iconText, locales.Text(), locales.TextToolTip(), annotate.ToolText},
		{iconSpotlight, locales.Spotlight(), locales.SpotlightToolTip(), annotate.ToolSpotlight},
		{iconErase, locales.SeamlessErase(), locales.SeamlessEraseShortcut(), annotate.ToolErase},
		{iconLoupe, locales.Magnifier(), locales.MagnifierShortcut(), annotate.ToolLoupe},
	}
	compact := func() bool {
		size := c.Size().Get()
		return size.Width < 12*min(34, textSizeFor(c, 26))+42 || size.Height < textSizeFor(c, 115)
	}
	ui.Row().Style(s.Position(s.Absolute), s.Left(4), s.Right(4), s.Bottom(4), s.ZIndex(8), s.Justify(s.End)).
		PassThrough(true).Children(func() {
		ui.Show(compact, func() {
			toolbar := behaviors.Toolbar(behaviors.ToolbarOptions{Label: locales.PinAnnotationToolbar()})
			liquidGlassCapsule(toolbar.Root.Style(s.Padding(3), s.Gap(4), s.Align(s.Center)).
				OnPointer(func(ui.PointerEvent) {}), 15, false).Children(func() {
				pinMiniIconBtn(iconEdit, locales.EditAnnotations(), locales.PinAnnotationToolbar()).Menu(func(menu *ui.Menu) {
					for _, tool := range tools {
						menu.Item(tool.label).Radio(p.annot.Tool == tool.tool).OnClick(func() { choose(tool.tool) })
					}
					menu.Separator()
					menu.Submenu(locales.PinStyleToolbar(), func(styleMenu *ui.Menu) { p.pinStyleMenu(styleMenu) })
					menu.Item(locales.UndoPinAnnotation()).Disabled(!p.annot.CanUndo()).OnClick(func() { p.annot.Undo(); p.repaint() })
					menu.Item(locales.Done()).OnClick(p.finishPinEdit)
				})
				ui.Show(func() bool { return c.Size().Get().Width >= 66 }, func() {
					pinMiniIconBtn(iconCheck, locales.Done(), "").OnClick(p.finishPinEdit)
				})
			})
		}, func() {
			ui.Column().Style(s.Gap(5), s.Align(s.End), s.MaxWidth(s.Fill)).Children(func() {
				ui.Show(func() bool { _ = read(); return p.annot.Tool != annotate.ToolNone || p.annot.Selected >= 0 }, func() {
					styleToolbar := behaviors.Toolbar(behaviors.ToolbarOptions{Label: locales.PinStyleToolbar()})
					liquidGlassCapsule(styleToolbar.Root.Style(s.Padding(4, 6), s.Gap(4), s.Align(s.Center), s.Wrap(true), s.MaxWidth(s.Fill)).
						OnPointer(func(ui.PointerEvent) {}), 16, false).Children(func() {
						paintAnnotStyleControls(styleToolbar, p.annot, "pin-palette", locales.DeletePinAnnotation(), "pin-loupe-zoom", read, p.repaint)
					})
				})
				toolbar := behaviors.Toolbar(behaviors.ToolbarOptions{Label: locales.PinAnnotationToolbar()})
				liquidGlassCapsule(toolbar.Root.Style(s.Padding(4, 6), s.Gap(2), s.Align(s.Center)).
					OnPointer(func(ui.PointerEvent) {}), 17, false).Children(func() {
					for _, tool := range tools {
						tahoe.IconToolButton(tool.icon, tool.label, tool.tip, func() bool { _ = read(); return p.annot.Tool == tool.tool }, false).
							Key(tool.tool).OnClick(func() { choose(tool.tool) })
					}
					tahoe.IconToolButton(iconUndo, locales.UndoPinAnnotation(), locales.UndoShortcut(), false, false).
						Disabled(func() bool { _ = read(); return !p.annot.CanUndo() }).
						OnClick(func() { p.commitOrClosePinTextEdit(); p.annot.Undo(); p.repaint() })
					miniPillBtn(iconCheck, locales.Done(), true).OnClick(p.finishPinEdit)
				})
			})
		})
	})
}

func (p *pinWin) pinStyleMenu(menu *ui.Menu) {
	ac := p.annot
	current, stroke, zoom := ac.Color, ac.Stroke, ac.LoupeZoom
	sel, hasSelected := ac.SelectedItem()
	if hasSelected {
		current, stroke = sel.Color, sel.Stroke
		if sel.Tool == annotate.ToolLoupe && sel.Zoom > 0 {
			zoom = sel.Zoom
		}
	}
	for i, col := range annotate.Palette {
		menu.Item(locales.ColorNumber(i + 1)).Radio(current == col).
			Trailing(fmt.Sprintf("#%02X%02X%02X", col.R, col.G, col.B)).OnClick(func() { ac.SetColor(col); p.repaint() })
	}
	menu.Separator()
	for _, item := range []struct {
		label string
		width float64
	}{
		{locales.StrokeFine(), 2}, {locales.StrokeMedium(), 3}, {locales.StrokeThick(), 6},
	} {
		menu.Item(item.label).Radio(math.Abs(stroke-item.width) < .4).OnClick(func() { ac.SetStroke(item.width); p.repaint() })
	}
	if ac.Tool == annotate.ToolLoupe || hasSelected && sel.Tool == annotate.ToolLoupe {
		menu.Submenu(locales.Magnify(), func(menu *ui.Menu) {
			for _, value := range []float64{2, 2.5, 3, 4} {
				menu.Item(fmt.Sprintf("%g×", value)).Radio(math.Abs(zoom-value) < .15).OnClick(func() { ac.SetLoupeZoom(value); p.repaint() })
			}
		})
	}
	if hasSelected {
		menu.Item(locales.DeletePinAnnotation()).Danger().OnClick(func() { ac.DeleteSelected(); p.repaint() })
	}
}

func (p *pinWin) paintPinAnnotations(w, h float32, hovered bool) {
	z := float32(max(0.05, p.zoom))
	items := p.annot.Items()
	selIdx := p.annot.Selected
	if d := p.annot.Drawing(); d != nil {
		items = append(items, *d)
	}
	var hoverLoupe *annotate.Item
	if hovered && p.hasHover && p.annot.Tool == annotate.ToolLoupe && !p.annotDrag && !p.annotEditDrg {
		ox := max(0, min(float64(p.origW), p.hoverX/float64(z)))
		oy := max(0, min(float64(p.origH), p.hoverY/float64(z)))
		if idx, _ := p.annot.HitTest(ox, oy); !(idx >= 0 && idx < len(items) && items[idx].Tool == annotate.ToolLoupe) {
			zoom := p.annot.LoupeZoom
			if zoom <= 0 {
				zoom = 2.5
			}
			hoverLoupe = &annotate.Item{
				Tool:   annotate.ToolLoupe,
				Color:  p.annot.Color,
				Stroke: p.annot.Stroke,
				P0:     annotate.PointF{X: ox, Y: oy},
				P1:     annotate.PointF{X: ox, Y: oy},
				Zoom:   zoom,
			}
		}
	}
	if len(items) > 0 || hoverLoupe != nil {
		src := canvasPreviewSource{
			bmp:  p.baseBmp,
			img:  p.baseImg,
			rect: image.Rect(0, 0, p.origW, p.origH),
		}
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0)).Style(s.Width(w), s.Height(h)).IgnoreInput(true).
			Draw(func(pt *ui.Painter, r ui.Rect) {
				paintCanvasAnnotations(pt, r, items, selIdx, 0, 0, r.X, r.Y, z, src, hoverLoupe)
			})
	}
}

func (p *pinWin) sampleRuler() (measure.Span, bool) {
	if p.img == nil || !p.hasHover || p.curW <= 0 || p.curH <= 0 {
		return measure.Span{}, false
	}
	ib := p.img.Bounds()
	px := ib.Min.X + int(math.Floor(p.hoverX*float64(ib.Dx())/float64(p.curW)))
	py := ib.Min.Y + int(math.Floor(p.hoverY*float64(ib.Dy())/float64(p.curH)))
	return measure.Cast(p.img, px, py, measure.DefaultTolerance)
}

func (p *pinWin) paintPinRuler(w, h float32) {
	sp, ok := p.sampleRuler()
	if !ok {
		return
	}
	ib := p.img.Bounds()
	sx := float32(p.curW) / float32(max(1, ib.Dx()))
	sy := float32(p.curH) / float32(max(1, ib.Dy()))
	cx := float32(p.hoverX)
	cy := float32(p.hoverY)
	x0 := float32(sp.Left-ib.Min.X) * sx
	x1 := float32(sp.Right+1-ib.Min.X) * sx
	y0 := float32(sp.Top-ib.Min.Y) * sy
	y1 := float32(sp.Bottom+1-ib.Min.Y) * sy

	ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0)).Style(s.Width(w), s.Height(h)).IgnoreInput(true).
		Draw(func(pt *ui.Painter, r ui.Rect) {
			col := s.RGB(255, 69, 58)
			pt.Line(r.X+x0, r.Y+cy, r.X+x1, r.Y+cy, 1.5, col)
			pt.Line(r.X+cx, r.Y+y0, r.X+cx, r.Y+y1, 1.5, col)
			pt.Line(r.X+x0, r.Y+cy-4, r.X+x0, r.Y+cy+4, 1.5, col)
			pt.Line(r.X+x1, r.Y+cy-4, r.X+x1, r.Y+cy+4, 1.5, col)
			pt.Line(r.X+cx-4, r.Y+y0, r.X+cx+4, r.Y+y0, 1.5, col)
			pt.Line(r.X+cx-4, r.Y+y1, r.X+cx+4, r.Y+y1, 1.5, col)
		})

	txt := fmt.Sprintf("↔ %d px  ↕ %d px", sp.WidthPx(), sp.HeightPx())
	bx := max(float32(4), min(cx+12, w-148))
	by := max(float32(4), min(cy+12, h-28))
	pal := tahoe.CurrentPalette()
	liquidGlassCapsule(

		ui.Box().Style(s.Position(s.Absolute), s.Left(bx), s.Top(by), s.Padding(4, 9)).
			IgnoreInput(true),
		12,
		false,
	).Children(func() {
		ui.Text(txt).Style(s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(pal.Text))
	})
}
