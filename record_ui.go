package main

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Lumiaqian/mygo-ui-sdk/behaviors"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/recordsess"
	"snipgo/internal/uitext"
	"snipgo/internal/videocap"
	"snipgo/locales"
)

type regionRecording struct {
	agentCancel                            context.CancelFunc
	countdown                              *recordCountdown
	region                                 recordsess.Region
	stream                                 videocap.Recorder
	frame, ctrl                            *mygo.Window
	path                                   string
	controlBounds                          mygo.Rectangle
	level                                  float64
	pendingAudio                           string
	interrupted                            bool
	started, pausedAt, confirmUntil        time.Time
	removed                                time.Duration
	busy, system, mic, hadAudio, micDenied bool
	controlsVersion                        ui.Signal[uint64]
	controlMode                            ui.Signal[bool]
}

func (r *regionRecording) elapsed() time.Duration {
	if r.started.IsZero() {
		return 0
	}
	now := time.Now()
	if !r.pausedAt.IsZero() {
		now = r.pausedAt
	}
	return now.Sub(r.started) - r.removed
}

func (r *regionRecording) clock() string {
	sec := int(r.elapsed().Seconds())
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}

func (r *regionRecording) audioLabel() string {
	switch {
	case r.pendingAudio == "mic":
		return locales.SwitchMic()
	case r.pendingAudio == "system":
		return locales.SwitchSystemAudio()
	case r.micDenied && r.system:
		return locales.SystemAudioMicFailed()
	case r.micDenied:
		return locales.MutedMicFailed()
	case r.system && r.mic:
		return locales.SystemAudioAndMic()
	case r.system:
		return locales.SystemAudio()
	case r.mic:
		return locales.Microphone()
	default:
		return locales.Muted()
	}
}

func (r *regionRecording) pauseLabel() string {
	if !r.pausedAt.IsZero() {
		return locales.Resume()
	}
	return locales.Pause()
}

func (r *regionRecording) discardLabel() string {
	if time.Now().Before(r.confirmUntil) {
		return locales.ConfirmDiscard()
	}
	return locales.Cancel()
}

func (r *regionRecording) menu(a *app) []*mygo.MenuItem {
	if r.agentCancel != nil {
		return []*mygo.MenuItem{{Label: locales.StopAgentRecording(), Click: func(*mygo.MenuItem, *mygo.Window) { r.agentCancel() }}}
	}
	if cd := r.countdown; cd != nil {
		return []*mygo.MenuItem{{Label: locales.StartRecordingNow(), Click: func(*mygo.MenuItem, *mygo.Window) { cd.resolve(true) }}, {Label: locales.CancelRecordingCountdown(), Click: func(*mygo.MenuItem, *mygo.Window) { cd.resolve(false) }}}
	}
	pause, discard := locales.PauseRecording(), locales.DiscardRecording()
	if !r.pausedAt.IsZero() {
		pause = locales.ResumeRecording()
	}
	if time.Now().Before(r.confirmUntil) {
		discard = locales.ConfirmDiscardRecording()
	}
	return []*mygo.MenuItem{
		{Label: locales.StopRecordingClock(r.clock()), Click: func(*mygo.MenuItem, *mygo.Window) { a.endRecording(false) }},
		{Label: pause, Click: func(*mygo.MenuItem, *mygo.Window) { a.changeRecording("pause") }},
		{Label: discard, Click: func(*mygo.MenuItem, *mygo.Window) { a.endRecording(true) }},
	}
}

func (a *app) startRecording(sel image.Rectangle) {
	if a.recording != nil {
		return
	}
	if a.allowCapture() != nil {
		return
	}
	displays, err := a.currentDisplays()
	if err != nil {
		a.showActionToast(locales.RecordStartFailed(uitext.Error(err)))
		return
	}
	region, err := recordsess.Select(sel, displays)
	if err != nil {
		a.showActionToast(locales.RecordStartFailed(uitext.Error(err)))
		return
	}
	stream, err := videocap.NewRecorder()
	if err != nil {
		a.showActionToast(locales.RecordStartFailed(uitext.Error(err)))
		return
	}
	root := filepath.Join(os.TempDir(), "snipgo-recordings")
	if err = os.MkdirAll(root, 0700); err != nil {
		a.showActionToast(locales.RecordStartFailed(uitext.Error(err)))
		stream.Close()
		return
	}
	dir, err := os.MkdirTemp(root, "clip-")
	if err != nil {
		stream.Close()
		a.showActionToast(locales.RecordStartFailed(uitext.Error(err)))
		return
	}
	r := &regionRecording{region: region, stream: stream, path: filepath.Join(dir, "SnipGo.mp4"), busy: true}
	a.recording = r
	fromFrozen := !a.session.IsLive()
	a.session.Cancel()
	if a.cfg.RecordCountdown {
		r.countdown = &recordCountdown{fromFrozen: fromFrozen, deadline: time.Now().Add(3 * time.Second)}
		r.countdown.finish = func(start bool) {
			a.deferUI(func() {
				r.ctrl.Hide()
				r.countdown = nil
				r.controlMode.Set(true)
				if !start {
					a.closeRecording(r)
					os.RemoveAll(dir)
					return
				}
				r.ctrl.SetBounds(r.controlBounds)
				a.beginRegionStream(r)
			})
		}
	}
	a.openRecordingControls(r)
	if region.Global != sel {
		a.showActionToast(locales.RecordingDisplayChoice())
	}
	if cd := r.countdown; cd != nil {
		cd.timer = time.AfterFunc(time.Until(cd.deadline), func() { runOnMain(func() { cd.resolve(true) }) })
		r.ctrl.Focus()
		return
	}
	a.beginRegionStream(r)
}

type recordCountdown struct {
	fromFrozen bool
	deadline   time.Time
	timer      *time.Timer
	finish     func(bool)
}

// Timer and input events resolve on the main thread. A queued event may outlive its window.
func (cd *recordCountdown) resolve(start bool) {
	if cd.finish == nil {
		return
	}
	finish := cd.finish
	cd.finish = nil
	if cd.timer != nil {
		cd.timer.Stop()
	}
	finish(start)
}

func (a *app) beginRegionStream(r *regionRecording) {
	region := r.region
	go func() {
		l := region.Local
		err := r.stream.Start(context.Background(), r.path, region.Display.ID, int64(l.Min.X), int64(l.Min.Y), int64(l.Dx()), int64(l.Dy()), region.Display.Scale)
		runOnMain(func() {
			r.busy = false
			if err != nil {
				a.closeRecording(r)
				os.RemoveAll(filepath.Dir(r.path))
				a.showActionToast(locales.RecordStartFailed(uitext.Error(err)))
				return
			}
			r.started = time.Now()
			a.updateRecordingStatus(r)
			r.controlsVersion.Update(func(v uint64) uint64 { return v + 1 })
			r.ctrl.ShowInactive()
			a.refreshMenu()
		})
	}()
}

func (a *app) openRecordingControls(r *regionRecording) {
	b := r.region.Global.Inset(-3)
	r.frame = mygo.NewWindow(mygo.WindowOptions{
		Title:             overlayTitle,
		Width:             b.Dx(),
		Height:            b.Dy(),
		Frameless:         true,
		Transparent:       true,
		AlwaysOnTop:       true,
		Panel:             true,
		DisableShadow:     true,
		IgnoreMouseEvents: true,
		Content: ui.View(func() {
			withAppTheme(func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.BorderWidth(2), s.BorderColor(func() s.Color {
					_ = r.controlsVersion.Get()
					if !r.pausedAt.IsZero() {
						return s.RGB(255, 159, 10)
					}
					return s.RGB(255, 69, 58)
				})).IgnoreInput(true)
			})
		})})
	r.frame.SetContentProtection(true)
	preparePinWindow(r.frame)
	r.frame.SetIgnoreMouseEvents(true)
	r.frame.SetBounds(mygo.Rectangle{X: b.Min.X, Y: b.Min.Y, Width: b.Dx(), Height: b.Dy()})
	work := r.region.Display.Bounds
	for _, d := range mygo.Screen.Displays() {
		if d.ID == r.region.Display.ID {
			w := d.WorkArea
			work = image.Rect(w.X, w.Y, w.X+w.Width, w.Y+w.Height)
			break
		}
	}
	boundsFor := func(width, height int) mygo.Rectangle {
		pos := behaviors.PlaceFloating(work, r.region.Global, image.Pt(width, height), behaviors.PlacementOptions{PreferredSide: behaviors.SideBottom, Align: behaviors.AlignCenter, Gap: 10}).Point
		return mygo.Rectangle{X: pos.X, Y: pos.Y, Width: width, Height: height}
	}
	scale := float32(max(1, mygo.Theme.Preferences().TextScale))
	r.controlBounds = boundsFor(int(math.Ceil(360*float64(scale))), int(math.Ceil(44*float64(scale))))
	bounds := r.controlBounds
	if cd := r.countdown; cd != nil {
		width, height := recordingCountdownSize(cd.fromFrozen, scale)
		bounds = boundsFor(width, height)
	}
	r.ctrl = mygo.NewWindow(mygo.WindowOptions{
		Title:           locales.RecordControlTitle(),
		Width:           bounds.Width,
		Height:          bounds.Height,
		X:               bounds.X,
		Y:               bounds.Y,
		Frameless:       true,
		Panel:           true,
		AlwaysOnTop:     true,
		DisableResize:   true,
		DisableMaximize: true,
		Transparent:     true,
		Vibrancy:        vibrancyForGlassLevel(a.cfg.GlassLevel),
		CornerRadius:    22,
		Hidden:          true,
		Content: ui.View(func() {
			cd := r.countdown
			ui.Show(func() bool { return cd != nil && !r.controlMode.Get() }, func() {
				paintRecordCountdown(cd)
			}, func() {
				a.paintRecording(r)
			})
		}),
	})
	r.ctrl.OnClose(func(e *mygo.CloseEvent) {
		if a.recording == r {
			e.PreventDefault()
			a.endRecording(true)
		}
	})
	r.ctrl.SetContentProtection(true)
	applyWindowTheme(r.ctrl, themeStateFromConfig(a.cfg))
	r.ctrl.Show()
	if a.tray != nil {
		a.tray.SetTitle("🔴")
		a.refreshMenu()
	}
}

func recordingCountdownLabel(fromFrozen bool, remaining int) string {
	if fromFrozen {
		return locales.RecordCountdownLive(remaining)
	}
	return locales.RecordCountdown(remaining)
}

func recordingCountdownSize(fromFrozen bool, scale float32) (int, int) {
	measure := func(label string, size float32) float32 {
		return ui.ShapeText(label, s.Of(s.FontSize(scaleText(size, scale)), s.FontWeight(600)), 0).Width
	}
	label := recordingCountdownLabel(fromFrozen, 3)
	width := measure(label, 12) + measure(locales.StartNow(), 11) + scaleText(26.5, scale) + 81
	return max(328, int(math.Ceil(float64(width)))), max(42, int(math.Ceil(float64(scaleText(26, scale))))+14)
}

func paintRecordCountdown(cd *recordCountdown) {
	withAppTheme(func() {
		c := ui.Current()
		count := func() int { return max(1, int(math.Ceil(time.Until(cd.deadline).Seconds()))) }
		remaining := ui.NewSignal(count())
		var cancelTick func()
		var update func()
		update = func() {
			n := count()
			remaining.Set(n)
			if n > 1 {
				cancelTick = c.After(time.Until(cd.deadline.Add(-time.Duration(n-1)*time.Second)), update)
			}
		}
		if n := remaining.Peek(); n > 1 {
			cancelTick = c.After(time.Until(cd.deadline.Add(-time.Duration(n-1)*time.Second)), update)
		}
		ui.OnCleanup(func() {
			if cancelTick != nil {
				cancelTick()
			}
		})
		start, cancel := func() { cd.resolve(true) }, func() { cd.resolve(false) }
		ui.Shortcut(0, ui.KeyEscape, cancel)
		ui.Shortcut(0, ui.KeyEnter, start)
		ui.Shortcut(0, ui.KeySpace, start)
		tahoe.FloatingCapsule(ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 12), s.Gap(5), s.Align(s.Center)),
			21, s.Palette.Border).Children(func() {
			ui.Icon(iconRecord).AccessHidden(true).Style(s.FontSize(textSize(15)), s.TextColor(s.RGB(236, 64, 56)))
			ui.Text(func() string { return recordingCountdownLabel(cd.fromFrozen, remaining.Get()) }).
				Style(s.Grow(1), s.MinWidth(0), s.FontSize(textSize(12)), s.FontFeatures("tnum"), s.SingleLine(true), s.Ellipsis("…")).
				ContentTransition(ui.ContentTransition{Numeric: true})
			miniPillBtnLabeled(nil, locales.StartNow(), locales.StartNow(), true).OnClick(start)
			pinMiniIconBtn(iconClose, locales.Cancel(), "").OnClick(cancel)
		})
	})
}

func (a *app) paintRecording(r *regionRecording) {
	withAppTheme(func() {
		if r.agentCancel != nil {
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Text(locales.AgentRecording()).Style(s.FontSize(textSize(12)))
				miniPillBtn(nil, locales.StopAgentRecording(), false).OnClick(r.agentCancel)
			})
			return
		}
		read := r.controlsVersion.Get
		paused := func() bool { _ = read(); return !r.pausedAt.IsZero() }
		busy := func() bool { _ = read(); return r.busy }
		confirmsDiscard := func() bool { _ = read(); return time.Now().Before(r.confirmUntil) }
		pause := func() { a.changeRecording("pause") }
		system := func() { a.changeRecording("system") }
		mic := func() { a.changeRecording("mic") }
		discard, stop := func() { a.endRecording(true) }, func() { a.endRecording(false) }
		ui.Shortcut(0, ui.KeySpace, pause)
		ui.Shortcut(0, ui.KeyA, system)
		ui.Shortcut(0, ui.KeyM, mic)
		ui.Shortcut(0, ui.KeyEscape, discard)
		ui.Shortcut(0, ui.KeyEnter, stop)

		bar := behaviors.Toolbar(behaviors.ToolbarOptions{Label: locales.RecordControls()})
		tahoe.FloatingCapsule(bar.Root.Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 12),
			s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(3)), 22, s.Palette.Border).Children(func() {
			ui.Row().Style(s.Gap(5), s.Align(s.Center)).DragWindow().Tooltip(func() string { _ = read(); return r.audioLabel() }).Children(func() {
				ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(s.RGB(255, 69, 58)),
					s.When(paused, s.Background(s.RGB(255, 159, 10))))
				ui.Text(func() string { _ = read(); return r.clock() }).
					Style(s.MinWidth(textSize(43)), s.FontSize(textSize(13)), s.FontWeight(600), s.FontFeatures("tnum"), s.NoWrap(true))
			})
			tahoe.ToolbarDivider()
			ui.DynamicOn(paused, func(paused bool) {
				glyph, tip := iconPause, locales.PauseRecordingTip()
				if paused {
					glyph, tip = iconPlay, locales.ResumeRecordingTip()
				}
				tahoe.IconToolButton(glyph, r.pauseLabel(), tip, paused, false).Disabled(busy).OnClick(pause)
			})
			tahoe.IconToolButton(iconSystemSound, locales.SystemAudio(), "", func() bool { _ = read(); return r.system }, false).
				Tooltip(func() string { _ = read(); return locales.ToggleSystemAudioTip(r.audioLabel()) }).Disabled(busy).OnClick(system)
			ui.Box().Style(s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				tahoe.IconToolButton(iconMicrophone, locales.Microphone(), "", func() bool { _ = read(); return r.mic }, false).
					Tooltip(func() string { _ = read(); return locales.ToggleMicrophoneTip(r.audioLabel()) }).Disabled(busy).OnClick(mic)
				ui.Text(func() string {
					_ = read()
					if r.micDenied {
						return "!"
					}
					if r.pendingAudio == "mic" {
						return "…"
					}
					return ""
				}).Style(s.Position(s.Absolute), s.Right(2), s.Top(2), s.FontSize(textSize(10)),
					s.FontWeight(700), s.TextColor(s.Palette.Danger)).IgnoreInput(true).AccessHidden(true)
				ui.Show(func() bool { _ = read(); return r.mic && r.level > .01 }, func() {
					ui.Box().Style(s.Position(s.Absolute), s.Right(2), s.Top(2), s.Radius(3),
						s.Background(s.RGB(52, 199, 89)), s.Width(5), s.Height(5)).IgnoreInput(true)
				})
			})
			tahoe.ToolbarDivider()
			red := s.RGB(207, 50, 44)
			pinMiniIconBtn(iconClose, locales.Cancel(), locales.DiscardRecordingTip()).
				Label(func() string { _ = read(); return r.discardLabel() }).Disabled(busy).OnClick(discard).
				Style(s.When(confirmsDiscard, s.Background(red.Alpha(.18)), s.BorderWidth(1), s.BorderColor(red.Alpha(.55))))
			tip := locales.StopRecordingTip()
			if a.cfg.SnipShortcut != "" && a.shortcutErr == nil {
				tip = locales.StopRecordingGlobalTip(strings.Join(formatMacShortcutSymbols(a.cfg.SnipShortcut), ""))
			}
			actionPillBtn(iconRecord, locales.Stop(), tip, false, false).Style(
				s.Background(red), s.Hover(s.Background(red.Mix(s.RGB(0, 0, 0), .1))),
				s.TextColor(s.RGB(255, 255, 255))).Disabled(busy).OnClick(stop)
		})
	})
}

func (a *app) changeRecording(action string) {
	if a.recording != nil && a.recording.agentCancel != nil {
		return
	}
	r := a.recording
	if r == nil || r.busy {
		return
	}
	r.busy = true
	pause, system, mic := r.pausedAt.IsZero(), !r.system, !r.mic
	switch action {
	case "mic":
		r.pendingAudio = "mic"
	case "system":
		r.pendingAudio = "system"
	}
	r.controlsVersion.Update(func(v uint64) uint64 { return v + 1 })
	go func() {
		ctx := context.Background()
		var err error
		switch action {
		case "pause":
			err = r.stream.Pause(ctx, pause)
		case "system":
			err = r.stream.SetSystem(ctx, system)
		case "mic":
			err = r.stream.SetMic(ctx, mic)
		}
		runOnMain(func() {
			r.busy = false
			r.pendingAudio = ""
			if err != nil {
				if action == "mic" {
					r.micDenied = mic
				}
				if action == "mic" && mic {
					a.showMicrophoneSettingsToast()
				} else {
					a.showActionToast(locales.RecordControlFailed(uitext.Error(err)))
				}
			} else {
				switch action {
				case "pause":
					if pause {
						r.pausedAt = time.Now()
					} else {
						r.removed += time.Since(r.pausedAt)
						r.pausedAt = time.Time{}
					}
				case "system":
					r.system = system
				case "mic":
					r.mic = mic
					r.micDenied = false
				}
				r.hadAudio = r.hadAudio || r.system || r.mic
			}
			r.controlsVersion.Update(func(v uint64) uint64 { return v + 1 })
			a.refreshMenu()
		})
	}()
}

func (a *app) closeRecording(r *regionRecording) {
	a.recording = nil
	r.frame.Destroy()
	r.ctrl.Destroy()
	r.stream.Close()
	if a.tray != nil {
		a.tray.SetTitle("")
		a.refreshMenu()
	}
}

func (a *app) endRecording(discard bool) {
	r := a.recording
	if r != nil && r.agentCancel != nil {
		r.agentCancel()
		return
	}
	if r != nil && r.countdown != nil {
		r.countdown.resolve(false)
		return
	}
	if r == nil || r.busy {
		return
	}
	if discard && r.elapsed() >= 3*time.Second && !time.Now().Before(r.confirmUntil) {
		r.confirmUntil = time.Now().Add(3 * time.Second)
		a.showActionToast(locales.DiscardAgain())
		r.controlsVersion.Update(func(v uint64) uint64 { return v + 1 })
		a.refreshMenu()
		return
	}
	r.busy = true
	r.controlsVersion.Update(func(v uint64) uint64 { return v + 1 })
	go func() {
		err := r.stream.Stop(context.Background())
		runOnMain(func() {
			a.closeRecording(r)
			if discard {
				os.RemoveAll(filepath.Dir(r.path))
				return
			}
			if err != nil {
				a.showActionToast(locales.RecordFinishFailed(uitext.Error(err)))
				return
			}
			a.openRecordStudio(r)
		})
	}()
}

// Sample on the UI timer so stop cannot close a native object during a poll.
func (a *app) updateRecordingStatus(r *regionRecording) {
	time.AfterFunc(time.Second, func() {
		runOnMain(func() {
			if a.recording != r {
				return
			}
			if !r.busy {
				level, err := r.stream.Level(context.Background())
				if err == nil {
					if level < 0 {
						r.interrupted = true
						a.endRecording(false)
						return
					}
					r.level = level
				}
				r.controlsVersion.Update(func(v uint64) uint64 { return v + 1 })
				a.refreshMenu()
			}
			a.updateRecordingStatus(r)
		})
	})
}

func pruneOldRecordings() {
	root := filepath.Join(os.TempDir(), "snipgo-recordings")
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "clip-") {
			continue
		}
		if info, err := entry.Info(); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
			os.RemoveAll(filepath.Join(root, entry.Name()))
		}
	}
}
