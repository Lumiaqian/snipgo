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
	style "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"snipgo/internal/config"
	"snipgo/internal/uitext"
	"snipgo/internal/videocap"
	"snipgo/locales"
)

type recordStudio struct {
	viewChanged               ui.Signal[uint64]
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
	s := &recordStudio{source: r.path, hadAudio: r.hadAudio, width: min(max(a.cfg.RecordWidth, 0), 2), rate: min(max(a.cfg.RecordRate, 0), 3)}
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

		Content: ui.View(func() { a.paintRecordStudio(s) }),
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
	s.changed()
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

func (s *recordStudio) changed() {
	s.viewChanged.Update(func(v uint64) uint64 { return v + 1 })
}

func (s *recordStudio) extension() string {
	if s.format == 1 {
		return "GIF"
	}
	return "MP4"
}

func (a *app) paintRecordStudio(studio *recordStudio) {
	_ = ui.Current().Locale()
	withAppTheme(func() {
		handlePanelWindowShortcuts(func() {
			if studio.win != nil {
				studio.win.Close()
			}
		})
		ui.Shortcut(0, ui.KeySpace, func() {
			if studio.cancel == nil {
				studio.playPause()
			}
		})
		ui.Shortcut(0, ui.KeyEnter, func() {
			if studio.output == "" {
				studio.export()
			}
		})
		ui.Shortcut(ui.Cmd, ui.KeyS, func() { a.saveStudioOutput(studio, false) })
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyS, func() { a.saveStudioOutput(studio, true) })
		ui.Shortcut(ui.Cmd, ui.KeyC, func() { a.copyStudioOutput(studio) })
		tahoe.PanelEnter(tahoe.ContentPanel(studio.win)).Children(func() {
			tahoe.PanelHeader(iconRecord, locales.RecordWindowTitle(), nil)
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinHeight(0),
				style.Padding(0, 18, 8), style.Gap(7)).Children(func() {
				studio.paintStage()
				studio.paintTrim()
				studio.paintConfig()
				a.paintRecordFooter(studio)
			})
		})
	})
}

func (s *recordStudio) statusLabel() string {
	_ = s.viewChanged.Get()
	ext := s.extension()
	if s.cancel != nil {
		return locales.RecordGenerating(ext, float64(s.progress)/100)
	}
	if text := s.badge.Text(""); text != "" {
		return text
	}
	if s.status != nil {
		return s.status.Text()
	}
	if s.output == "" {
		return locales.RecordPending(ext)
	}
	label := locales.RecordReady(ext)
	if s.output == s.source && s.player != nil && s.player.Ready() {
		w, h := s.player.Size()
		label = locales.RecordReadyDimensions(ext, w, h)
	}
	if s.outputSize > 0 {
		label = locales.RecordMediaSummary(label, s.end-s.start, float64(s.outputSize)/1e6)
	}
	return label
}

func (s *recordStudio) paintStage() {
	ready := func() bool { return s.player != nil && s.player.Ready() }
	if s.player != nil {
		ui.Watch(s.player.Duration, func(duration, _ time.Duration) {
			if s.duration == 0 && duration > 0 {
				s.duration = duration.Seconds()
				s.end = s.duration
				s.changed()
			}
		})
		ui.Watch(func() bool {
			_ = s.viewChanged.Get()
			pos := s.player.Position().Seconds()
			playing := s.player.Playing()
			return s.duration > 0 && playing && (pos >= s.end || pos+.1 < s.start)
		}, func(outside, _ bool) {
			if outside {
				s.player.Seek(time.Duration(s.start * float64(time.Second)))
			}
		})
	}
	tahoe.Card(ui.Box()).Style(style.Width(style.Fill), style.Grow(1), style.Basis(0), style.MinHeight(0),
		style.Overflow(style.Clip), style.Padding(8), style.Align(style.Center), style.Justify(style.Center),
		style.Background(style.LightDark(style.RGB(236, 240, 247), style.RGB(19, 22, 29)))).Children(func() {
		if s.player != nil {
			ui.Video(s.player).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(style.Fill))
		}
		ui.Show(ready, func() {
			tahoe.MediaGlass(ui.Row().Style(style.Position(style.Absolute), style.Right(12), style.Bottom(10),
				style.Padding(3, 7), style.Radius(9))).IgnoreInput(true).Children(func() {
				ui.Text(func() string {
					_ = s.viewChanged.Get()
					return locales.PlayerTime(s.player.Position().Seconds(), s.duration)
				}).Style(style.FontFeatures("tnum"), style.FontSize(textSize(11)), style.TextColor(style.RGB(255, 255, 255)))
			})
		}, func() {
			label := locales.RecordLoadingPreview()
			if s.player == nil && s.status != nil {
				label = locales.RecordPreviewUnavailable()
			}
			ui.Text(label).Style(style.FontSize(textSize(12)), style.TextColor(style.Palette.TextMuted))
		})
		tahoe.MediaGlass(ui.Row().Style(style.Position(style.Absolute), style.Left(12), style.Top(10),
			style.MaxWidth(style.Percent(92)), style.Padding(4, 8), style.Radius(9))).Children(func() {
			ui.Text(s.statusLabel).TooltipTruncated().Style(style.FontSize(textSize(11)), style.MinWidth(0),
				style.TextColor(style.RGB(255, 255, 255)), style.SingleLine(true), style.Ellipsis("…"))
		})
	})
}

func (s *recordStudio) editDisabled() bool { _ = s.viewChanged.Get(); return s.cancel != nil }

func (s *recordStudio) paintTrim() {
	trimmed := func() bool { _ = s.viewChanged.Get(); return s.start != 0 || s.end != s.duration }
	tahoe.Card(ui.Row()).Style(style.Padding(6, 10), style.Gap(6), style.Align(style.Center), style.Wrap(true), style.Shrink(0)).
		Disabled(s.editDisabled).Children(func() {
		playing := func() bool { return s.player != nil && s.player.Playing() }
		ui.DynamicOn(playing, func(playing bool) {
			glyph := iconPlay
			if playing {
				glyph = iconPause
			}
			tahoe.IconToolControl(glyph, locales.PlayPause(), locales.PlayPauseTip(), false, false, style.Transparent).OnClick(s.playPause)
		})
		ui.DynamicOn(func() float64 { _ = s.viewChanged.Get(); return s.duration }, func(duration float64) {
			if duration <= 0 {
				return
			}
			start, end := ui.NewSignal(s.start), ui.NewSignal(s.end)
			ui.Watch(func() [2]float64 { _ = s.viewChanged.Get(); return [2]float64{s.start, s.end} }, func(span, _ [2]float64) {
				start.Set(span[0])
				end.Set(span[1])
			})
			ui.RangeSlider(start, end, 0, duration, .1).Key("trim").Label(locales.TrimRange()).
				Style(style.Grow(1), style.MinWidth(100)).OnChange(func() {
				old := s.start
				s.start, s.end = start.Peek(), end.Peek()
				s.dirty()
				if s.player != nil {
					pos := s.end
					if old != s.start {
						pos = s.start
					}
					s.player.Seek(time.Duration(pos * float64(time.Second)))
				}
			}).OnPress(func(pressed bool) {
				if s.player == nil {
					return
				}
				if pressed {
					s.scrubbing = true
					s.player.Pause()
				} else if s.scrubbing {
					s.scrubbing = false
					s.player.Seek(time.Duration(s.start * float64(time.Second)))
					s.player.Play()
				}
			})
		})
		ui.Text(func() string {
			_ = s.viewChanged.Get()
			return locales.TrimTimes(s.start, s.end)
		}).Style(style.FontFeatures("tnum"), style.FontSize(textSize(11.5)), style.NoWrap(true))
		ui.DynamicOn(func() float64 { _ = s.viewChanged.Get(); return s.end - s.start }, func(duration float64) {
			tahoe.StatusBadge(locales.Duration(duration), false)
		})
		ui.Show(trimmed, func() {
			miniPillBtn(nil, locales.Reset(), false).OnClick(func() { s.start, s.end = 0, s.duration; s.dirty() })
		})
	})
}

func (s *recordStudio) paintConfig() {
	field := func(key, label string, value *int, names []string) {
		selected := ui.NewSignal(*value)
		ui.Column().Style(style.Grow(1), style.MinWidth(108), style.Gap(3)).Children(func() {
			ui.Text(label).Style(style.FontSize(textSize(11.5)), style.TextColor(style.Palette.TextMuted))
			tahoe.SegmentedControl(selected, tahoe.SegmentedOptions{Key: key, Label: label, Labels: names, FillWidth: true, Compact: true}).
				OnChange(func() { *value = selected.Peek(); s.dirty() })
		})
	}
	tahoe.Card(ui.Row()).Style(style.Wrap(true), style.Align(style.Center), style.Padding(6, 10), style.Gap(8), style.Shrink(0)).
		Disabled(s.editDisabled).Children(func() {
		field("record-format", locales.Format(), &s.format, []string{"MP4", "GIF"})
		ui.Show(func() bool { _ = s.viewChanged.Get(); return s.format == 1 }, func() {
			field("gif-width", locales.WidthPx(), &s.width, []string{"640", "960", "1280"})
			field("gif-rate", locales.FrameRateFPS(), &s.rate, []string{"10", "15", "24", "30"})
		}, func() {
			field("mp4-size", locales.Dimensions(), &s.size, []string{locales.Original(), "1080p"})
			if s.hadAudio {
				mute := ui.NewSignal(s.mute)
				tahoe.Switch("mute-export", mute, locales.MuteExport()).Style(style.Width(textSize(128))).
					OnChange(func() { s.mute = mute.Peek(); s.dirty() })
			}
		})
	})
}

func (a *app) paintRecordFooter(s *recordStudio) {
	ui.Row().Style(style.Gap(7), style.Align(style.Center), style.Justify(style.SpaceBetween),
		style.Wrap(true), style.Shrink(0)).Children(func() {
		dragLabel := func() string {
			_ = s.viewChanged.Get()
			if s.output == "" || s.cancel != nil {
				return locales.GenerateBeforeDrag()
			}
			return locales.RecordDragFormat(s.extension())
		}
		ui.DynamicOn(dragLabel, func(label string) {
			ready := s.output != "" && s.cancel == nil
			actionPillBtn(iconDragFile, label, label, false, true).Disabled(!ready).
				Style(style.Cursor(style.CursorGrab)).DragDataFrom(func() transfer.Data {
				data, _ := transfer.FileData(s.output)
				return data
			})
		})
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			mode := func() int {
				_ = s.viewChanged.Get()
				if s.cancel != nil {
					return 0
				}
				if s.output != "" {
					return 1
				}
				return 2 + s.format
			}
			ui.DynamicOn(mode, func(mode int) {
				switch mode {
				case 0:
					ui.ProgressBar(func() float64 { _ = s.viewChanged.Get(); return float64(s.progress) / 100 }).
						Style(style.Width(100)).Label(locales.ExportProgress())
					miniPillBtn(nil, locales.CancelExport(), false).OnClick(func() {
						if s.cancel != nil {
							s.cancel()
						}
					})
				case 1:
					actionPillBtn(iconSave, locales.Save(), locales.SaveRecordingTip(), false, true).OnClick(func() { a.saveStudioOutput(s, false) })
					actionPillBtn(iconCheck, locales.CopyFile(), locales.CopyFileTip(), true, false).OnClick(func() { a.copyStudioOutput(s) })
				default:
					label := locales.ApplyTrim()
					if s.format == 1 {
						label = locales.GenerateGIF()
					}
					actionPillBtn(iconCheck, label, locales.GenerateEnterTip(), true, false).OnClick(s.export)
				}
			})
		})
	})
}

func (a *app) saveStudioOutput(s *recordStudio, ask bool) {
	if s.output != "" && s.cancel == nil {
		a.saveRecording(s, ask)
	}
}

func (a *app) copyStudioOutput(s *recordStudio) {
	if s.output == "" || s.cancel != nil {
		return
	}
	if err := mygo.Clipboard.WriteFiles(s.output); err != nil {
		s.status = func() string { return locales.CopyFailedDetail(uitext.Error(err)) }
	} else {
		s.status = nil
		s.badge.setFor(locales.CopiedFile(), s.win, nil, 2500*time.Millisecond)
	}
	s.changed()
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
	s.changed()
	go func() {
		studio, err := videocap.NewStudio()
		if err == nil {
			defer studio.Close()
			err = exportMovie(ctx, studio, o, func(n int) {
				runOnMain(func() {
					if !s.closed {
						s.progress = n
						s.changed()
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
			s.changed()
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
			s.changed()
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
