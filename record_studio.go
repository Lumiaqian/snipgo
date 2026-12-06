package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"snipgo/internal/config"
	"snipgo/internal/uitext"
	"snipgo/internal/videocap"
	"snipgo/locales"
)

type recordStudio struct {
	enter                     *tahoe.PanelEnterState
	scrubbing                 bool
	badge                     badgeState
	win                       *mygo.Window
	player                    *ui.VideoPlayer
	source, output            string
	status                    textMessage
	outputSize                int64
	start, end, duration      float64
	format, size, width, rate int
	mute, hadAudio, closed    bool
	cancel                    context.CancelFunc
	progress                  int
}

var gifWidths = []int{640, 960, 1280}
var gifRates = []int{10, 15, 24, 30}

func (a *app) openRecordStudio(r *regionRecording) {
	a.closeRecordStudio()
	s := &recordStudio{enter: &tahoe.PanelEnterState{}, source: r.path, hadAudio: r.hadAudio, width: min(max(a.cfg.RecordWidth, 0), 2), rate: min(max(a.cfg.RecordRate, 0), 3)}
	s.setOutput(r.path)
	if r.interrupted {
		s.status = locales.RecordInterrupted
	}
	var err error
	s.player, err = video.Open(s.source)
	if err != nil {
		s.status = func() string { return locales.RecordPreviewFailed(uitext.Error(err)) }
	} else {
		s.player.SetLoop(true)
		s.player.Play()
	}
	bounds := r.region.Display.Bounds
	s.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     locales.RecordWindowTitle(),
		Width:     780,
		Height:    580,
		MinWidth:  700,
		MinHeight: 520,
		X: bounds.Min.X + max(0,
			(bounds.Dx()-780)/2),
		Y: bounds.Min.Y + max(0,
			(bounds.Dy()-580)/2),
		TitleBarStyle:        mygo.TitleBarHiddenInset,
		TrafficLightPosition: &mygo.Point{X: 16, Y: 16},

		AlwaysOnTop: true,

		Content: ui.View(func(c *ui.Context) { a.paintRecordStudio(c, s) }),
	})
	a.recStudio = s
	s.win.OnClosed(func() {
		if a.recStudio == s {
			a.recStudio = nil
		}
		s.badge.Set("", nil, nil)
		s.closed = true
		if s.cancel != nil {
			s.cancel()
		}
		if s.player != nil {
			s.player.Close()
		}
		a.cfg.RecordWidth = s.width
		a.cfg.RecordRate = s.rate
		if a.userDataDir != "" {
			_ = config.Save(a.userDataDir, a.cfg)
		}
		dir := filepath.Dir(s.source)
		time.AfterFunc(24*time.Hour, func() { os.RemoveAll(dir) })
	})
	applyContentTheme(s.win, themeStateFromConfig(a.cfg))
	s.win.Focus()
}

func (a *app) closeRecordStudio() {
	if s := a.recStudio; s != nil && !s.win.IsDestroyed() {
		s.win.Close()
	}
}

func (s *recordStudio) setOutput(path string) {
	s.output, s.outputSize = path, 0
	if path != "" {
		if info, err := os.Stat(path); err == nil {
			s.outputSize = info.Size()
		}
	}
}

func (s *recordStudio) dirty() {
	s.badge.Set("", nil, nil)
	s.status = nil
	if s.format == 0 && s.start == 0 && s.end == s.duration && s.size == 0 && !s.mute {
		s.setOutput(s.source)
	} else {
		s.setOutput("")
	}
}

func (s *recordStudio) playPause() {
	if s.player == nil {
		return
	}
	if s.player.Playing() {
		s.player.Pause()
	} else {
		s.player.Play()
	}
}

func (a *app) paintRecordStudio(c *ui.Context, s *recordStudio) {
	c.Root().Background(ui.Transparent)
	withAppTheme(c, func() {
		ext := "MP4"
		if s.format == 1 {
			ext = "GIF"
		}
		tahoe.PanelEnter(c, tahoe.ContentPanel(c, s.win), s.enter).Padding(16).Gap(8).Children(func() {
			s.paintHeader(c, ext)
			s.paintStage(c)
			s.paintTrim(c)
			s.paintConfig(c)
			a.paintRecordFooter(c, s, ext)
			if c.Shortcut(0, ui.KeyEscape) || c.Shortcut(ui.Cmd, ui.KeyW) {
				s.win.Close()
			}
		})
	})
}

func (s *recordStudio) paintHeader(c *ui.Context, ext string) {
	p := tahoe.CurrentPalette(c)
	busy := s.cancel != nil
	tahoe.PanelHeader(c, iconRecord, locales.RecordWindowTitle(), func() {
		label := s.status.Text()
		if busy {
			label = locales.RecordGenerating(ext, float64(s.progress)/100)
		} else if label == "" && s.output != "" {
			label = locales.RecordReady(ext)
			if s.output == s.source && s.player != nil && s.player.Ready() {
				w, h := s.player.Size()
				label = locales.RecordReadyDimensions(ext, w, h)
			}
			if s.outputSize > 0 {
				label = locales.RecordMediaSummary(label, s.end-s.start, float64(s.outputSize)/1e6)
			}
		} else if label == "" {
			label = locales.RecordPending(ext)
		}
		if feedback := s.badge.Text(""); feedback != "" && !busy {
			tahoe.StatusBadge(c, feedback, true)
		} else if s.status != nil && !busy {
			ui.Row(c).Radius(12).Padding(4, 10).Background(ui.RGBA(240, 155, 50, .16)).Children(func() {
				ui.Text(c, label).FontSize(tahoe.TextSize(c, 11.5)).MaxLines(1).Ellipsis("…").TextColor(p.Text)
			})
		} else {
			tahoe.StatusBadge(c, label, !busy && s.output != "")
		}
	})
}

func (s *recordStudio) paintStage(c *ui.Context) {
	p := tahoe.CurrentPalette(c)
	ui.Box(c).FillWidth().Grow(1).Radius(tahoe.ConcentricRadius(tahoe.WindowRadius(s.win, panelCornerRadius), 16, 6)).Border(1, p.CardBorder).Background(stageBackground(c, p.Dark)).Padding(12).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		if s.player != nil {
			ui.Video(c, s.player).Fit(ui.Contain).Fill()
			if s.player.Ready() {
				if s.duration == 0 {
					s.duration = s.player.Duration().Seconds()
					s.end = s.duration
				}
				pos := s.player.Position().Seconds()
				if s.player.Playing() && (pos >= s.end || pos+.1 < s.start) {
					s.player.Seek(time.Duration(s.start * float64(time.Second)))
				}
				stamp := ui.Row(c).Absolute().Right(16).Bottom(16).Padding(3, 7).Radius(9).IgnoreInput(true)
				prefs := c.Preferences()
				if prefs.ReduceTransparency || prefs.HighContrast {
					tahoe.MediaGlass(c, stamp)
				} else {
					stamp.Background(ui.RGBA(0, 0, 0, .6))
				}
				stamp.Children(func() {
					ui.Text(c, locales.PlayerTime(s.player.Position().Seconds(), s.duration)).FontFeatures("tnum").FontSize(tahoe.TextSize(c, 11)).TextColor(ui.RGB(255, 255, 255))
				})
			}
			c.After(100 * time.Millisecond)
		}
		if s.player == nil || !s.player.Ready() {
			label := locales.RecordLoadingPreview()
			if s.player == nil && s.status != nil {
				label = locales.RecordPreviewUnavailable()
			}
			ui.Box(c).Absolute().Fill().AlignItems(ui.Center).Justify(ui.Center).IgnoreInput(true).Children(func() { ui.Text(c, label).FontSize(tahoe.TextSize(c, 12)).TextColor(p.TextMuted) })
		}
	})
}

func recordEditCard(c *ui.Context, row ui.Element, busy bool) ui.Element {
	card := tahoe.Card(c, row)
	if busy {
		card.Disabled(true).DimDisabled(false).IgnoreInput(true).Opacity(.55)
	}
	return card
}

func (s *recordStudio) paintTrim(c *ui.Context) {
	busy := s.cancel != nil
	recordEditCard(c, ui.Row(c).Padding(8, 12).Gap(10).AlignItems(ui.Center), busy).Children(func() {
		ic := iconPlay
		if s.player != nil && s.player.Playing() {
			ic = iconPause
		}
		play := tahoe.IconToolControl(c, ic, locales.PlayPause(), locales.PlayPauseTip(), false, busy, ui.Transparent).Size(28, 28)
		if !busy && (play.Clicked() || c.Shortcut(0, ui.KeySpace)) {
			s.playPause()
		}
		if s.duration > 0 {
			start, end := s.start, s.end
			slider := ui.RangeSlider(c.Key("trim"), &start, &end, 0, s.duration, .1).Grow(1).Label(locales.TrimRange()).Disabled(busy)
			if !busy && slider.Changed() {
				old := s.start
				s.start, s.end = start, end
				s.dirty()
				pos := s.end
				if old != s.start {
					pos = s.start
				}
				if s.player != nil {
					s.player.Pause()
					s.scrubbing = true
					s.player.Seek(time.Duration(pos * float64(time.Second)))
				}
			}
			if !busy && s.scrubbing && !slider.Pressed() && s.player != nil {
				s.scrubbing = false
				s.player.Seek(time.Duration(s.start * float64(time.Second)))
				s.player.Play()
			}
		}
		ui.Text(c, locales.TrimTimes(s.start, s.end)).FontFeatures("tnum").FontSize(tahoe.TextSize(c, 12)).NoWrap()
		tahoe.StatusBadge(c, locales.Duration(s.end-s.start), false)
		if (s.start != 0 || s.end != s.duration) && miniPillBtn(c, nil, locales.Reset(), false) && !busy {
			s.start = 0
			s.end = s.duration
			s.dirty()
		}
	})
}

func (s *recordStudio) paintConfig(c *ui.Context) {
	p := tahoe.CurrentPalette(c)
	busy := s.cancel != nil
	recordEditCard(c, ui.Row(c).Wrap().AlignItems(ui.Center).Padding(8, 12).Gap(8), busy).Children(func() {
		field := func(label, id string, selected int, labels []string) int {
			ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).FontSize(tahoe.TextSize(c, 11.5)).TextColor(p.TextMuted).NoWrap()
				if next := tahoe.Segmented(c, id, selected, labels); next >= 0 {
					selected = next
				}
			})
			return selected
		}
		width, rate, size, mute := s.width, s.rate, s.size, s.mute
		format := field(locales.Format(), "record-format", s.format, []string{"MP4", "GIF"})
		if format == 1 {
			width = field(locales.WidthPx(), "gif-width", s.width, []string{"640", "960", "1280"})
			rate = field(locales.FrameRateFPS(), "gif-rate", s.rate, []string{"10", "15", "24", "30"})
		} else {
			size = field(locales.Dimensions(), "mp4-size", s.size, []string{locales.Original(), "1080p"})
			if s.hadAudio {
				ui.Spacer(c)
				tahoe.Switch(c, "mute-export", &mute, locales.MuteExport())
			}
		}
		if !busy && (s.format != format || s.width != width || s.rate != rate || s.size != size || s.mute != mute) {
			s.format, s.width, s.rate, s.size, s.mute = format, width, rate, size, mute
			s.dirty()
		}
	})
}

func (a *app) paintRecordFooter(c *ui.Context, s *recordStudio, ext string) {
	p := tahoe.CurrentPalette(c)
	busy := s.cancel != nil
	ui.Row(c).Height(44).Gap(8).AlignItems(ui.Center).Children(func() {
		ready := s.output != "" && !busy
		label := locales.GenerateBeforeDrag()
		if ready {
			label = locales.RecordDragFormat(ext)
		}
		drag := ui.ButtonBase(c).Height(28).PaddingX(11).Gap(5).AlignItems(ui.Center).Label(label).Disabled(!ready).DimDisabled(false)
		tahoe.SecondaryChrome(c, drag, ready && drag.Hovered(), 14)
		if ready {
			drag.Cursor(ui.CursorGrab)
			if data, e := transfer.FileData(s.output); e == nil {
				drag.DragData(data)
			}
		} else {
			drag.Cursor(ui.CursorDefault).Opacity(.55)
		}
		drag.Children(func() {
			ui.Icon(c, iconDragFile).FontSize(14).TextColor(p.Text)
			ui.Text(c, label).FontSize(tahoe.TextSize(c, 12)).NoWrap()
		})
		ui.Spacer(c)
		if busy {
			ui.Progress(c, float64(s.progress)/100).Width(120).Label(locales.ExportProgress())
			if miniPillBtn(c, nil, locales.CancelExport(), false) {
				s.cancel()
			}
		} else if !ready {
			action := locales.ApplyTrim()
			if s.format == 1 {
				action = locales.GenerateGIF()
			}
			if actionPillBtn(c, iconCheck, action, locales.GenerateEnterTip(), true, false) || c.Shortcut(0, ui.KeyEnter) {
				s.export()
			}
		} else {
			saveAs := c.Shortcut(ui.Cmd|ui.Shift, ui.KeyS)
			tahoe.GlassGroup(c, 13, 6, func(add func(ui.Element) ui.Element) {
				if glassGroupBtn(c, add, iconSave, locales.Save(), locales.SaveRecordingTip()) || saveAs || c.Shortcut(ui.Cmd, ui.KeyS) {
					a.saveRecording(s, saveAs)
				}
			})
			if actionPillBtn(c, iconCheck, locales.CopyFile(), locales.CopyFileTip(), true, false) || c.Shortcut(ui.Cmd, ui.KeyC) {
				if err := mygo.Clipboard.WriteFiles(s.output); err != nil {
					s.status = func() string { return locales.CopyFailedDetail(uitext.Error(err)) }
				} else {
					s.status = nil
					s.badge.setFor(locales.CopiedFile(), s.win, nil, 2500*time.Millisecond)
				}
			}
		}
	})
}

func (s *recordStudio) export() {
	if s.end <= s.start || s.cancel != nil {
		return
	}
	ext := ".mp4"
	width := 0
	fps := 60
	if s.size == 1 {
		width = 1920
	}
	if s.format == 1 {
		ext = ".gif"
		width = gifWidths[s.width]
		fps = gifRates[s.rate]
	}
	dst := filepath.Join(filepath.Dir(s.source), "SnipGo-trimmed"+ext)
	o := exportOptions{s.source, dst, s.start, s.end, width, fps, s.format == 1, s.mute}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.progress = 0
	go func() {
		studio, err := videocap.NewStudio()
		if err == nil {
			defer studio.Close()
			err = exportMovie(ctx, studio, o, func(n int) {
				runOnMain(func() {
					if !s.closed {
						s.progress = n
						s.win.Invalidate()
					}
				})
			})
		}
		cancel()
		runOnMain(func() {
			s.cancel = nil
			if s.closed {
				return
			}
			if errors.Is(err, context.Canceled) {
				s.status = nil
			} else if err != nil {
				s.status = func() string { return locales.RecordExportFailed(uitext.Error(err)) }
			} else {
				s.setOutput(dst)
				s.status = nil
				if o.gif && s.outputSize > 10_000_000 {
					s.status = locales.LargeGIF
				}
			}
			s.win.Invalidate()
		})
	}()
}

func (a *app) saveRecording(s *recordStudio, ask bool) {
	src := s.output
	dir := a.cfg.QuickSaveDir
	name := "SnipGo-" + time.Now().Format("20060102-150405.000") + filepath.Ext(src)
	dst := filepath.Join(dir, name)
	dialog := ask || !a.cfg.QuickSave || dir == ""
	go func() {
		var err error
		if dialog {
			dst, err = mygo.Dialog.Save(mygo.SaveDialogOptions{Title: locales.SaveRecording(), DefaultPath: dst})
			if dst == "" && err == nil {
				return
			}
		} else {
			err = os.MkdirAll(dir, 0755)
		}
		if err == nil && filepath.Clean(src) != filepath.Clean(dst) {
			err = copyMovie(src, dst)
		}
		runOnMain(func() {
			if s.closed {
				return
			}
			if err != nil {
				s.status = func() string { return locales.SaveFailedDetail(uitext.Error(err)) }
			} else {
				s.status = nil
				s.badge.setFor(locales.RecordSaved(filepath.Base(dst)), s.win, nil, 2500*time.Millisecond)
			}
			s.win.Invalidate()
		})
	}()
}

func copyMovie(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".snipgo-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, in)
	err = errors.Join(err, tmp.Close())
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}
