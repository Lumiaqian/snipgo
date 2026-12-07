package main

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"math"
	"sync"
	"time"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/scrollcap"
	"snipgo/locales"
)

const (
	scrollCtrlW = 300
	scrollCtrlH = 340

	// 预览位图宽度：面板内预览区约 208pt，按 2x 屏取 480px 足够清晰，避免把整张长图转成位图。
	scrollPreviewMaxW = 480
	// 预览位图更新的最小间隔，避免每帧都重建位图。
	scrollPreviewInterval = 250 * time.Millisecond
)

type scrollCaptureSession struct {
	sel      image.Rectangle
	frameWin *mygo.Window
	ctrlWin  *mygo.Window
	cancel   context.CancelFunc

	mu         sync.Mutex
	stitch     *scrollcap.Stitcher
	preview    *ui.Bitmap
	pxW        int
	pxH        int
	frames     int
	capped     bool // 已达最大长度，后续帧被拒绝
	generation uint64
	paused     bool
	done       bool

	lastPreview time.Time // 上次生成预览的时间
	changed     ui.Signal[uint64]
	previewDue  bool // 有尚未体现在预览中的新帧（节流期间累积）
}

func (a *app) startScrollCapture(sel image.Rectangle) {
	sel = sel.Canon()
	if sel.Dx() < 32 || sel.Dy() < 48 {
		return
	}
	a.stopScrollCapture()
	if a.session != nil {
		a.session.Cancel()
	}

	ctx, cancel := context.WithCancel(context.Background())
	sc := &scrollCaptureSession{
		sel:    sel,
		cancel: cancel,
		stitch: scrollcap.New(),
	}
	a.scrollCap = sc

	// 1. 穿透式绿色取景虚线框窗口（鼠标事件完全穿透到底层应用供自由滚轮，且开启硬件截图保护绝不入镜）。
	pad := 3
	fx, fy := sel.Min.X-pad, sel.Min.Y-pad
	fw, fh := sel.Dx()+pad*2, sel.Dy()+pad*2
	sc.frameWin = mygo.NewWindow(mygo.WindowOptions{
		Title:             overlayTitle,
		Width:             fw,
		Height:            fh,
		X:                 40,
		Y:                 40,
		Frameless:         true,
		Transparent:       true,
		DisableResize:     true,
		DisableMaximize:   true,
		DisableShadow:     true,
		Panel:             true,
		AlwaysOnTop:       true,
		IgnoreMouseEvents: true,
		Content: ui.View(func() {
			withAppTheme(func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.BorderWidth(2), s.BorderColor(s.RGB(52, 199, 89))).IgnoreInput(true)
			})
		}),
	})
	sc.frameWin.SetContentProtection(true)
	preparePinWindow(sc.frameWin)
	sc.frameWin.SetIgnoreMouseEvents(true)
	sc.frameWin.SetBounds(mygo.Rectangle{X: fx, Y: fy, Width: fw, Height: fh})

	// 2. 右侧（或左侧）悬浮实时长图预览与完成控制面板
	scale := max(1, mygo.Theme.Preferences().TextScale)
	w := int(math.Ceil(scrollCtrlW * scale))
	h := int(math.Ceil(scrollCtrlH * min(1.3, scale)))
	ctrlPos := a.placeSidePanel(sel, w, h)
	sc.ctrlWin = mygo.NewWindow(mygo.WindowOptions{
		Title:           overlayTitle,
		Width:           w,
		Height:          h,
		X:               ctrlPos.X,
		Y:               ctrlPos.Y,
		Frameless:       true,
		Transparent:     true,
		Vibrancy:        vibrancyForGlassLevel(a.cfg.GlassLevel),
		CornerRadius:    panelCornerRadius,
		Panel:           true,
		AlwaysOnTop:     true,
		DisableResize:   true,
		DisableMinimize: true,
		DisableMaximize: true,
		Content: ui.View(func() {
			a.paintScrollCtrlView(sc)
		}),
	})
	sc.ctrlWin.SetContentProtection(true)
	applyWindowTheme(sc.ctrlWin, themeStateFromConfig(a.cfg))
	sc.ctrlWin.OnClosed(func() {
		if a.scrollCap == sc {
			a.stopScrollCapture()
		}
	})

	// 3. 后台定时采样选区像素并增量拼接
	go a.runScrollCaptureLoop(ctx, sc)
}

func (a *app) placeSidePanel(anchor image.Rectangle, w, h int) image.Point {
	displays := mygo.Screen.Displays()
	if len(displays) == 0 {
		return image.Pt(anchor.Max.X+14, anchor.Min.Y)
	}
	screen := image.Rect(
		displays[0].WorkArea.X,
		displays[0].WorkArea.Y,
		displays[0].WorkArea.X+displays[0].WorkArea.Width,
		displays[0].WorkArea.Y+displays[0].WorkArea.Height,
	)
	mid := image.Pt((anchor.Min.X+anchor.Max.X)/2, (anchor.Min.Y+anchor.Max.Y)/2)
	for _, d := range displays {
		wa := image.Rect(d.WorkArea.X, d.WorkArea.Y, d.WorkArea.X+d.WorkArea.Width, d.WorkArea.Y+d.WorkArea.Height)
		if mid.In(wa) {
			screen = wa
			break
		}
	}
	x := anchor.Max.X + 14
	if x+w > screen.Max.X-8 {
		x = anchor.Min.X - w - 14
	}
	x = max(screen.Min.X+8, min(x, screen.Max.X-w-8))
	y := max(screen.Min.Y+8, min(anchor.Min.Y, screen.Max.Y-h-8))
	return image.Pt(x, y)
}

func (sc *scrollCaptureSession) togglePause() {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.paused = !sc.paused
	sc.generation++
}

// Caller holds sc.mu while checking and committing the frame.
func (sc *scrollCaptureSession) acceptsFrame(generation uint64) bool {
	return !sc.done && !sc.paused && sc.generation == generation
}

func (a *app) runScrollCaptureLoop(ctx context.Context, sc *scrollCaptureSession) {
	captureOnce := func() {
		sc.mu.Lock()
		generation := sc.generation
		skip := !sc.acceptsFrame(generation)
		sc.mu.Unlock()
		if skip {
			return
		}
		shotCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		img, err := a.captureRect(shotCtx, sc.sel)
		if err != nil || img == nil || img.Bounds().Empty() {
			return
		}
		sc.mu.Lock()
		if !sc.acceptsFrame(generation) {
			sc.mu.Unlock()
			return
		}
		_, changed := sc.stitch.Push(img)
		if changed {
			sc.pxW, sc.pxH = sc.stitch.Size()
			sc.frames = sc.stitch.Frames()
			sc.previewDue = true
		}
		capped := sc.stitch.Capped()
		capChanged := capped != sc.capped
		sc.capped = capped
		// 预览只做缩小合成（增量、与新增高度成正比）并节流；完整拼图仅在完成时生成。
		var pv *image.NRGBA
		if sc.previewDue && time.Since(sc.lastPreview) >= scrollPreviewInterval {
			pv = sc.stitch.Preview(scrollPreviewMaxW)
			sc.lastPreview = time.Now()
			sc.previewDue = false
		}
		sc.mu.Unlock()

		if pv == nil && !changed && !capChanged {
			return
		}
		mygo.RunOnMain(func() {
			if a.scrollCap != sc {
				return
			}
			if pv != nil {
				bmp := ui.NewBitmap(pv)
				sc.mu.Lock()
				sc.preview = bmp
				sc.mu.Unlock()
			}
			sc.changed.Update(func(v uint64) uint64 { return v + 1 })
		})
	}

	captureOnce()
	ticker := time.NewTicker(160 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			captureOnce()
		}
	}
}

func (a *app) finishScrollCapture(mode string) {
	sc := a.scrollCap
	if sc == nil {
		return
	}
	sc.mu.Lock()
	sc.done = true
	res := sc.stitch.Result()
	sel := sc.sel
	sc.mu.Unlock()
	a.stopScrollCapture()

	if res == nil || res.Bounds().Empty() {
		return
	}
	go func() {
		var buf bytes.Buffer
		if png.Encode(&buf, res) != nil {
			return
		}
		pngBytes := buf.Bytes()
		a.recordHistory(pngBytes, res.Bounds().Dx(), res.Bounds().Dy(), 0)
		mygo.RunOnMain(func() {
			switch mode {
			case "copy":
				err := mygo.Clipboard.WriteImage(pngBytes)
				message := func() string {
					return copyResultMessage(err, locales.ScrollCopied(res.Bounds().Dx(), res.Bounds().Dy()))
				}
				a.sessionStatus(message)
				a.showActionToast(message())
			case "pin":
				dipW, dipH, zoom := longPinGeometry(res.Bounds().Dx(), res.Bounds().Dy(), sel.Dx())
				a.showPinWithState(res, pngBytes, sel.Min, dipW, dipH, zoom, 100, false)
			case "saveAs":
				a.SavePNGAs(pngBytes)
			case "save":
				a.SavePNG(pngBytes)
			}
		})
	}()
}

// longPinGeometry 返回长截图贴图的自然 DIP 尺寸与初始缩放：
// 保持原始宽高比（编辑坐标与图像一致），用 zoom 让高度不超过 680。
func longPinGeometry(pxW, pxH, selDIPW int) (dipW, dipH int, zoom float64) {
	scale := max(1.0, float64(pxW)/float64(max(1, selDIPW)))
	dipW = max(80, int(float64(pxW)/scale))
	dipH = max(80, int(float64(pxH)/scale))
	zoom = min(1.0, 680.0/float64(dipH))
	return
}

func (a *app) stopScrollCapture() {
	sc := a.scrollCap
	if sc == nil {
		return
	}
	a.scrollCap = nil
	sc.mu.Lock()
	sc.done = true
	sc.mu.Unlock()
	if sc.cancel != nil {
		sc.cancel()
	}
	if sc.frameWin != nil && !sc.frameWin.IsDestroyed() {
		sc.frameWin.Close()
	}
	if sc.ctrlWin != nil && !sc.ctrlWin.IsDestroyed() {
		sc.ctrlWin.Close()
	}
}

func (a *app) paintScrollCtrlView(sc *scrollCaptureSession) {
	_ = ui.Current().Locale()
	type scrollPreview struct {
		bitmap                *ui.Bitmap
		width, height, frames int
		capped, paused        bool
	}
	preview := ui.NewMemo(func() scrollPreview {
		_ = sc.changed.Get()
		sc.mu.Lock()
		defer sc.mu.Unlock()
		return scrollPreview{sc.preview, sc.pxW, sc.pxH, sc.frames, sc.capped, sc.paused}
	})
	pause := func() {
		sc.togglePause()
		sc.changed.Update(func(v uint64) uint64 { return v + 1 })
	}
	save := func() { a.finishScrollCapture("save") }
	pin := func() { a.finishScrollCapture("pin") }
	copyImage := func() { a.finishScrollCapture("copy") }
	withAppTheme(func() {
		handlePanelWindowShortcuts(a.stopScrollCapture)
		ui.Shortcut(0, ui.KeySpace, pause)
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyS, func() { a.finishScrollCapture("saveAs") })
		ui.Shortcut(ui.Cmd, ui.KeyS, save)
		ui.Shortcut(ui.Cmd, ui.KeyT, pin)
		ui.Shortcut(0, ui.KeyT, pin)
		ui.Shortcut(0, ui.KeyEnter, copyImage)
		tahoe.GlassPanel(ui.Column()).Children(func() {
			tahoe.PanelHeader(iconScrollCap, locales.ScrollingCapture(), func() {
				pinMiniIconBtn(iconClose, locales.CancelScrollCapture(), locales.CancelPanelTip()).OnClick(a.stopScrollCapture)
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(0, 14), s.Gap(5)).Children(func() {
				ui.DynamicOn(func() bool { return preview.Get().paused }, func(paused bool) {
					label := locales.Stitching()
					if paused {
						label = locales.Paused()
					}
					tahoe.StatusBadge(label, !paused).Style(s.AlignSelf(s.End))
				})
				ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Radius(13), s.Overflow(s.Clip),
					s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.RGBA(52, 199, 89, .45)),
					s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					type imageView struct {
						bmp  *ui.Bitmap
						tall bool
					}
					ui.DynamicOn(func() imageView {
						state := preview.Get()
						return imageView{state.bitmap, state.height > state.width}
					}, func(img imageView) {
						if img.bmp == nil {
							ui.Text(locales.PreparingCapture()).Style(s.FontSize(textSize(12)), s.TextColor(s.Palette.TextMuted))
						} else if img.tall {
							ui.Image(img.bmp).Fit(ui.Cover).ObjectPosition(.5, 1).Style(s.Width(s.Fill), s.Height(s.Fill))
						} else {
							ui.Image(img.bmp).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
						}
					})
				})
				ui.Show(func() bool { return preview.Get().capped }, func() {
					ui.Text(locales.ScrollLengthLimit(scrollcap.DefaultMaxHeight)).Style(s.FontSize(textSize(11)), s.TextColor(s.Palette.TextMuted))
				})
				ui.Text(func() string {
					state := preview.Get()
					if state.frames > 1 {
						return locales.ScrollStitched(state.width, state.height, state.frames)
					}
					if state.height > 0 {
						return locales.ScrollStartHint(state.width, state.height)
					}
					return locales.ScrollInsideSelection()
				}).Style(s.FontSize(textSize(11)), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted)).
					ContentTransition(ui.ContentTransition{Numeric: true})
			})
			ui.Row().Style(s.Padding(8, 14), s.Gap(5), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Shrink(0)).Children(func() {
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.DynamicOn(func() bool { return preview.Get().paused }, func(paused bool) {
						glyph, label, tip := iconPause, locales.PauseStitching(), locales.PauseStitchingTip()
						if paused {
							glyph, label, tip = iconPlay, locales.ResumeStitching(), locales.ResumeStitchingTip()
						}
						tahoe.IconToolButton(glyph, label, tip, paused, false).OnClick(pause)
					})
					pinMiniIconBtn(iconPin, locales.PinScrollCapture(), locales.PinScrollCaptureTip()).OnClick(pin)
					pinMiniIconBtn(iconSave, locales.SaveScrollCapture(), locales.SaveScrollCaptureTip()).OnClick(save)
				})
				tahoe.PillButtonLabeled(iconCheck, locales.Copy(), locales.FinishCopy(), locales.FinishCopyTip(), 28,
					10, 14, 12, true, false).OnClick(copyImage)
			})
		})
	})
}
