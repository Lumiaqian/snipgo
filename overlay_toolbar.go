package main

import (
	"fmt"
	"image"
	"math"

	"github.com/Lumiaqian/mygo-ui-sdk/behaviors"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/annotate"
	"snipgo/locales"
)

func (a *app) paintStartupSource(o *overlay) {
	index := func() int {
		_ = o.changed.Get()
		if a.session.IsLive() {
			return 1
		}
		return 0
	}
	selected := ui.NewSignal(ui.Untrack(index))
	ui.Watch(index, func(next, _ int) { selected.Set(next) })
	tahoe.SegmentedControl(selected, tahoe.SegmentedOptions{
		Key: "capture-frame", Label: locales.CaptureFrame(), Compact: true,
		Labels: []string{locales.StartupFrame(), locales.LiveFrame()},
	}).OnChange(func() { a.deferUI(func() { a.setStartupPreview(selected.Peek() == 0) }) })
}

type annotationTool struct {
	icon       *ui.SVG
	label, tip string
	tool       annotate.Tool
}

func annotationTools() []annotationTool {
	return []annotationTool{
		{iconRect, locales.RectangleShort(), locales.RectangleTip(), annotate.ToolRect},
		{iconEllipse, locales.EllipseShort(), locales.EllipseTip(), annotate.ToolEllipse},
		{iconArrow, locales.Arrow(), locales.ArrowToolTip(), annotate.ToolArrow},
		{iconHighlighter, locales.HighlightShort(), locales.HighlightToolTip(), annotate.ToolPen},
		{iconText, locales.Text(), locales.TextToolTip(), annotate.ToolText},
		{iconStep, locales.StepNumber(), locales.StepNumberToolTip(), annotate.ToolStep},
		{iconMosaic, locales.PixelateShort(), locales.PixelateToolTip(), annotate.ToolMosaic},
		{iconErase, locales.Erase(), locales.EraseToolTip(), annotate.ToolErase},
		{iconSpotlight, locales.Spotlight(), locales.SpotlightToolTip(), annotate.ToolSpotlight},
		{iconLoupe, locales.Magnify(), locales.MagnifyToolTip(), annotate.ToolLoupe},
	}
}

func (a *app) paintToolbar(o *overlay) {
	window := image.Rect(0, 0, o.bounds.Dx(), o.bounds.Dy())
	anchor := func() image.Rectangle {
		_ = o.changed.Get()
		sel, locked, ok := a.session.ActiveRect()
		if !ok || !locked || a.session.Dragging() || a.session.AnnotatingDrag() ||
			!a.ownsPoint(o, image.Pt(sel.Max.X-1, sel.Max.Y-1)) {
			return image.Rectangle{}
		}
		return localSelection(o.bounds, sel).Intersect(window)
	}
	ui.Show(func() bool { return !anchor().Empty() }, func() {
		a.paintSelectionToolbar(o, window, anchor)
	})
}

func (a *app) paintSelectionToolbar(o *overlay, window image.Rectangle, anchor func() image.Rectangle) {
	ac := a.session.Annotations()
	read := o.changed.Get
	c := ui.Current()
	do := func(action func()) func() {
		return func() { a.commitOrCloseTextEdit(); a.deferUI(action) }
	}
	extras := a.captureToolbarExtras(o, do)
	const gap, pad, divider = float32(2), float32(8), float32(7)
	const capsuleGap, styleGap, verticalPad = float32(6), float32(5), float32(4)
	available := float32(max(1, window.Dx()-2*captureToolbarGap))
	type toolbarLayout struct {
		width                   float32
		menu, iconActions, wrap bool
	}
	layout := ui.NewMemo(func() toolbarLayout {
		icon := min(34, textSizeFor(c, 26))
		pill := func(label string) float32 {
			return c.ShapeText(label, s.Of(s.FontSize(textSizeFor(c, 12)), s.FontWeight(500)), 0).Width + textSizeFor(c, 14) + 22
		}
		// Include the capsule borders, internal gutters and the space between the two capsules.
		left := 10*icon + divider + 10*gap + 2*pad + 2
		right := 3*icon + pill(locales.Copy()) + 2*divider + 6*gap + 2*pad + 2
		textActions := pill(locales.Ocr()) + pill(locales.Pin())
		full := left + right + textActions + float32(len(extras))*(icon+gap) + capsuleGap
		if full <= available {
			return toolbarLayout{width: full}
		}
		compact := left + right + textActions + icon + gap + capsuleGap
		if compact <= available {
			return toolbarLayout{width: compact, menu: true}
		}
		icons := compact - textActions + 2*icon
		return toolbarLayout{width: min(available, icons), menu: true, iconActions: true, wrap: icons > available}
	})
	width := func() float32 { return layout.Get().width }
	minBarHeight := textSize(38)
	barHeight := func() float32 { return max(40, textSizeFor(c, 28)+12) }
	showStyle := func() bool { _ = read(); return ac.Tool != annotate.ToolNone || ac.Selected >= 0 }
	panel := ui.Column().Key("overlay-toolbar-wrap").Style(s.Position(s.Absolute), s.ZIndex(10), s.Gap(styleGap),
		s.Width(width), s.Align(s.Start))
	panelSize := panel.Size()
	panel.Style(s.Dynamic(func() s.Attr {
		height := panelSize.Get().Height
		if height == 0 {
			// Element.Size is zero before the first layout. Pick a side using
			// the row heights until the engine reports the measured height.
			height = max(barHeight(), minBarHeight())
			if layout.Get().wrap {
				height = 2*height + capsuleGap
			}
			if showStyle() {
				// Budget for the stroke targets or compact zoom track, plus the rim.
				height += styleGap + max(26, textSizeFor(c, 22)+6) + 2*verticalPad + 2
			}
		}
		border := anchor()
		placement := placeCaptureToolbar(window, border, int(math.Ceil(float64(width()))), int(math.Ceil(float64(height))))
		left := s.Left(float32(placement.Point.X))
		if placement.Side == behaviors.SideTop {
			// Anchor the measured bottom edge in this frame, including any wrapping.
			return s.Of(left, s.Bottom(float32(window.Max.Y-border.Min.Y+captureToolbarGap)))
		}
		return s.Of(left, s.Top(float32(placement.Point.Y)))
	})).
		Children(func() {
			main := behaviors.Toolbar(behaviors.ToolbarOptions{Label: locales.AnnotationToolbar()})
			capsule := func(content func()) {
				liquidGlassCapsule(ui.Row().Style(s.MinHeight(minBarHeight), s.MaxWidth(s.Fill), s.Padding(verticalPad, pad),
					s.Gap(gap), s.Align(s.Center), s.Shrink(0), s.Dynamic(func() s.Attr {
						if layout.Get().wrap {
							return s.Wrap(true)
						}
						return s.Height(barHeight())
					})).OnPointer(func(ui.PointerEvent) {}), 21, o.bitmap == nil).
					Children(content)
			}
			main.Root.Style(s.Width(s.Fill), s.Gap(capsuleGap), s.Wrap(func() bool { return layout.Get().wrap }), s.Align(s.Center)).Children(func() {
				capsule(func() {
					for i, t := range annotationTools() {
						if i == 5 {
							tahoe.ToolbarDivider()
						}
						selected := func() bool { _ = read(); return ac.Tool == t.tool }
						tahoe.IconToolButton(t.icon, t.label, t.tip, selected, false).Key(t.tool).OnClick(func() {
							a.commitOrCloseTextEdit()
							ac.ClearSelection()
							if ac.Tool == t.tool {
								ac.Tool = annotate.ToolNone
							} else {
								ac.Tool = t.tool
							}
							a.invalidateAll()
						})
					}
				})
				capsule(func() {
					tahoe.IconToolButton(iconUndo, locales.Undo(), locales.UndoAnnotationTip(), false, false).
						Disabled(func() bool { _ = read(); return !ac.CanUndo() }).OnClick(func() { ac.Undo(); a.invalidateAll() })
					tahoe.ToolbarDivider()
					ui.Show(func() bool { return layout.Get().menu }, func() {
						pinMiniIconBtn(iconMore, locales.MoreCaptureTools(), locales.MoreCaptureTools()).Menu(func(menu *ui.Menu) {
							for _, item := range extras {
								if item.visible != nil && !item.visible() {
									continue
								}
								entry := menu.Item(item.label).OnClick(item.run)
								if item.checked != nil {
									entry.Checked(item.checked())
								}
								if item.disabled != nil {
									entry.Disabled(item.disabled())
								}
							}
						})
					}, func() {
						for _, item := range extras {
							ui.Show(func() bool { return item.visible == nil || item.visible() }, func() {
								checked := func() bool { return item.checked != nil && item.checked() }
								btn := tahoe.IconToolControl(item.icon, item.label, item.tip, checked, false, item.tint).OnClick(item.run)
								if item.disabled != nil {
									btn.Disabled(item.disabled)
								}
							})
						}
					})
					tahoe.ToolbarDivider()
					ui.Show(func() bool { return layout.Get().iconActions }, func() {
						tahoe.IconToolButton(iconOCR, locales.Ocr(), locales.OcrToolTip(), false, false).OnClick(do(a.session.OCR))
						tahoe.IconToolButton(iconPin, locales.Pin(), locales.PinToolTip(), false, false).OnClick(do(a.session.Pin))
					}, func() {
						actionPillBtn(iconOCR, locales.Ocr(), locales.OcrToolTip(), false, true).OnClick(do(a.session.OCR))
						actionPillBtn(iconPin, locales.Pin(), locales.PinToolTip(), false, true).OnClick(do(a.session.Pin))
					})
					tahoe.IconToolButton(iconSave, locales.Save(), locales.SavePNGTip(), false, false).OnClick(do(a.session.Save))
					tahoe.IconToolButton(iconClose, locales.Cancel(), locales.CancelEsc(), false, false).OnClick(func() { a.deferUI(a.session.Cancel) })
					actionPillBtn(iconCheck, locales.Copy(), locales.CopyEnterTip(), true, false).OnClick(do(a.session.Copy))
				})
			})

			ui.Show(showStyle, func() {
				sub := behaviors.Toolbar(behaviors.ToolbarOptions{Label: locales.AnnotationStyleToolbar()})
				liquidGlassCapsule(sub.Root.Key("overlay-annotation-style").Style(s.MaxWidth(s.Fill), s.Padding(verticalPad, pad),
					s.Gap(4), s.Align(s.Center), s.Wrap(true)).OnPointer(func(ui.PointerEvent) {}), 18, o.bitmap == nil).
					Children(func() {
						paintAnnotStyleControls(sub, ac, "palette", locales.DeleteAnnotation(), "loupe-zoom", read, a.invalidateAll)
					})
			})
		})
}

type captureToolbarAction struct {
	icon                       *ui.SVG
	label, tip                 string
	run                        func()
	visible, checked, disabled func() bool
	tint                       s.Color
}

func (a *app) captureToolbarExtras(o *overlay, afterTextEdit func(func()) func()) []captureToolbarAction {
	whenSelection := func(run func(image.Rectangle)) func() {
		return afterTextEdit(func() {
			if rect, locked, ok := a.session.ActiveRect(); ok && locked {
				run(rect)
			}
		})
	}
	return []captureToolbarAction{
		{icon: iconShield, label: locales.Redact(), tip: locales.RedactTip(), run: afterTextEdit(a.autoRedactSelection),
			disabled: func() bool { _ = o.changed.Get(); return a.redacting }},
		{icon: iconCutout, label: locales.Cutout(), tip: locales.CutoutToolTip(), run: afterTextEdit(a.session.Cutout)},
		{icon: iconWindowOnly, label: locales.SingleWindow(), tip: locales.SingleWindowToolTip(),
			visible: func() bool { _ = o.changed.Get(); return a.session.CanWindowOnly() },
			checked: func() bool { _ = o.changed.Get(); return a.session.WindowOnly() },
			run:     func() { a.session.ToggleWindowOnly(); a.invalidateAll() }},
		{icon: iconTemplate, label: locales.Template(), tip: locales.TemplateToolTip(), run: afterTextEdit(a.session.Template)},
		{icon: iconRuler, label: locales.Ruler(), tip: locales.RulerToolTip(),
			visible: func() bool { _ = o.changed.Get(); return !a.session.IsLive() },
			checked: func() bool { _ = o.changed.Get(); return a.session.MeasureMode() },
			run:     func() { a.session.ToggleMeasure(); a.invalidateAll() }},
		{icon: iconScrollCap, label: locales.LongCapture(), tip: locales.ScrollCaptureTip(), run: whenSelection(a.startScrollCapture)},
		{icon: iconRecord, label: locales.Record(), tip: locales.RecordRegionTip(), run: whenSelection(a.startRecording), tint: s.RGB(220, 56, 51)},
	}
}

func paintAnnotStyleControls(tb behaviors.ToolbarParts, ac *annotate.Canvas, palettePrefix, deleteLabel, loupeKey string, read func() uint64, onChange func()) {
	type annotationStyle struct {
		color           [4]uint8
		stroke, zoom    float64
		loupe, selected bool
	}
	current := ui.NewMemo(func() annotationStyle {
		_ = read()
		col, stroke, zoom := ac.Color, ac.Stroke, ac.LoupeZoom
		selected, ok := ac.SelectedItem()
		if ok {
			col, stroke = selected.Color, selected.Stroke
			if selected.Tool == annotate.ToolLoupe && selected.Zoom > 0 {
				zoom = selected.Zoom
			}
		}
		return annotationStyle{[4]uint8{col.R, col.G, col.B, col.A}, stroke, zoom, ac.Tool == annotate.ToolLoupe || ok && selected.Tool == annotate.ToolLoupe, ok}
	})
	for i, pal := range annotate.Palette {
		active := func() bool { return current.Get().color == [4]uint8{pal.R, pal.G, pal.B, pal.A} }
		tb.RadioItem(locales.ColorNumber(i+1), active, behaviors.ToolbarItemOptions{
			Tooltip: locales.ColorHex(fmt.Sprintf("#%02X%02X%02X", pal.R, pal.G, pal.B)),
		}).Key(fmt.Sprintf("%s-%d", palettePrefix, i)).Style(s.Width(18), s.Height(18), s.Radius(9), s.Shrink(0),
			s.Background(s.RGB(pal.R, pal.G, pal.B)), s.Cursor(s.CursorPointer), s.Pressed(s.Scale(.92)),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center), s.Justify(s.Center),
			s.Checked(s.BorderWidth(1.5), s.BorderColor(s.RGB(18, 24, 32)))).
			OnClick(func() { ac.SetColor(pal); onChange() }).Children(func() {
			ui.Box().IgnoreInput(true).Style(s.Width(14), s.Height(14), s.Radius(7),
				s.When(active, s.BorderWidth(1.5), s.BorderColor(s.RGB(255, 255, 255))))
		})
	}
	tahoe.ToolbarDivider()
	for _, row := range []struct {
		label, tip string
		width      float64
		radius     float32
	}{
		{locales.StrokeFine(), locales.StrokeFineTip(), 2, 2},
		{locales.StrokeMedium(), locales.StrokeMediumTip(), 3, 3.5},
		{locales.StrokeThick(), locales.StrokeThickTip(), 6, 5.2},
	} {
		active := func() bool { return math.Abs(current.Get().stroke-row.width) < .4 }
		strokeDotBtn(row.label, row.tip, row.radius, active).OnClick(func() { ac.SetStroke(row.width); onChange() })
	}
	ui.Show(func() bool { return current.Get().selected }, func() {
		tahoe.ToolbarDivider()
		tahoe.IconToolButton(iconTrash, deleteLabel, locales.DeleteAnnotationTip(), false, false).
			OnClick(func() { ac.DeleteSelected(); onChange() })
	})
	ui.Show(func() bool { return current.Get().loupe }, func() {
		tahoe.ToolbarDivider()
		zoomValues := []float64{2, 2.5, 3, 4}
		zoom := settingSelection(func() float64 { return current.Get().zoom }, zoomValues, 0)
		tahoe.SegmentedControl(zoom, tahoe.SegmentedOptions{Key: loupeKey, Label: locales.Magnify(), Compact: true,
			Labels: []string{"2×", "2.5×", "3×", "4×"}}).OnChange(func() { ac.SetLoupeZoom(zoomValues[zoom.Peek()]); onChange() })
	})
}
