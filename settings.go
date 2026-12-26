package main

import (
	"context"
	"log"
	"slices"
	"strings"

	"github.com/Lumiaqian/mygo-ui-sdk/behaviors"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/config"
	"snipgo/locales"
)

const (
	settingsWinW = 560
	settingsWinH = 570
	settingsMinW = 390
	settingsMinH = 460
)

type settingsWindow struct {
	win           *mygo.Window
	draft         config.Settings
	tab           int
	saved         string
	badge         badgeState
	saveFailed    bool // 最近一次写入 settings.json 失败
	recordingID   string
	recordingErr  textMessage
	settings      *ui.Signal[config.Settings]
	updateStatus  ui.Signal[uint64]
	recorder      ui.Signal[string]
	heldMods      ui.Signal[ui.Modifiers]
	recorderError ui.Signal[string]
	cli           cliInstallation
	cliStatus     ui.Signal[cliStatus]
	cancelCLIPath context.CancelFunc
}

type shortcutItemDef struct {
	id    string
	label func() string
	ptr   func(*config.Settings) *string
}

var shortcutDefs = []shortcutItemDef{
	{id: "snip", label: locales.RegionCapture, ptr: func(s *config.Settings) *string { return &s.SnipShortcut }},
	{id: "ocr", label: locales.ScreenshotOCR, ptr: func(s *config.Settings) *string { return &s.OCRShortcut }},
	{id: "freeze", label: locales.FreezeRulerShortcut, ptr: func(s *config.Settings) *string { return &s.FreezeShortcut }},
	{id: "delay", label: locales.DelayedCapture, ptr: func(s *config.Settings) *string { return &s.DelayShortcut }},
	{id: "colorpicker", label: locales.ScreenColorPicker, ptr: func(s *config.Settings) *string { return &s.ColorPickerShortcut }},
	{id: "pin", label: locales.PinFromClipboard, ptr: func(s *config.Settings) *string { return &s.PinShortcut }},
	{id: "history", label: locales.HistoryShortTitle, ptr: func(s *config.Settings) *string { return &s.HistoryShortcut }},
}

func (a *app) openSettingsWindow() {
	if a.setWin != nil && a.setWin.win != nil && !a.setWin.win.IsDestroyed() {
		if mygo.App.IsReady() {
			mygo.App.Focus()
		}
		a.setWin.win.Focus()
		return
	}
	sw := &settingsWindow{
		draft: a.cfg,
		cli:   currentCLIInstallation(),
	}
	if sw.cli.installed() {
		sw.cliStatus.Set(cliCheckingPATH)
	}
	a.setWin = sw
	pos := a.placeCenteredPanel(settingsWinW, settingsWinH)
	sw.win = mygo.NewWindow(mygo.WindowOptions{
		Title:                locales.SettingsWindowTitle(),
		Width:                settingsWinW,
		Height:               settingsWinH,
		X:                    pos.X,
		Y:                    pos.Y,
		TitleBarStyle:        mygo.TitleBarHiddenInset,
		TrafficLightPosition: &mygo.Point{X: 16, Y: 16},

		AlwaysOnTop: true,
		MinWidth:    settingsMinW,
		MinHeight:   settingsMinH,

		Content: ui.View(func() {
			a.paintSettingsView(sw)
		}),
	})
	sw.win.OnClosed(func() {
		if sw.cancelCLIPath != nil {
			sw.cancelCLIPath()
		}
		wasRecording := sw.recordingID != ""
		sw.recordingID = ""
		if a.setWin == sw {
			a.setWin = nil
			a.applyThemeLive(a.cfg)
		}
		if wasRecording {
			a.registerAllShortcuts()
		}
	})
	applyContentTheme(sw.win, themeStateFromConfig(a.cfg))
	if mygo.App.IsReady() {
		mygo.App.Focus()
	}
	sw.win.Focus()
}

func (a *app) closeSettingsWindow() {
	if a.setWin != nil {
		old := a.setWin
		a.setWin = nil
		wasRecording := old.recordingID != ""
		old.recordingID = ""
		if old.win != nil && !old.win.IsDestroyed() {
			old.win.Close()
		}
		if wasRecording {
			a.registerAllShortcuts()
		}
		a.applyThemeLive(a.cfg)
	}
}

func (a *app) startShortcutRecording(sw *settingsWindow, id string) {
	sw.recordingID = id
	sw.recorder.Set(id)
	sw.heldMods.Set(0)
	sw.setShortcutError(nil)
	if mygo.App.IsReady() {
		mygo.GlobalShortcut.UnregisterAll()
		mygo.App.Focus()
	}
	if sw.win != nil && !sw.win.IsDestroyed() {
		sw.win.Focus()
	}
}

func (a *app) stopShortcutRecording(sw *settingsWindow, restoreHotkeys bool) {
	sw.recordingID = ""
	sw.recorder.Set("")
	sw.heldMods.Set(0)
	if restoreHotkeys {
		a.registerAllShortcuts()
	}
}

func (a *app) applyAndSaveSettings(next config.Settings) {
	next.Normalize(a.picturesDir)
	if next.OpenAtLogin != a.cfg.OpenAtLogin && mygo.App.IsReady() {
		_ = mygo.App.SetOpenAtLogin(next.OpenAtLogin)
	}
	clipsChanged := next.RecordClipboard != a.cfg.RecordClipboard || next.ClipboardDays != a.cfg.ClipboardDays || next.ClipboardExclusions != a.cfg.ClipboardExclusions
	ipcChanged := next.AllowAgentIPC != a.cfg.AllowAgentIPC
	prevAuto := a.cfg.AutoCheckUpdates
	prevPre := a.cfg.IncludePrereleases
	a.cfg = next
	a.syncCaptureDiagnostics()
	if sw := a.setWin; sw != nil {
		sw.draft = next
		sw.draftChanged()
	}
	if clipsChanged {
		a.syncClipboard()
	}
	if ipcChanged {
		a.syncAgentServer()
	}
	a.applyThemeLive(a.cfg)
	a.syncSessionColorFormat()
	if a.userDataDir != "" {
		saveErr := config.Save(a.userDataDir, a.cfg)
		if saveErr != nil {
			log.Printf("save settings: %v", saveErr)
		}
		// 记录保存结果，setSavedBadge 据此把随后的“✓ 已保存”改为失败提示。
		if a.setWin != nil {
			a.setWin.saveFailed = saveErr != nil
		}
	}
	a.registerAllShortcuts()
	a.refreshMenu()
	if a.upd != nil && (prevAuto != a.cfg.AutoCheckUpdates || prevPre != a.cfg.IncludePrereleases) {
		a.restartUpdateScheduler()
	}
}

// historyEnabled 报告是否保存最近截图历史（默认开启，设置里可关闭）。
func (a *app) historyEnabled() bool { return !a.cfg.DisableHistory }

// savedBadgeText 在最近一次保存失败时，把“✓ …”成功文案换成失败提示，避免误导用户。
func savedBadgeText(msg string, saveFailed bool) string {
	if saveFailed && strings.HasPrefix(msg, "✓") {
		return locales.SettingsSaveFailed()
	}
	return msg
}

func (sw *settingsWindow) setSavedBadge(msg string) {
	msg = savedBadgeText(msg, sw.saveFailed)
	var fallback *string
	if sw.win == nil {
		fallback = &sw.saved
	}
	sw.badge.Set(msg, sw.win, fallback)
}

func (sw *settingsWindow) draftChanged() {
	if sw.settings != nil {
		sw.settings.Set(sw.draft)
	}
}

func (a *app) commitSettings(sw *settingsWindow, badge string) {
	a.applyAndSaveSettings(sw.draft)
	sw.draftChanged()
	sw.setSavedBadge(badge)
}

func (a *app) paintSettingsView(sw *settingsWindow) {
	// SDK labels are resolved when the component is mounted.
	_ = ui.Current().Locale()
	if sw.settings == nil {
		sw.settings = ui.NewSignal(sw.draft)
	}
	tab := ui.NewSignal(sw.tab)
	withAppTheme(func() {
		ui.Show(func() bool { return sw.recorder.Get() == "" }, func() {
			handlePanelWindowShortcuts(a.closeSettingsWindow)
		})
		tahoe.PanelEnter(tahoe.ContentPanel(sw.win)).Children(func() {
			tahoe.PanelHeader(iconSettings, locales.SettingsWindowTitle(), func() {
				ui.DynamicOn(func() string { return sw.badge.Text(sw.saved) }, func(txt string) {
					tahoe.StatusBadge(txt, txt != locales.ShortcutConflict() && txt != locales.SettingsSaveFailed())
				})
			})
			ui.Column().Style(s.Padding(0, 18, 12), s.Shrink(0)).Children(func() {
				tahoe.SegmentedControl(tab, tahoe.SegmentedOptions{
					Key: "settings-tabs", Label: locales.SettingsWindowTitle(),
					Labels: []string{locales.Appearance(), locales.Shortcuts(), locales.General()}, FillWidth: true,
				}).OnChange(func() {
					sw.tab = tab.Peek()
					if sw.tab == 2 {
						sw.checkCLIPath()
					}
					if sw.recordingID != "" {
						a.stopShortcutRecording(sw, true)
					}
				})
			})
			ui.DynamicOn(tab.Get, func(index int) {
				tahoe.ScrollBody(func() {
					switch index {
					case 0:
						a.paintSettingsAppearanceTab(sw)
					case 1:
						a.paintSettingsShortcutTab(sw)
					case 2:
						a.paintSettingsGeneralTab(sw)
					}
				})
			})
			ui.Row().Style(s.Padding(10, 18), s.Gap(8), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Shrink(0)).Children(func() {
				actionPillBtn(iconUndo, locales.RestoreDefaults(), locales.RestoreDefaultsTip(), false, true).OnClick(func() {
					a.stopShortcutRecording(sw, false)
					sw.setShortcutError(nil)
					sw.draft = config.Default(a.picturesDir)
					a.commitSettings(sw, locales.RestoredDefaults())
				})
				actionPillBtn(iconCheck, locales.Done(), locales.SaveCloseSettingsTip(), true, false).OnClick(func() {
					a.applyAndSaveSettings(sw.draft)
					a.closeSettingsWindow()
				})
			})
		})
	})
}

func segmentedSettingsRow(key, label string, selected *ui.Signal[int], labels []string, changed func()) {
	c := ui.Current()
	font := textSize(12.5)
	insets := func() s.Edges {
		const pad = 9
		size := font()
		line := c.ShapeText(label, s.Of(s.FontSize(size), s.FontWeight(500)), 0)
		extra := min(pad, max(0, (line.Height-size)/2))
		return s.Pad(pad-extra, 0, pad+extra)
	}
	ui.Column().Style(s.Padding(insets), s.Gap(8)).Children(func() {
		ui.Text(label).Style(s.FontSize(font), s.FontWeight(500))
		tahoe.SegmentedControl(selected, tahoe.SegmentedOptions{
			Key: key, Label: label, Labels: labels, FillWidth: true,
		}).OnChange(changed)
	})
}

func settingSelection[T comparable](current func() T, values []T, fallback int) *ui.Signal[int] {
	index := func() int {
		if i := slices.Index(values, current()); i >= 0 {
			return i
		}
		return fallback
	}
	selected := ui.NewSignal(ui.Untrack(index))
	ui.Watch(index, func(value, _ int) { selected.Set(value) })
	return selected
}

func (a *app) paintSettingsAppearanceTab(sw *settingsWindow) {
	appearanceModes := []string{"system", "light", "dark"}
	glassModes := []string{"clear", "regular", "frosted"}
	appearance := settingSelection(func() string { return sw.settings.Get().ThemeAppearance }, appearanceModes, 0)
	glass := settingSelection(func() string { return sw.settings.Get().GlassLevel }, glassModes, 1)

	tahoe.SettingsSection("",
		func() {
			segmentedSettingsRow("appearance-mode", locales.AppearanceMode(), appearance,
				[]string{locales.FollowSystem(), locales.LightAppearance(), locales.DarkAppearance()}, func() {
					sw.draft.ThemeAppearance = appearanceModes[appearance.Peek()]
					a.commitSettings(sw, locales.AppliedLive())
				})
		}, func() {
			segmentedSettingsRow("glass-level", locales.LiquidGlass(), glass,
				[]string{locales.GlassClear(), locales.Standard(), locales.GlassFrosted()}, func() {
					sw.draft.GlassLevel = glassModes[glass.Peek()]
					a.commitSettings(sw, locales.AppliedLive())
				})
		}, func() { a.accentSetting(sw) })
	tahoe.SettingsSection(locales.AppearancePreview(), paintAppearancePreview)
}

func (a *app) accentSetting(sw *settingsWindow) {
	c := ui.Current()
	tahoe.FormRow(tahoe.FormRowOptions{Label: locales.AccentColor(), Control: func() {
		group := behaviors.RadioGroup(behaviors.RadioGroupOptions{Label: locales.AccentColor()})
		group.Root.Style(s.Gap(4), s.Align(s.Center), s.Justify(s.End), s.Wrap(true), s.MinWidth(0)).Children(func() {
			for _, opt := range accentOptions {
				name := accentName(opt)
				if opt.ID == "system" {
					name = locales.Automatic()
				}
				active := func() bool {
					id := sw.settings.Get().AccentColor
					return opt.ID == id || id == "" && opt.ID == "system"
				}
				item := group.Item(name, active, behaviors.RadioItemOptions{Tooltip: name}).Key(opt.ID).
					Style(s.Height(25), s.Align(s.Center), s.Justify(s.Center), s.Radius(99), s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Checked(s.BorderWidth(1.5), s.BorderColor(s.Palette.Accent))).
					OnClick(func() {
						sw.draft.AccentColor = opt.ID
						a.commitSettings(sw, locales.AppliedLive())
					})
				item.Children(func() {
					if opt.ID == "system" {
						item.Style(s.Padding(0, 7))
						ui.Text(name).Style(s.FontSize(textSize(11.5)), s.NoWrap(true))
						return
					}
					item.Style(s.Width(25))
					ui.Box().AccessHidden(true).Style(s.Width(17), s.Height(17), s.Radius(9),
						s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, .42)),
						s.Background(func() s.Color {
							return accentColorFor(opt.ID, c.Theme().Dark)
						}))
				})
			}
		})
	}})
}

func paintAppearancePreview() {
	ui.Column().Style(s.Padding(8, 0), s.Gap(8)).Children(func() {
		ui.Text(locales.AppearancePreviewDetail()).Style(s.FontSize(textSize(11.5)), s.TextColor(s.Palette.TextMuted))
		ui.Box().Style(s.Width(s.Fill), s.MinHeight(textSize(79)), s.Radius(14), s.Overflow(s.Clip),
			s.Padding(9), s.Align(s.Center), s.Justify(s.Center)).
			Style(ui.GradientFill(ui.LinearGradient{From: s.RGB(41, 63, 119), To: s.RGB(167, 107, 122), Angle: 25})).
			Children(func() {
				tahoe.GlassPanel(ui.Row()).Style(s.Width(s.Auto), s.Height(s.Auto), s.AlignSelf(s.Center),
					s.Padding(6), s.Gap(6), s.Wrap(true), s.Justify(s.Center)).
					IgnoreInput(true).AccessHidden(true).Children(func() {
					for _, chip := range []struct {
						icon *ui.SVG
						name string
					}{{iconOCR, locales.Ocr()}, {iconPin, locales.Pin()}, {iconCheck, locales.Copy()}} {
						pill := ui.Row().Style(s.Padding(5, 8), s.Gap(4), s.Align(s.Center))
						if chip.icon == iconCheck {
							tahoe.PrimaryChrome(pill, 99).Style(s.TextColor(s.RGB(255, 255, 255)))
						} else {
							tahoe.SecondaryChrome(pill, 99)
						}
						pill.Children(func() {
							ui.Icon(chip.icon).Style(s.FontSize(textSize(12)))
							ui.Text(chip.name).Style(s.FontSize(textSize(11.5)), s.FontWeight(500))
						})
					}
				})
			})
	})
}

func (a *app) paintSettingsShortcutTab(sw *settingsWindow) {
	defCfg := config.Default(a.picturesDir)
	rows := make([]func(), 0, len(shortcutDefs))
	for _, def := range shortcutDefs {
		rows = append(rows, func() { a.shortcutRecorderRow(sw, def, defCfg) })
	}
	tahoe.SettingsSection("", rows...)
	ui.Show(func() bool { return sw.recorderError.Get() != "" }, func() {
		ui.Text(&sw.recorderError).Role(ui.RoleAlert).Style(s.Padding(6, 8), s.FontSize(textSize(11.5)),
			s.Radius(8), s.Background(s.RGBA(235, 68, 60, .14)), s.TextColor(s.Palette.Danger))
	})
	ui.Text(locales.ShortcutInstructions()).Style(s.FontSize(textSize(11)), s.TextColor(s.Palette.TextMuted))
}

func (a *app) settingsSwitch(sw *settingsWindow, key, label, description string, read func(config.Settings) bool, apply func(bool)) {
	current := func() bool { return read(sw.settings.Get()) }
	on := ui.NewSignal(ui.Untrack(current))
	ui.Watch(current, func(next, _ bool) { on.Set(next) })
	tahoe.Switch(key, on, label).Style(s.Padding(7, 0), s.Width(s.Fill)).OnChange(func() {
		apply(on.Peek())
		a.commitSettings(sw, locales.SettingsSaved())
	})
	if description != "" {
		ui.Text(description).Style(s.Padding(0, 0, 7), s.FontSize(textSize(11.5)), s.TextColor(s.Palette.TextMuted))
	}
}

func (a *app) paintSettingsGeneralTab(sw *settingsWindow) {
	toggle := func(key, label, description string, field func(*config.Settings) *bool) func() {
		return func() {
			a.settingsSwitch(sw, key, label, description, func(cfg config.Settings) bool { return *field(&cfg) },
				func(value bool) { *field(&sw.draft) = value })
		}
	}
	tahoe.SettingsSection("",
		func() {
			tahoe.FormRow(tahoe.FormRowOptions{Label: locales.Language(), Control: func() {
				chosen := ""
				if mygo.App.IsReady() {
					chosen = mygo.App.ChosenLocale()
				}
				paintLanguageSetting(chosen, func(tag string) {
					if mygo.App.IsReady() {
						a.deferUI(func() { mygo.App.SetLocale(tag) })
					}
				})
			}})
		},
		toggle("open-at-login", locales.OpenAtLogin(), "", func(cfg *config.Settings) *bool { return &cfg.OpenAtLogin }),
	)
	tahoe.SettingsSection(locales.SaveAndHistory(),
		toggle("quick-save", locales.QuickSaveSwitch(), "", func(cfg *config.Settings) *bool { return &cfg.QuickSave }),
		func() { a.quickSaveDirectory(sw) },
		toggle("copy-on-save", locales.CopyOnSaveSwitch(), "", func(cfg *config.Settings) *bool { return &cfg.CopyOnSave }),
		func() {
			a.settingsSwitch(sw, "save-history", locales.SaveHistorySwitch(), "", func(cfg config.Settings) bool {
				return !cfg.DisableHistory
			}, func(on bool) { sw.draft.DisableHistory = !on })
		},
	)
	tahoe.SettingsSection(locales.ClipTitle(),
		func() {
			miniPillBtn(iconClipboard, locales.ClipViewHistory(), false).OnClick(func() { a.openHistoryWindow(historyClipboard) })
		},
		toggle("clipboard-record", locales.ClipEnable(), locales.ClipDetails(), func(cfg *config.Settings) *bool { return &cfg.RecordClipboard }),
		func() {
			days := []int{1, 7, 30}
			selection := settingSelection(func() int { return sw.settings.Get().ClipboardDays }, days, 1)
			segmentedSettingsRow("clipboard-days", locales.ClipKeep(), selection, []string{locales.ClipDays(1), locales.ClipDays(7), locales.ClipDays(30)}, func() {
				sw.draft.ClipboardDays = days[selection.Peek()]
				a.commitSettings(sw, locales.SettingsSaved())
			})
		},
		func() {
			excluded := ui.NewSignal(sw.draft.ClipboardExclusions)
			ui.Watch(func() string { return sw.settings.Get().ClipboardExclusions }, func(v, _ string) { excluded.Set(v) })
			save := func() { sw.draft.ClipboardExclusions = excluded.Peek(); a.commitSettings(sw, locales.SettingsSaved()) }
			ui.Text(locales.ClipExclude()).Style(s.FontSize(textSize(12)))
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(6, 0)).Children(func() {
				tahoe.TextInput(excluded).Placeholder("Safari, com.apple.Terminal").OnSubmit(save).Label(locales.ClipExclude()).Style(s.Grow(1), s.MinWidth(0))
				miniPillBtn(nil, locales.Save(), false).OnClick(save)
			})
		},
	)
	tahoe.SettingsSection(locales.CaptureAndRecording(),
		toggle("keep-startup-frame", locales.KeepStartupFrame(), locales.KeepStartupFrameHint(), func(cfg *config.Settings) *bool { return &cfg.KeepStartupFrame }),
		toggle("record-countdown", locales.RecordCountdownSwitch(), "", func(cfg *config.Settings) *bool { return &cfg.RecordCountdown }),
		func() {
			values := []int{3, 5, 10}
			choice := settingSelection(func() int { return sw.settings.Get().DelaySeconds }, values, 0)
			segmentedSettingsRow("delay-countdown", locales.DelayCountdown(), choice,
				[]string{locales.Seconds(3), locales.Seconds(5), locales.Seconds(10)}, func() {
					sw.draft.DelaySeconds = values[choice.Peek()]
					a.commitSettings(sw, locales.SettingsSaved())
				})
		},
		func() {
			values := []string{"hex", "rgb", "oklch", "tailwind"}
			choice := settingSelection(func() string { return sw.settings.Get().ColorFormat }, values, 0)
			segmentedSettingsRow("color-format", locales.DefaultColorFormat(), choice,
				[]string{"HEX", "RGB", "OKLCH", "Tailwind"}, func() {
					sw.draft.ColorFormat = values[choice.Peek()]
					a.commitSettings(sw, locales.SettingsSaved())
				})
		},
		toggle("capture-diagnostics", locales.CaptureDiagnostics(), locales.CaptureDiagnosticsHint(), func(cfg *config.Settings) *bool { return &cfg.CaptureDiagnostics }),
		func() {
			miniPillBtn(nil, locales.OpenCaptureDiagnosticsFolder(), false).OnClick(func() {
				if a.userDataDir != "" {
					_ = mygo.Shell.OpenPath(a.userDataDir)
				}
			})
		},
	)
	tahoe.SettingsSection(locales.CommandLineAndAgent(),
		toggle("agent-ipc", locales.AgentConsentSwitch(), locales.AgentConsentDetail(), func(cfg *config.Settings) *bool { return &cfg.AllowAgentIPC }),
		toggle("clipboard-agent", locales.ClipAgent(), locales.ClipAgentDetail(), func(cfg *config.Settings) *bool { return &cfg.AllowAgentClipboard }),
		func() {
			paintCommandLineSetting(sw.cliStatus.Get, func() {
				sw.installCLI()
				sw.checkCLIPath()
			})
		},
	)
	tahoe.SettingsSection(locales.SoftwareUpdates(),
		func() { a.updateVersionSetting(sw) },
		toggle("auto-update", locales.AutoCheckUpdatesSwitch(), "", func(cfg *config.Settings) *bool { return &cfg.AutoCheckUpdates }),
		toggle("prereleases", locales.PrereleaseUpdatesSwitch(), "", func(cfg *config.Settings) *bool { return &cfg.IncludePrereleases }),
		func() {
			ui.DynamicOn(func() string { return sw.settings.Get().SkippedVersion }, func(skipped string) {
				if skipped != "" {
					tahoe.FormRow(tahoe.FormRowOptions{Label: locales.SkippedVersion(formatVersion(skipped)), Control: func() {
						miniPillBtn(nil, locales.ClearSkipped(), false).OnClick(func() {
							sw.draft.SkippedVersion = ""
							a.commitSettings(sw, locales.ClearedSkipped())
						})
					}})
				}
			})
		},
	)
}

func (a *app) quickSaveDirectory(sw *settingsWindow) {
	ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Padding(5, 0)).Children(func() {
		ui.Icon(iconFolder).AccessHidden(true).Style(s.FontSize(textSize(14)), s.TextColor(s.Palette.TextMuted))
		ui.Text(func() string { return sw.settings.Get().QuickSaveDir }).Style(s.FontSize(textSize(11.5)),
			s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Grow(1), s.TextColor(s.Palette.TextMuted))
		miniPillBtn(nil, locales.ChangeDirectory(), false).OnClick(func() {
			curDir := sw.draft.QuickSaveDir
			go func() {
				dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Title: locales.ChooseQuickSaveDirectory(), DefaultPath: curDir, Directory: true, CreateDirectories: true,
				})
				if err == nil && len(dirs) > 0 && dirs[0] != "" {
					mygo.RunOnMain(func() {
						if a.setWin == sw {
							sw.draft.QuickSaveDir = dirs[0]
							a.commitSettings(sw, locales.DirectoryUpdated())
						}
					})
				}
			}()
		})
	})
}

func (a *app) updateVersionSetting(sw *settingsWindow) {
	tahoe.FormRow(tahoe.FormRowOptions{
		Label: locales.CurrentVersion(formatVersion(currentAppVersion())),
		Control: func() {
			miniPillBtn(iconUpdate, locales.CheckForUpdates(), false).OnClick(func() { a.checkForUpdates(true) })
		},
	})
	ui.Dynamic(func() {
		sw.updateStatus.Get()
		cfg := sw.settings.Get()
		if a.upd != nil && a.upd.stagedVersion != "" {
			tahoe.StatusBadge(locales.UpdateRestartAvailable(formatVersion(a.upd.stagedVersion)), true)
		} else if rel := a.availableUpdate(); rel != nil {
			tahoe.StatusBadge(locales.UpdateNewVersion(formatVersion(rel.Version)), false)
		} else if a.upd != nil && a.upd.state == updUpToDate {
			tahoe.StatusBadge(locales.UpToDate(), true)
		} else if cfg.AutoCheckUpdates {
			tahoe.StatusBadge(locales.AutoCheck(), false)
		}
	})
}

func paintCommandLineSetting(status func() cliStatus, install func()) {
	tahoe.FormRow(tahoe.FormRowOptions{Label: locales.CommandLine(), Description: "~/.local/bin/snipgo", Control: func() {
		ui.DynamicOn(func() bool { return status() != cliNotInstalled }, func(installed bool) {
			if installed {
				miniPillBtn(nil, locales.CliInstalled(), false).Key("cli-install").Disabled(true)
				return
			}
			miniPillBtn(nil, locales.InstallCLI(), false).Key("cli-install").OnClick(install)
		})
	}})
	ui.Text(func() string {
		switch status() {
		case cliNotInstalled:
			return locales.CliNotInstalled()
		case cliCheckingPATH:
			return locales.CliPathChecking()
		case cliOnPATH:
			return locales.CliPathAvailable()
		case cliMissingFromPATH:
			return locales.CliPathMissing()
		default:
			return locales.CliPathCheckFailed()
		}
	}).Role(ui.RoleStatus).Style(s.Padding(0, 0, 7), s.FontSize(textSize(11.5)), s.TextColor(s.Palette.TextMuted))
}

func (sw *settingsWindow) installCLI() {
	if sw.cliStatus.Peek() != cliNotInstalled {
		return
	}
	if !sw.cli.valid() {
		sw.setSavedBadge(locales.CliPathNotFound())
		return
	}
	if err := sw.cli.install(); err != nil && !sw.cli.installed() {
		sw.setSavedBadge(locales.CliInstallFailed(err.Error()))
		return
	}
	sw.cliStatus.Set(cliCheckingPATH)
	sw.setSavedBadge(locales.CliInstallDone())
}

func (sw *settingsWindow) checkCLIPath() {
	if sw.cliStatus.Peek() != cliCheckingPATH || sw.cancelCLIPath != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	sw.cancelCLIPath = cancel
	go func() {
		status := sw.cli.loginPathStatus(ctx)
		mygo.RunOnMain(func() {
			if ctx.Err() == nil {
				sw.cancelCLIPath = nil
				sw.cliStatus.Set(status)
			}
			cancel()
		})
	}()
}
