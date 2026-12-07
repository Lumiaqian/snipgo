package main

import (
	"context"
	"image"
	"time"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/locales"
)

type countdownSession struct {
	win       *mygo.Window
	cancel    context.CancelFunc
	remaining int
	tick      ui.Signal[int]
}

// startDelayedCapture 启动倒计时延时定格截图（方便从容展开二级悬停菜单或 Tooltip）。
func (a *app) startDelayedCapture(seconds int) {
	if seconds <= 0 {
		seconds = a.cfg.DelaySeconds
	}
	if seconds <= 0 {
		seconds = 3
	}
	a.stopCountdown()
	if a.session != nil {
		a.session.Cancel()
	}

	ctx, cancel := context.WithCancel(context.Background())
	cd := &countdownSession{
		cancel:    cancel,
		remaining: seconds,
	}
	a.countdown = cd

	scale := max(1, mygo.Theme.Preferences().TextScale)
	width, height := int(countdownWinW*scale), int(countdownWinH*scale)
	pos := a.placeTopCenterPill(width, height)
	cd.win = mygo.NewWindow(mygo.WindowOptions{
		Title:           overlayTitle,
		Width:           width,
		Height:          height,
		X:               pos.X,
		Y:               pos.Y,
		Frameless:       true,
		Transparent:     true,
		Vibrancy:        vibrancyForGlassLevel(a.cfg.GlassLevel),
		CornerRadius:    21,
		Panel:           true,
		AlwaysOnTop:     true,
		DisableResize:   true,
		DisableMinimize: true,
		DisableMaximize: true,
		Content: ui.View(func() {
			a.paintCountdownView(cd)
		}),
	})
	cd.win.SetContentProtection(true)
	applyWindowTheme(cd.win, themeStateFromConfig(a.cfg))

	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				mygo.RunOnMain(func() {
					if a.countdown != cd {
						return
					}
					cd.remaining--
					if cd.remaining <= 0 {
						a.triggerCountdownNow()
						return
					}
					cd.tick.Set(cd.remaining)
				})
			}
		}
	}()
}

func (a *app) placeTopCenterPill(w, h int) image.Point {
	displays := mygo.Screen.Displays()
	if len(displays) == 0 {
		return image.Pt(400, 48)
	}
	wa := displays[0].WorkArea
	cur := mygo.Screen.CursorScreenPoint()
	pt := image.Pt(cur.X, cur.Y)
	for _, d := range displays {
		r := image.Rect(d.WorkArea.X, d.WorkArea.Y, d.WorkArea.X+d.WorkArea.Width, d.WorkArea.Y+d.WorkArea.Height)
		if pt.In(r) {
			wa = d.WorkArea
			break
		}
	}
	return image.Pt(wa.X+(wa.Width-w)/2, wa.Y+18)
}

const (
	countdownWinW = 308
	countdownWinH = 42
)

func (a *app) triggerCountdownNow() {
	a.stopCountdown()
	// 预留一帧让倒计时胶囊彻底从合成器消失后定格桌面。
	go func() {
		time.Sleep(45 * time.Millisecond)
		if !mygo.App.IsReady() {
			return
		}
		mygo.RunOnMain(func() {
			if a.session != nil {
				a.session.StartFrozen()
			}
		})
	}()
}

func (a *app) stopCountdown() {
	cd := a.countdown
	if cd == nil {
		return
	}
	a.countdown = nil
	if cd.cancel != nil {
		cd.cancel()
	}
	if cd.win != nil && !cd.win.IsDestroyed() {
		cd.win.Close()
	}
}

func (a *app) paintCountdownView(cd *countdownSession) {
	withAppTheme(func() {
		handlePanelWindowShortcuts(a.stopCountdown)
		ui.Shortcut(0, ui.KeyEnter, a.triggerCountdownNow)
		ui.Shortcut(0, ui.KeySpace, a.triggerCountdownNow)
		tahoe.FloatingCapsule(ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 12),
			s.Gap(6), s.Align(s.Center)), 21, s.Palette.Border).Children(func() {
			ui.Icon(iconTimer).AccessHidden(true).Style(s.FontSize(textSize(15)), s.TextColor(s.Palette.Accent))
			ui.Text(func() string {
				n := cd.tick.Get()
				if n <= 0 {
					n = cd.remaining
				}
				return locales.CaptureCountdown(n)
			}).Style(s.Grow(1), s.MinWidth(0), s.FontSize(textSize(12.5)), s.FontWeight(600), s.FontFeatures("tnum"),
				s.SingleLine(true), s.Ellipsis("…")).
				ContentTransition(ui.ContentTransition{Numeric: true})
			miniPillBtnLabeled(nil, locales.CaptureNow(), locales.CaptureImmediately(), true).OnClick(a.triggerCountdownNow)
			miniPillBtn(nil, locales.Cancel(), false).OnClick(a.stopCountdown)
		})
	})
}
