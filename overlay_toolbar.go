package main

import (
	"fmt"
	"image"
	"math"

	"github.com/Lumiaqian/mygo-ui-sdk/behaviors"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/annotate"
	"snipgo/locales"
)

func (a *app) paintStartupSource(c *ui.Context) func() {
	selected := 0
	if a.session.IsLive() {
		selected = 1
	}
	changed := -1
	ui.Row(c.Key("startup-preview-source")).Role(ui.RoleGroup).Label(locales.CaptureFrame()).Children(func() {
		changed = tahoe.CompactSegmented(c, "capture-frame", selected, []string{locales.StartupFrame(), locales.LiveFrame()})
	})
	if changed < 0 {
		return nil
	}
	return func() { a.setStartupPreview(changed == 0) }
}

func (a *app) paintToolbar(c *ui.Context, o *overlay) func() {
	sel, locked, ok := a.session.ActiveRect()
	if !ok || !locked || a.session.Dragging() || a.session.AnnotatingDrag() {
		return nil
	}
	anchorPt := image.Pt(sel.Max.X-1, sel.Max.Y-1)
	if !a.ownsPoint(o, anchorPt) {
		return nil
	}
	win := image.Rect(0, 0, o.bounds.Dx(), o.bounds.Dy())
	_, border := dimBands(win, localSelection(o.bounds, sel))
	if border.Empty() {
		return nil
	}

	ac := a.session.Annotations()
	hasSelected := ac.Selected >= 0
	showStyleControls := ac.Tool != annotate.ToolNone || hasSelected
	showSubBar := showStyleControls
	showStartupSource := a.session.HasStartupFrame()
	const (
		estBarW = 774
		edgeGap = 8
	)
	mainBarH := max(float32(40), 8+tahoe.TextSize(c, 28))
	subBarH := max(float32(38), 8+tahoe.TextSize(c, 26))
	totalH := mainBarH
	if showSubBar {
		totalH = mainBarH + 6 + subBarH
	}
	if showStartupSource {
		totalH += 6 + mainBarH
	}
	pos := toolbarTopLeft(win, border, estBarW, int(math.Ceil(float64(totalH))))
	anchorRight := border.Max.X >= min(win.Max.X-edgeGap, estBarW+edgeGap*2)

	var chosen func()
	wrap := ui.Column(c.Key("overlay-toolbar-wrap")).Absolute().
		Top(float32(pos.Y)).
		ZIndex(10).
		Gap(6)
	if anchorRight {
		wrap.Right(float32(max(edgeGap, win.Max.X-border.Max.X))).AlignItems(ui.End)
	} else {
		leftX := max(edgeGap, min(border.Min.X, win.Max.X-estBarW-edgeGap))
		wrap.Left(float32(leftX)).AlignItems(ui.Start)
	}

	nativeGlass := o.bitmap == nil
	wrap.Children(func() {
		mainTB := behaviors.Toolbar(c.Key("overlay-main-toolbar"), behaviors.ToolbarOptions{
			Label: locales.AnnotationToolbar(),
		})
		capsule := func(children func()) {
			bar := liquidGlassCapsule(c, ui.Row(c).Height(mainBarH).Padding(4, 8).Gap(1.5).AlignItems(ui.Center).Shrink(0), mainBarH/2, nativeGlass)
			_ = bar.Clicked()
			bar.Children(children)
		}
		mainTB.Root.Gap(8).Children(func() {
			capsule(func() {
				tools := [...]struct {
					label string
					tip   string
					icon  *ui.SVG
					tool  annotate.Tool
				}{
					{locales.RectangleShort(), locales.RectangleTip(), iconRect, annotate.ToolRect},
					{locales.EllipseShort(), locales.EllipseTip(), iconEllipse, annotate.ToolEllipse},
					{locales.Arrow(), locales.ArrowToolTip(), iconArrow, annotate.ToolArrow},
					{locales.HighlightShort(), locales.HighlightToolTip(), iconHighlighter, annotate.ToolPen},
					{locales.StepNumber(), locales.StepNumberToolTip(), iconStep, annotate.ToolStep},
					{locales.PixelateShort(), locales.PixelateToolTip(), iconMosaic, annotate.ToolMosaic},
					{locales.Erase(), locales.EraseToolTip(), iconErase, annotate.ToolErase},
					{locales.Spotlight(), locales.SpotlightToolTip(), iconSpotlight, annotate.ToolSpotlight},
					{locales.Text(), locales.TextToolTip(), iconText, annotate.ToolText},
					{locales.Magnify(), locales.MagnifyToolTip(), iconLoupe, annotate.ToolLoupe},
				}
				for i, t := range tools {
					if tahoe.IconToolButton(c.Key(100+i), t.icon, t.label, t.tip, ac.Tool == t.tool, false) {
						a.commitOrCloseTextEdit()
						ac.ClearSelection()
						if ac.Tool == t.tool {
							ac.Tool = annotate.ToolNone
						} else {
							ac.Tool = t.tool
						}
						a.invalidateAll()
					}
				}
			})
			capsule(func() {
				// 撤销槽位保持固定 30×30 宽度，防止绘制首笔后整个工具栏发生水平跳动。
				canUndo := ac.CanUndo()
				if tahoe.IconToolButton(c, iconUndo, locales.Undo(), locales.UndoAnnotationTip(), false, !canUndo) && canUndo {
					ac.Undo()
					a.invalidateAll()
				}

				tahoe.ToolbarDivider(c)

				if tahoe.IconToolButton(c, iconShield, locales.Redact(), locales.RedactTip(), false, a.redacting) && !a.redacting {
					a.commitOrCloseTextEdit()
					a.autoRedactSelection()
				}
				if tahoe.IconToolButton(c, iconCutout, locales.Cutout(), locales.CutoutToolTip(), false, false) {
					a.commitOrCloseTextEdit()
					chosen = a.session.Cutout
				}
				if a.session.CanWindowOnly() {
					if tahoe.IconToolButton(c, iconWindowOnly, locales.SingleWindow(), locales.SingleWindowToolTip(), a.session.WindowOnly(), false) {
						a.session.ToggleWindowOnly()
						a.invalidateAll()
					}
				}
				if tahoe.IconToolButton(c, iconTemplate, locales.Template(), locales.TemplateToolTip(), false, false) {
					a.commitOrCloseTextEdit()
					chosen = a.session.Template
				}
				if !a.session.IsLive() {
					if tahoe.IconToolButton(c, iconRuler, locales.Ruler(), locales.RulerToolTip(), a.session.MeasureMode(), false) {
						a.session.ToggleMeasure()
						a.invalidateAll()
					}
				}
				if tahoe.IconToolButton(c, iconScrollCap, locales.LongCapture(), locales.ScrollCaptureTip(), false, false) {
					a.commitOrCloseTextEdit()
					selCopy := sel
					chosen = func() { a.startScrollCapture(selCopy) }
				}
				if recordToolButton(c) {
					a.commitOrCloseTextEdit()
					chosen = func() { a.startRecording(sel) }
				}

				tahoe.ToolbarDivider(c)

				if actionPillBtn(c, iconOCR, locales.Ocr(), locales.OcrToolTip(), false, true) {
					a.commitOrCloseTextEdit()
					chosen = a.session.OCR
				}
				if actionPillBtn(c, iconPin, locales.Pin(), locales.PinToolTip(), false, true) {
					a.commitOrCloseTextEdit()
					chosen = a.session.Pin
				}
				if tahoe.IconToolButton(c, iconSave, locales.Save(), locales.SavePNGTip(), false, false) {
					a.commitOrCloseTextEdit()
					chosen = a.session.Save
				}
				if tahoe.IconToolButton(c, iconClose, locales.Cancel(), locales.CancelEsc(), false, false) {
					chosen = a.session.Cancel
				}
				if actionPillBtn(c, iconCheck, locales.Copy(), locales.CopyEnterTip(), true, false) {
					a.commitOrCloseTextEdit()
					chosen = a.session.Copy
				}
			})

		})
		if showStartupSource {
			ui.Row(c.Key("startup-preview-after-selection")).Height(mainBarH).AlignItems(ui.Center).Children(func() {
				if action := a.paintStartupSource(c); action != nil {
					chosen = action
				}
			})
		}
		if showSubBar {
			subTB := behaviors.Toolbar(c.Key("overlay-style-toolbar"), behaviors.ToolbarOptions{
				Label: locales.AnnotationStyleToolbar(),
			})
			sub := liquidGlassCapsule(
				c,
				subTB.Root.
					Height(subBarH).
					Padding(4, 10).
					Gap(7).
					AlignItems(ui.Center).
					Shrink(0),
				19,
				nativeGlass,
			)
			_ = sub.Clicked()
			sub.Children(func() {
				if showStyleControls {
					paintAnnotStyleControls(
						c,
						subTB,
						ac,
						hasSelected,
						"palette",
						200,
						locales.DeleteAnnotation(),
						"loupe-zoom",
						a.invalidateAll,
					)
				}
			})
		}
	})
	return chosen
}

func paintAnnotStyleControls(
	c *ui.Context,
	tb behaviors.ToolbarParts,
	ac *annotate.Canvas,
	hasSelected bool,
	palettePrefix string,
	strokeKeyBase int,
	delLabel string,
	loupeKey string,
	onChange func(),
) {
	uiPal := tahoe.CurrentPalette(c)
	curCol := ac.Color
	curStroke := ac.Stroke
	if selIt, ok := ac.SelectedItem(); ok {
		curCol = selIt.Color
		curStroke = selIt.Stroke
	}
	for i, pal := range annotate.Palette {
		pal := pal
		active := curCol == pal
		dot := tb.RadioItem(
			c.Key(fmt.Sprintf("%s-%d", palettePrefix, i)),
			locales.ColorNumber(i+1),
			active,
			behaviors.ToolbarItemOptions{
				Tooltip: locales.ColorHex(fmt.Sprintf("#%02X%02X%02X", pal.R, pal.G, pal.B)),
			},
		).
			Size(18, 18).Radius(9).
			Shrink(0).
			Background(ui.RGB(pal.R, pal.G, pal.B)).
			Cursor(ui.CursorPointer)
		if dot.Pressed() {
			dot.Scale(0.92, 0.92)
		}
		if active {
			dot.Border(2, uiPal.Accent).
				InsetShadow(0, 0, 0, 1.5, ui.RGB(255, 255, 255))
		} else {
			dot.Border(1, uiPal.SubtleBorder)
		}
		if dot.Clicked() {
			ac.SetColor(pal)
			if onChange != nil {
				onChange()
			}
		}
	}
	tahoe.ToolbarDivider(c)
	for i, st := range [...]struct {
		label string
		tip   string
		w     float64
		dotR  float32
	}{
		{locales.StrokeFine(), locales.StrokeFineTip(), 2.0, 2.0},
		{locales.StrokeMedium(), locales.StrokeMediumTip(), 3.0, 3.5},
		{locales.StrokeThick(), locales.StrokeThickTip(), 6.0, 5.2},
	} {
		if strokeDotBtn(c.Key(strokeKeyBase+i), st.label, st.tip, st.dotR, math.Abs(curStroke-st.w) < 0.4) {
			ac.SetStroke(st.w)
			if onChange != nil {
				onChange()
			}
		}
	}
	if hasSelected {
		tahoe.ToolbarDivider(c)
		if tahoe.IconToolButton(c, iconTrash, delLabel, locales.DeleteAnnotationTip(), false, false) {
			ac.DeleteSelected()
			if onChange != nil {
				onChange()
			}
		}
	}
	selIt, hasSelIt := ac.SelectedItem()
	if ac.Tool == annotate.ToolLoupe || (hasSelIt && selIt.Tool == annotate.ToolLoupe) {
		tahoe.ToolbarDivider(c)
		curZoom := ac.LoupeZoom
		if hasSelIt && selIt.Tool == annotate.ToolLoupe && selIt.Zoom > 0 {
			curZoom = selIt.Zoom
		}
		zoomVals := [...]float64{2.0, 2.5, 3.0, 4.0}
		zoomSel := 0
		for i, z := range zoomVals {
			if math.Abs(curZoom-z) < 0.15 {
				zoomSel = i
				break
			}
		}
		if picked := tahoe.CompactSegmented(c, loupeKey, zoomSel, []string{"2×", "2.5×", "3×", "4×"}); picked >= 0 && picked != zoomSel {
			ac.SetLoupeZoom(zoomVals[picked])
			if onChange != nil {
				onChange()
			}
		}
	}
}
