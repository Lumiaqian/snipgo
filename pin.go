package main

import (
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"math"
	"time"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/annotate"
	"snipgo/internal/beautify"
	"snipgo/internal/pinops"
	"snipgo/locales"
)

const (
	collapsedPillW  = 176
	collapsedPillH  = 32
	maxClosedPinCap = 10
	// 已关闭贴图只保留 PNG 字节，总量超过上限时从最旧的开始淘汰。
	maxClosedPinBytes = 200 << 20
	// 贴图位图显示后释放 CPU 像素前的等待，确保首帧已绘制。
	pinReleasePixelsDelay = 400 * time.Millisecond
)

type pinWin struct {
	win                  *mygo.Window
	baseImg              *image.NRGBA
	baseBmp              *ui.Bitmap
	img                  *image.NRGBA
	bmp                  *ui.Bitmap
	png                  []byte
	annot                *annotate.Canvas
	origW                int
	origH                int
	curW                 int
	curH                 int
	zoom                 float64
	opacity              int
	prevOpacity          int
	clickThrough         bool
	collapsed            bool
	rulerMode            bool
	editMode             bool
	cutout               bool
	cutting              bool
	compareMode          bool
	compareDiff          bool
	comparePeer          *image.NRGBA
	comparePeerBmp       *ui.Bitmap
	compareDiffRes       pinops.DiffResult
	compareDiffBmp       *ui.Bitmap
	comparePending       bool // 像素 Diff 正在后台计算
	compareGen           int  // 每次进入/退出对比递增，用于丢弃过期的后台结果
	compareSplit         float64
	compareDrag          bool
	annotDrag            bool
	annotEditDrg         bool
	textEditing          bool
	textEditIdx          int
	textEditX            float64
	textEditY            float64
	textEditBuf          string
	hoverX               float64
	hoverY               float64
	hasHover             bool
	paletteColors        []color.NRGBA
	paletteFmt           beautify.ColorFormat
	paletteToast         badgeState
	paletteToastFallback string
	viewChanged          ui.Signal[uint64]
}

// closedPinRecord 只保存 PNG 与几何信息；恢复时再解码，避免长期占用整张 NRGBA。
type closedPinRecord struct {
	png           []byte
	at            image.Point
	origW         int
	origH         int
	zoom          float64
	opacity       int
	cutout        bool
	paletteColors []color.NRGBA
	paletteFmt    beautify.ColorFormat
}

func (a *app) ShowPin(img *image.NRGBA, pngBytes []byte, at image.Point, dipW, dipH int) {
	a.showPinFull(img, pngBytes, at, dipW, dipH, 1.0, 100, false, nil, beautify.ColorHEX)
}

func (a *app) showPalettePin(colors []color.NRGBA, img *image.NRGBA, pngBytes []byte, at image.Point, dipW, dipH int) {
	paletteFmt := beautify.ParseColorFormat(a.cfg.ColorFormat)
	if a.session != nil {
		paletteFmt = a.session.ColorFormat()
	}
	a.showPinFull(img, pngBytes, at, dipW, dipH, 1.0, 100, false, colors, paletteFmt)
}

func (a *app) showPinWithState(img *image.NRGBA, pngBytes []byte, at image.Point, dipW, dipH int, zoom float64, opacity int, cutout bool) {
	a.showPinFull(img, pngBytes, at, dipW, dipH, zoom, opacity, cutout, nil, beautify.ColorHEX)
}

func (a *app) showPinFull(img *image.NRGBA, pngBytes []byte, at image.Point, dipW, dipH int, zoom float64, opacity int, cutout bool, paletteColors []color.NRGBA, paletteFmt beautify.ColorFormat) {
	if img == nil || dipW < 1 || dipH < 1 {
		return
	}
	if zoom <= 0 {
		zoom = 1.0
	}
	if opacity <= 0 || opacity > 100 {
		opacity = 100
	}
	curW := max(24, int(math.Round(float64(dipW)*zoom)))
	curH := max(24, int(math.Round(float64(dipH)*zoom)))

	baseBmp := ui.NewBitmap(img)
	p := &pinWin{
		baseImg:       img,
		baseBmp:       baseBmp,
		img:           img,
		bmp:           baseBmp,
		png:           append([]byte(nil), pngBytes...),
		annot:         annotate.NewCanvas(),
		textEditIdx:   -1,
		origW:         dipW,
		origH:         dipH,
		curW:          curW,
		curH:          curH,
		zoom:          zoom,
		opacity:       opacity,
		prevOpacity:   opacity,
		cutout:        cutout,
		compareSplit:  0.5,
		paletteColors: cloneColorSlice(paletteColors),
		paletteFmt:    paletteFmt,
	}
	p.win = mygo.NewWindow(mygo.WindowOptions{
		Title:           locales.PinTitle(),
		Width:           curW,
		Height:          curH,
		X:               40,
		Y:               40,
		Hidden:          true,
		Frameless:       true,
		Transparent:     true,
		Panel:           true,
		AlwaysOnTop:     true,
		SkipTaskbar:     true,
		DisableResize:   true,
		DisableMaximize: true,
		Content:         ui.View(func() { a.pinView(p) }),
	})
	preparePinWindow(p.win)
	applyWindowAppearance(p.win, a.cfg.ThemeAppearance)
	p.win.SetBounds(mygo.Rectangle{X: at.X, Y: at.Y, Width: curW, Height: curH})
	if opacity < 100 {
		p.win.SetOpacity(float64(opacity) / 100)
	}
	p.win.OnClose(func(*mygo.CloseEvent) {
		if a.quitting || p.win == nil || p.win.IsDestroyed() {
			return
		}
		b := p.win.Bounds()
		// 编辑中直接关闭时，可恢复记录也要带上未完成的标注
		pngBytes := p.exportPNG()
		a.pushClosedPin(closedPinRecord{
			png:           pngBytes,
			at:            image.Pt(b.X, b.Y),
			origW:         p.origW,
			origH:         p.origH,
			zoom:          p.zoom,
			opacity:       p.opacity,
			cutout:        p.cutout,
			paletteColors: cloneColorSlice(p.paletteColors),
			paletteFmt:    p.paletteFmt,
		})
	})
	p.win.OnMove(func() {
		a.snapPinWindow(p)
	})
	p.win.OnClosed(func() {
		a.dropPin(p)
		if !a.quitting {
			a.refreshMenu()
		}
	})
	a.pins = append(a.pins, p)
	p.win.ShowInactive()
	releaseBitmapPixelsLater(p.win, baseBmp)
	p.refreshShadowSoon()
	a.refreshMenu()
}

// releaseBitmapPixelsLater 在位图首帧显示后释放其 CPU 像素副本（主线程执行）。
// 贴图仍持有 img/baseImg，mygo 需要时会从源图重新生成，所以显示与编辑不受影响。
func releaseBitmapPixelsLater(win *mygo.Window, bmps ...*ui.Bitmap) {
	if win == nil || !mygo.App.IsReady() {
		return
	}
	time.AfterFunc(pinReleasePixelsDelay, func() {
		mygo.RunOnMain(func() {
			if win.IsDestroyed() {
				return
			}
			for _, b := range bmps {
				if b != nil {
					b.ReleasePixels()
				}
			}
		})
	})
}

func (p *pinWin) refreshShadowSoon() {
	if p == nil || p.win == nil || p.win.IsDestroyed() || !mygo.App.IsReady() {
		return
	}
	win := p.win
	invalidatePinShadow(win)
	go func() {
		time.Sleep(45 * time.Millisecond)
		mygo.RunOnMain(func() {
			if !win.IsDestroyed() {
				invalidatePinShadow(win)
			}
		})
	}()
}

func (p *pinWin) repaint() {
	p.viewChanged.Update(func(v uint64) uint64 { return v + 1 })
}

func (p *pinWin) close() {
	if p.win != nil && !p.win.IsDestroyed() {
		p.win.Close()
	}
}

func (a *app) bindPinKeys(p *pinWin) {
	type shortcut struct {
		mods ui.Modifiers
		key  ui.Key
	}
	bind := func(value shortcut) {
		ui.Shortcut(value.mods, value.key, func() { a.handlePinKey(p, value.mods, value.key) })
	}
	for _, value := range []shortcut{{0, ui.KeyEscape}, {0, ui.KeyEnter}, {ui.Cmd, ui.KeyQ}, {ui.Cmd, ui.KeyW}, {ui.Cmd, ui.KeyC}, {ui.Cmd | ui.Shift, ui.KeyS}, {ui.Cmd, ui.KeyS}, {ui.Cmd, ui.Key0}, {ui.Cmd, ui.KeyEqual}, {ui.Cmd | ui.Shift, ui.KeyEqual}, {ui.Cmd, ui.KeyMinus}, {ui.Cmd, ui.KeyZ}, {ui.Cmd | ui.Shift, ui.KeyZ}, {0, ui.KeyBackspace}, {0, ui.KeyDelete}, {0, ui.KeyE}, {0, ui.KeyO}, {0, ui.KeyB}, {0, ui.KeyP}, {0, ui.KeyM}, {0, ui.KeyR}, {0, ui.KeyK}, {0, ui.KeyD}} {
		bind(value)
	}
	for _, tool := range annotToolShortcuts {
		bind(shortcut{0, tool.key})
	}
	ui.Show(func() bool {
		_ = p.viewChanged.Get()
		return p.compareMode || len(p.paletteColors) > 0 && !p.collapsed && !p.editMode && !p.rulerMode
	}, func() { bind(shortcut{0, ui.KeyTab}) })
}

func (a *app) handlePinKey(p *pinWin, mods ui.Modifiers, key ui.Key) {
	pressed := func(m ui.Modifiers, k ui.Key) bool { return mods == m && key == k }
	esc := pressed(0, ui.KeyEscape)
	enter := pressed(0, ui.KeyEnter)
	cmdQ := pressed(ui.Cmd, ui.KeyQ)
	cmdW := pressed(ui.Cmd, ui.KeyW)
	cmdC := pressed(ui.Cmd, ui.KeyC)
	cmdShiftS := pressed(ui.Cmd|ui.Shift, ui.KeyS)
	cmdS := pressed(ui.Cmd, ui.KeyS)
	cmd0 := pressed(ui.Cmd, ui.Key0)
	cmdPlus := pressed(ui.Cmd, ui.KeyEqual) || pressed(ui.Cmd|ui.Shift, ui.KeyEqual)
	cmdMinus := pressed(ui.Cmd, ui.KeyMinus)
	cmdZ := pressed(ui.Cmd, ui.KeyZ)
	cmdShiftZ := pressed(ui.Cmd|ui.Shift, ui.KeyZ)
	delKey := pressed(0, ui.KeyBackspace) || pressed(0, ui.KeyDelete)
	keyE := pressed(0, ui.KeyE)
	keyO := pressed(0, ui.KeyO)
	keyB := pressed(0, ui.KeyB)
	keyP := pressed(0, ui.KeyP)
	keyM := pressed(0, ui.KeyM)
	keyR := pressed(0, ui.KeyR)
	keyK := pressed(0, ui.KeyK)
	keyD := pressed(0, ui.KeyD)
	tabKey := pressed(0, ui.KeyTab)

	if cmdQ {
		go mygo.RunOnMain(func() { mygo.App.Quit() })
		return
	}

	typing := p.editMode && p.textEditing
	if p.editMode && p.textEditing {
		if esc && p.win != nil {
			p.textEditing = false
			p.textEditIdx = -1
			p.textEditBuf = ""
			p.repaint()
		}
	}

	var pickedPinTool annotate.Tool = -1
	if p.editMode && !typing {
		for _, tk := range annotToolShortcuts {
			if pressed(0, tk.key) && pickedPinTool < 0 {
				pickedPinTool = tk.tool
			}
		}
	}

	if !typing {
		if tabKey && len(p.paletteColors) > 0 && !p.collapsed && !p.editMode && !p.rulerMode && !p.compareMode {
			p.paletteFmt = beautify.NextColorFormat(p.paletteFmt)
			p.setPinNotice(locales.ColorFormat(beautify.ColorFormatName(p.paletteFmt)))
			return
		}
		if cmdC {
			if p.compareMode {
				a.copyCompareComposite(p)
				return
			}
			if pngCopy := p.exportPNG(); len(pngCopy) > 0 {
				if mygo.App.IsReady() {
					go mygo.RunOnMain(func() { _ = mygo.Clipboard.WriteImage(pngCopy) })
				}
				p.setPinNotice(locales.CopiedImage())
			}
			return
		}
		if cmdShiftS {
			if data := p.exportPNG(); len(data) > 0 {
				a.SavePNGAs(data)
			}
			return
		}
		if cmdS {
			if data := p.exportPNG(); len(data) > 0 {
				a.SavePNG(data)
			}
			return
		}
		if !p.collapsed {
			zoomTarget := 0.0
			switch {
			case cmd0:
				zoomTarget = 1.0
			case cmdPlus:
				zoomTarget = p.zoom * 1.15
			case cmdMinus:
				zoomTarget = p.zoom / 1.15
			}
			if zoomTarget > 0 {
				ax, ay := float64(p.curW)/2, float64(p.curH)/2
				if p.win == nil {
					p.applyZoom(zoomTarget, ax, ay)
				} else {
					go mygo.RunOnMain(func() { p.applyZoom(zoomTarget, ax, ay) })
					return
				}
			}
		}
		if pickedPinTool >= 0 && p.editMode {
			p.annot.ClearSelection()
			if p.annot.Tool == pickedPinTool {
				p.annot.Tool = annotate.ToolNone
			} else {
				p.annot.Tool = pickedPinTool
			}
			if p.win != nil {
				p.repaint()
				return
			}
		}
	}

	if p.win != nil && !typing {
		switch {
		case esc:
			if p.compareMode {
				p.exitCompareMode()
				return
			}
			if p.editMode {
				p.finishPinEdit()
				return
			}
			if p.rulerMode {
				p.rulerMode = false
				p.repaint()
				return
			}
			go mygo.RunOnMain(func() {
				if p.win != nil && !p.win.IsDestroyed() {
					p.win.Close()
				}
			})
			return
		case tabKey && p.compareMode:
			p.compareDiff = !p.compareDiff
			p.repaint()
			return
		case enter && p.editMode:
			p.finishPinEdit()
			return
		case cmdZ && p.editMode:
			if p.annot.Undo() {
				p.repaint()
			}
			return
		case cmdShiftZ && p.editMode:
			if p.annot.Redo() {
				p.repaint()
			}
			return
		case delKey && p.editMode:
			if p.annot.DeleteSelected() {
				p.repaint()
			}
			return
		case keyE:
			if !p.collapsed {
				if p.compareMode {
					p.exitCompareMode()
				}
				p.togglePinEdit()
			}
			return
		case keyK:
			if !p.collapsed && !p.cutting {
				a.cutoutPinInPlace(p)
			}
			return
		case keyD:
			if !p.collapsed {
				a.togglePinCompare(p)
			}
			return
		case cmdW:
			go mygo.RunOnMain(func() {
				if p.win != nil && !p.win.IsDestroyed() {
					p.win.Close()
				}
			})
			return
		case keyO:
			a.recognizePin(p)
		case keyB:
			a.openPinTemplate(p)
		case keyP:
			go mygo.RunOnMain(func() { a.togglePinPassthrough(p) })
		case keyM:
			go mygo.RunOnMain(func() { p.toggleCollapsed() })
		case keyR:
			if !p.collapsed {
				p.rulerMode = !p.rulerMode
				p.repaint()
			}
		}
	}
}

func (a *app) pinView(p *pinWin) {
	c := ui.Current()
	_ = c.Locale()
	withAppTheme(func() {
		a.bindPinKeys(p)
		ui.Show(func() bool { _ = p.viewChanged.Get(); return p.collapsed }, func() { a.paintCollapsedPill(p) }, func() {
			a.paintPinCanvas(p)
		})
	})
}

func (a *app) paintPinCanvas(p *pinWin) {
	c := ui.Current()
	read := p.viewChanged.Get
	hovered := ui.NewSignal(false)
	refresh := func(e ui.PointerEvent) {
		if a.onPinPointer(p, e) {
			p.repaint()
		}
	}
	box := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip),
		s.Cursor(func() s.CursorShape {
			_ = read()
			if p.compareMode && !p.compareDiff {
				return s.CursorResizeEW
			}
			if p.rulerMode || p.editMode && p.annot.Tool != annotate.ToolNone {
				return s.CursorCrosshair
			}
			return s.CursorDefault
		})).OnPointer(refresh).OnPointerMove(func(x, y float32) {
		refresh(ui.PointerEvent{Kind: ui.PointerMove, X: x, Y: y})
	}).OnHover(hovered.Set).OnScroll(func(e ui.ScrollEvent) bool { return a.onPinScroll(p, e) })
	// The ordinary image acts as a native drag handle. ContextMenu preserves
	// secondary-click behavior without making that handle a click target.
	menu := func(m *ui.Menu) { buildPinMenu(m, a.pinMenuItems(p), p.win) }
	box.Children(func() {
		ui.Show(func() bool { _ = read(); return p.compareMode }, func() {
			a.paintPinCompareLayer(p)
		}, func() {
			type pinImage struct {
				bmp       *ui.Bitmap
				draggable bool
			}
			ui.DynamicOn(func() pinImage {
				_ = read()
				if p.editMode && p.baseBmp != nil {
					return pinImage{bmp: p.baseBmp}
				}
				return pinImage{p.bmp, !p.rulerMode && !p.editMode}
			}, func(frame pinImage) {
				if frame.bmp == nil {
					return
				}
				image := ui.Image(frame.bmp).Style(s.Width(s.Fill), s.Height(s.Fill))
				if frame.draggable {
					image.DragWindow().OnWindowDoubleClick(p.close).ContextMenu(menu)
				} else {
					image.IgnoreInput(true)
				}
			})
			ui.Show(func() bool { _ = read(); return p.editMode }, func() { p.paintPinEditLayer(hovered.Get) })
			ui.Show(func() bool { _ = read(); return p.rulerMode }, func() {
				ui.Dynamic(func() { _ = read(); p.paintPinRuler(float32(p.curW), float32(p.curH)) })
			})
			ui.DynamicOn(func() struct {
				width, height int
				format        beautify.ColorFormat
				visible       bool
			} {
				_ = read()
				return struct {
					width, height int
					format        beautify.ColorFormat
					visible       bool
				}{
					p.curW, p.curH, p.paletteFmt, len(p.paletteColors) > 0 && !p.clickThrough && !p.rulerMode && !p.editMode,
				}
			}, func(state struct {
				width, height int
				format        beautify.ColorFormat
				visible       bool
			}) {
				if state.visible {
					a.paintPalettePinOverlay(p, float32(state.width), float32(state.height))
				}
			})
			ui.Show(func() bool {
				_ = read()
				return !p.rulerMode && !p.editMode && !p.clickThrough && (hovered.Get() || c.WindowActive().Get() && p.win != nil)
			}, func() { a.paintPinHoverBar(p) })
		})
		p.paintPinNoticeOverlay()
		ui.Box().Key("pin-border").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.BorderWidth(1),
			s.BorderColor(ui.AnimateColorTo(func() s.Color {
				_ = read()
				accent := c.Theme().Accent
				switch {
				case p.compareMode:
					return s.RGBA(255, 69, 132, .85)
				case p.editMode:
					return accent.Alpha(.85)
				case p.clickThrough:
					return accent.Alpha(.45)
				case hovered.Get():
					return accent.Alpha(.55)
				default:
					return s.Transparent
				}
			}, tahoe.ColorMorph()).Get)).IgnoreInput(true)
	})
}

func (a *app) onPinPointer(p *pinWin, ev ui.PointerEvent) bool {
	toOrig := func(ev ui.PointerEvent) (float64, float64) {
		z := max(0.05, p.zoom)
		ox := max(0, min(float64(p.origW), float64(ev.X)/z))
		oy := max(0, min(float64(p.origH), float64(ev.Y)/z))
		return ox, oy
	}
	switch ev.Kind {
	case ui.PointerMove:
		p.hoverX, p.hoverY, p.hasHover = float64(ev.X), float64(ev.Y), true
		if p.editMode && (p.annotDrag || p.annotEditDrg) {
			ox, oy := toOrig(ev)
			if p.annotEditDrg {
				p.annot.MoveEdit(ox, oy)
			} else {
				p.annot.MovePointer(ox, oy)
			}
			return true
		}
		return p.rulerMode || (p.editMode && p.annot.Tool == annotate.ToolLoupe)
	case ui.PointerPress:
		if ev.Button == 1 || (ev.Button == 0 && ev.Mods == ui.Ctrl) {
			if p.editMode && p.textEditing {
				p.commitOrClosePinTextEdit()
				return true
			}
			if p.editMode && p.annot.Tool != annotate.ToolNone {
				p.annot.CancelPointer()
				p.annot.Tool = annotate.ToolNone
				return true
			}
			go mygo.RunOnMain(func() { a.popupPinMenu(p) })
			return true
		}
		if ev.Button == 0 && p.editMode {
			if p.textEditing {
				p.commitOrClosePinTextEdit()
			}
			ox, oy := toOrig(ev)
			idx, part := p.annot.HitTest(ox, oy)
			items := p.annot.Items()
			hitText := part != annotate.EditNone && idx >= 0 && idx < len(items) && items[idx].Tool == annotate.ToolText
			if ev.Clicks >= 2 && hitText {
				p.annotEditDrg = false
				p.annotDrag = false
				p.textEditing = true
				p.textEditIdx = idx
				p.textEditX, p.textEditY = items[idx].P0.X, items[idx].P0.Y
				p.textEditBuf = items[idx].Text
				p.annot.Selected = idx
				return true
			}
			if p.annot.Tool == annotate.ToolText && !hitText {
				p.textEditing = true
				p.textEditIdx = -1
				p.textEditX, p.textEditY = ox, oy
				p.textEditBuf = ""
				return true
			}
			if part != annotate.EditNone {
				hitExistingLoupe := p.annot.Tool == annotate.ToolLoupe && idx >= 0 && idx < len(items) && items[idx].Tool == annotate.ToolLoupe
				hitExistingText := p.annot.Tool == annotate.ToolText && hitText
				if p.annot.Tool == annotate.ToolNone || part == annotate.EditP0 || part == annotate.EditP1 || hitExistingLoupe || hitExistingText {
					if p.annot.BeginEdit(ox, oy) {
						p.annotEditDrg = true
						return true
					}
				}
			}
			if p.annot.Tool == annotate.ToolStep {
				p.annot.BeginPointer(ox, oy)
				return true
			}
			if p.annot.BeginPointer(ox, oy) {
				p.annotDrag = true
				return true
			}
			p.annot.ClearSelection()
			return true
		}
		if ev.Button == 0 && p.rulerMode {
			p.hoverX, p.hoverY, p.hasHover = float64(ev.X), float64(ev.Y), true
			if sp, ok := p.sampleRuler(); ok {
				txt := fmt.Sprintf("%d × %d px", sp.WidthPx(), sp.HeightPx())
				if mygo.App.IsReady() {
					go mygo.RunOnMain(func() { mygo.Clipboard.WriteText(txt) })
				}
				p.setPinNotice(locales.CopiedValue(txt))
			}
			return true
		}
	case ui.PointerRelease:
		if ev.Button == 0 && p.editMode && (p.annotDrag || p.annotEditDrg) {
			ox, oy := toOrig(ev)
			if p.annotEditDrg {
				p.annot.MoveEdit(ox, oy)
				p.annot.EndEdit()
				p.annotEditDrg = false
			} else {
				p.annot.EndPointer(ox, oy)
				p.annotDrag = false
			}
			return true
		}
	case ui.PointerCancel:
		if p.annotDrag || p.annotEditDrg {
			p.annot.CancelPointer()
			p.annotDrag, p.annotEditDrg = false, false
			return true
		}
	}
	return false
}

func (a *app) onPinScroll(p *pinWin, ev ui.ScrollEvent) bool {
	if ev.DY == 0 {
		return false
	}
	if ev.Mods&(ui.Shift|ui.Alt) != 0 {
		delta := int(math.Copysign(5, -float64(ev.DY)))
		go mygo.RunOnMain(func() {
			next := max(15, min(100, p.opacity+delta))
			if next != p.opacity {
				p.opacity = next
				if p.win != nil && !p.win.IsDestroyed() {
					p.win.SetOpacity(float64(next) / 100)
				}
				p.setPinNotice(locales.OpacityPercent(float64(next) / 100))
			}
		})
		return true
	}
	factor := 1.0 - float64(ev.DY)*0.004
	if !ev.Precise {
		if ev.DY < 0 {
			factor = 1.08
		} else {
			factor = 1.0 / 1.08
		}
	}
	ax, ay := float64(ev.X), float64(ev.Y)
	go mygo.RunOnMain(func() { p.applyZoom(p.zoom*factor, ax, ay) })
	return true
}

func (a *app) pushClosedPin(rec closedPinRecord) {
	if len(rec.png) == 0 {
		return
	}
	a.closedPins = append(a.closedPins, rec)
	total := 0
	for _, r := range a.closedPins {
		total += len(r.png)
	}
	// 先按条数、再按总字节数淘汰最旧记录（至少保留刚关闭的这一张）。
	for len(a.closedPins) > 1 && (len(a.closedPins) > maxClosedPinCap || total > maxClosedPinBytes) {
		total -= len(a.closedPins[0].png)
		a.closedPins[0] = closedPinRecord{}
		a.closedPins = a.closedPins[1:]
	}
}

// decodeClosedPin 把记录里的 PNG 解码回可显示的 NRGBA。
func decodeClosedPin(rec closedPinRecord) (*image.NRGBA, error) {
	img, err := decodeImageLimited(rec.png)
	if err != nil {
		return nil, err
	}
	return toNRGBA(img), nil
}

// RestoreLastPin 恢复最近一次关闭的贴图窗口（支持连续恢复多张）。解码在后台完成，窗口在主线程创建。
func (a *app) RestoreLastPin() {
	if len(a.closedPins) == 0 {
		return
	}
	last := a.closedPins[len(a.closedPins)-1]
	a.closedPins[len(a.closedPins)-1] = closedPinRecord{}
	a.closedPins = a.closedPins[:len(a.closedPins)-1]
	go func() {
		img, err := decodeClosedPin(last)
		if err != nil {
			return
		}
		mygo.RunOnMain(func() {
			a.showPinFull(img, last.png, last.at, last.origW, last.origH, last.zoom, last.opacity, last.cutout, last.paletteColors, last.paletteFmt)
		})
	}()
}

func (a *app) sessionStatus(msg textMessage) {
	a.extraStatus = msg
	a.refreshMenu()
}

func (a *app) closeAllPins() {
	pins := append([]*pinWin(nil), a.pins...)
	for _, p := range pins {
		if p.win != nil {
			p.win.Close()
		}
	}
}

func (a *app) dropPin(p *pinWin) {
	for i, q := range a.pins {
		if q == p {
			a.pins = append(a.pins[:i], a.pins[i+1:]...)
			return
		}
	}
}
