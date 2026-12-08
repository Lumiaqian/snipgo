package main

import (
	"image"
	"math"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/annotate"
	"snipgo/internal/capturediag"
	"snipgo/internal/crop"
	"snipgo/internal/session"
)

// overlay 盖住一块显示器。
// 实时模式下背景透明，直接透出桌面；冻结模式下在底层绘制捕获好的静态位图。
type overlay struct {
	win     *mygo.Window
	bitmap  *ui.Bitmap
	pixels  *image.NRGBA
	bounds  image.Rectangle
	index   int
	closing bool
	changed ui.Signal[uint64]
}

func (o *overlay) setPixels(pixels *image.NRGBA) {
	o.pixels = pixels
	o.bitmap = nil
	if pixels != nil {
		o.bitmap = ui.NewBitmap(pixels)
	}
}

// overlayTitle 标记选区蒙层窗口，采集时按它把蒙层排除在截图外。
const overlayTitle = "SnipGo 选区"

func (a *app) ShowSelection(frames []crop.Screen) {
	a.HideSelection()
	a.lastOverlayIdx = -1
	a.paletteBarNotice.Set("", nil, &a.paletteNoticeText)
	cursor := mygo.Screen.CursorScreenPoint()
	a.session.InitCursor(float64(cursor.X), float64(cursor.Y))
	key := -1
	a.overlays = make([]*overlay, 0, len(frames))
	for i, frame := range frames {
		b := frame.Bounds.Canon()
		if b.Empty() {
			continue
		}
		o := &overlay{bounds: b, index: i}
		o.setPixels(frame.Pixels)
		o.win = mygo.NewWindow(mygo.WindowOptions{
			Title:           overlayTitle,
			Width:           b.Dx(),
			Height:          b.Dy(),
			X:               40,
			Y:               40,
			Hidden:          true,
			Frameless:       true,
			Transparent:     true,
			DisableResize:   true,
			DisableMaximize: true,
			DisableShadow:   true,
			Panel:           true,
			Content:         ui.View(a.selectionView(o)),
		})
		o.win.OnClose(func(e *mygo.CloseEvent) {
			if a.quitting || o.closing {
				return
			}
			e.PreventDefault()
			a.session.Cancel()
		})
		// 设为 NSWindowSharingNone，由 WindowServer 硬件级排除在所有截图之外，杜绝蒙层残留入镜。
		o.win.SetContentProtection(true)
		prepareOverlayWindow(o.win)
		applyWindowAppearance(o.win, a.cfg.ThemeAppearance)
		// X 和 Y 同时为 0 会把窗口放到屏幕中央，所以先放在 40,40 再挪到显示器原点。
		o.win.SetBounds(mygo.Rectangle{X: b.Min.X, Y: b.Min.Y, Width: b.Dx(), Height: b.Dy()})
		a.overlays = append(a.overlays, o)
		if cursor.X >= b.Min.X && cursor.X < b.Max.X && cursor.Y >= b.Min.Y && cursor.Y < b.Max.Y {
			key = len(a.overlays) - 1
		}
	}
	if key < 0 {
		key = len(a.overlays) - 1
	}
	showOverlay := func(o *overlay) {
		o.win.Show()
		if actual := o.win.Bounds(); actual.Width > 0 && actual.Height > 0 {
			o.bounds = image.Rect(actual.X, actual.Y, actual.X+actual.Width, actual.Y+actual.Height)
		}
	}
	for i, o := range a.overlays {
		if i == key {
			continue
		}
		showOverlay(o)
	}
	if key >= 0 && key < len(a.overlays) {
		showOverlay(a.overlays[key])
	}
}

func (a *app) setStartupPreview(show bool) {
	frames := a.session.SetStartupPreview(show)
	if frames == nil {
		return
	}
	a.commitOrCloseTextEdit()
	a.resetPreviewSnapshot()
	for _, o := range a.overlays {
		o.setPixels(frames[o.index].Pixels)
	}
	a.invalidateAll()
}

func (a *app) resetPreviewSnapshot() {
	a.cancelPreviewSnap()
	a.previewSnapGen++
	a.previewSnapRect = image.Rectangle{}
	a.previewSnapPending = image.Rectangle{}
	a.previewSnapImg = nil
	a.previewSnapBmp = nil
}

func (a *app) HideSelection() {
	a.editOverlay(nil)
	a.textEditBuf = ""
	a.resetPreviewSnapshot()
	old := a.overlays
	a.overlays = nil
	var trace *capturediag.Trace
	if a.session != nil {
		trace = a.session.CaptureTrace()
	}
	for _, o := range old {
		o.closing = true
		if o.win != nil {
			var id uint32
			if trace.Active() {
				id = trace.WindowID(nativeCaptureWindowID(o.win))
			}
			trace.Record(capturediag.Event{Step: "overlay_hide", Overlay: id})
			o.win.Hide()
			trace.Record(capturediag.Event{Step: "overlay_close", Overlay: id})
			o.win.Close()
			trace.Record(capturediag.Event{Step: "overlay_closed", Overlay: id})
		}
	}
}

func (a *app) selectionView(o *overlay) func() {
	return func() {
		withAppTheme(func() {
			a.bindSelectionKeys(o)
			hovered := ui.NewSignal(false)
			hoverPoint := ui.NewSignal(ui.Point{})
			bitmap := func() *ui.Bitmap { _ = o.changed.Get(); return o.bitmap }
			refresh := func(ev ui.PointerEvent) {
				if a.onCanvasInput(o, ev) {
					o.repaint()
				}
			}
			ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.DynamicOn(bitmap, func(bitmap *ui.Bitmap) {
					if bitmap != nil {
						ui.Image(bitmap).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill)).IgnoreInput(true)
					}
				})
				ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.ZIndex(2),
					s.Background(func() s.Color {
						if bitmap() == nil {
							// Keep SkyLight hit testing while showing the live desktop.
							return s.RGBA(128, 128, 128, .055)
						}
						return s.Transparent
					}), s.Cursor(func() s.CursorShape {
						point := hoverPoint.Get()
						_ = o.changed.Get()
						return cursorForHandle(a.session.HitTest(float64(point.X)+float64(o.bounds.Min.X), float64(point.Y)+float64(o.bounds.Min.Y)))
					})).OnPointer(refresh).OnPointerMove(func(x, y float32) {
					hoverPoint.Set(ui.Point{X: x, Y: y})
					refresh(ui.PointerEvent{Kind: ui.PointerMove, X: x, Y: y})
				}).OnHover(hovered.Set)

				ui.Dynamic(func() {
					_ = o.changed.Get()
					_ = activeTheme.Get()
					a.paintMask(o, hovered.Get())
				})
				ui.Show(func() bool { _ = o.changed.Get(); return a.textEditing && a.textOverlay == o }, func() { a.paintTextEditor(o) })
				ui.Show(func() bool { _ = o.changed.Get(); return a.session.HasStartupFrame() }, func() {
					hidden := func() bool {
						_ = o.changed.Get()
						if a.session.Dragging() || a.session.AnnotatingDrag() {
							return true
						}
						if rect, locked, ok := a.session.ActiveRect(); ok && locked {
							return !a.ownsPoint(o, image.Pt(rect.Max.X-1, rect.Max.Y-1))
						}
						return !a.ownsCursorDisplay(o)
					}
					ui.Row().Key("startup-preview").IgnoreInput(hidden).AccessHidden(hidden).
						Style(s.Position(s.Absolute), s.Top(14), s.Right(14), s.ZIndex(12), s.Opacity(func() float32 {
							if hidden() {
								return 0
							}
							return 1
						})).Children(func() { a.paintStartupSource(o) })
				})
				a.paintToolbar(o)
				a.paintPickedPaletteBar(o, image.Rect(0, 0, o.bounds.Dx(), o.bounds.Dy()))
			})
		})
	}
}

func (a *app) onCanvasInput(o *overlay, ev ui.PointerEvent) bool {
	gx := float64(o.bounds.Min.X) + float64(ev.X)
	gy := float64(o.bounds.Min.Y) + float64(ev.Y)

	switch ev.Kind {
	case ui.PointerMove:
		if a.session.Dragging() || a.session.AnnotatingDrag() {
			if a.session.DragOwner() == o.index {
				a.session.MoveDrag(o.index, gx, gy)
				a.invalidateOthers(o)
				return true
			}
			return false
		}
		hoverChanged := a.session.Hover(gx, gy)
		if (len(a.session.PickedColors()) > 0 || a.session.ColorPickerMode() || a.session.AutoOCR() ||
			a.session.HasStartupFrame()) && len(a.overlays) > 1 && o.index != a.lastOverlayIdx {
			a.lastOverlayIdx = o.index
			a.invalidateOthers(o)
			return true
		}
		a.lastOverlayIdx = o.index
		if hoverChanged {
			a.invalidateOthers(o)
			return true
		}
		if a.session.ColorPickerMode() || !a.session.IsLive() || (a.session.Phase() == session.PhaseAdjusting && a.session.Annotations().Tool == annotate.ToolLoupe) {
			// 冻结模式下放大镜/标尺及标注放大镜悬停预览跟随每帧光标移动。
			return true
		}
		return false

	case ui.PointerPress:
		if ev.Button == 1 || (ev.Button == 0 && ev.Mods == ui.Ctrl) {
			if a.textEditing {
				a.commitOrCloseTextEdit()
				a.invalidateAll()
				return true
			}
			a.deferUI(func() {
				a.session.RightClick()
				a.invalidateAll()
			})
			return true
		}
		if ev.Button != 0 {
			return false
		}
		if a.textEditing {
			a.commitOrCloseTextEdit()
		}
		pt := image.Pt(int(math.Floor(gx)), int(math.Floor(gy)))
		if a.session.Phase() == session.PhaseAdjusting {
			if sel, locked, ok := a.session.ActiveRect(); ok && locked && pt.In(sel) {
				ac := a.session.Annotations()
				idx, part := ac.HitTest(gx, gy)
				items := ac.Items()
				hitText := part != annotate.EditNone && idx >= 0 && idx < len(items) && items[idx].Tool == annotate.ToolText
				if ev.Clicks >= 2 && hitText {
					a.session.CancelDrag()
					a.editOverlay(o)
					a.textEditIdx = idx
					a.textEditX, a.textEditY = items[idx].P0.X, items[idx].P0.Y
					a.textEditBuf = items[idx].Text
					ac.Selected = idx
					a.invalidateAll()
					return true
				}
				if ac.Tool == annotate.ToolText && !hitText {
					a.editOverlay(o)
					a.textEditIdx = -1
					a.textEditX, a.textEditY = gx, gy
					a.textEditBuf = ""
					a.invalidateAll()
					return true
				}
				if ev.Clicks >= 2 && ac.Tool == annotate.ToolNone && !hitText {
					a.deferUI(a.session.Copy)
					return true
				}
			}
		}
		if ev.Button == 0 && ev.Mods&ui.Shift != 0 && a.session.ColorPickerMode() && a.session.Phase() == session.PhaseSelecting {
			a.sampleColorToPaletteWithFeedback()
			return true
		}
		a.session.BeginDrag(o.index, gx, gy)
		a.invalidateOthers(o)
		return true

	case ui.PointerRelease, ui.PointerCancel:
		if ev.Button != 0 || (!a.session.Dragging() && !a.session.AnnotatingDrag()) || a.session.DragOwner() != o.index {
			return false
		}
		if ev.Kind == ui.PointerCancel {
			// 指针被系统取消只中止当前拖拽，保留已有选区与标注。
			a.session.CancelDrag()
			a.invalidateAll()
			return true
		}
		a.session.MoveDrag(o.index, gx, gy)
		a.session.EndDrag()
		a.invalidateAll()
		return true
	}
	return false
}

func commitCanvasTextEdit(ac *annotate.Canvas, editing *bool, idx *int, x, y float64, buf *string) {
	if !*editing {
		return
	}
	if ac != nil {
		if *idx >= 0 {
			ac.UpdateText(*idx, *buf)
		} else if *buf != "" {
			ac.AddText(x, y, *buf)
		}
	}
	*editing = false
	*idx = -1
	*buf = ""
}

func (a *app) editOverlay(o *overlay) {
	if prev := a.textOverlay; prev != nil && prev != o {
		setOverlayEditing(prev.win, false)
	}
	a.textOverlay = o
	a.textEditing = o != nil
	if o != nil {
		setOverlayEditing(o.win, true)
	}
}

func (a *app) commitOrCloseTextEdit() {
	var ac *annotate.Canvas
	if a.session != nil {
		ac = a.session.Annotations()
	}
	commitCanvasTextEdit(ac, &a.textEditing, &a.textEditIdx, a.textEditX, a.textEditY, &a.textEditBuf)
	a.editOverlay(nil)
}

func (o *overlay) repaint() {
	o.changed.Update(func(v uint64) uint64 { return v + 1 })
}

func (a *app) invalidateOthers(self *overlay) {
	for _, o := range a.overlays {
		if o != self {
			o.repaint()
		}
	}
}

func (a *app) invalidateAll() {
	for _, o := range a.overlays {
		o.repaint()
	}
}
