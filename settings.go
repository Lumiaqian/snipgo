package main

import (
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Lumiaqian/mygo-ui-sdk/behaviors"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/config"
	"snipgo/locales"
)

const (
	settingsWinW = 500
	settingsWinH = 660
)

type settingsWindow struct {
	win           *mygo.Window
	draft         config.Settings
	tab           int
	saved         string
	badge         badgeState
	saveFailed    bool // 最近一次写入 settings.json 失败
	enter         *tahoe.PanelEnterState
	recordingID   string
	recordingMods ui.Modifiers
	recordingErr  textMessage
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
	{id: "history", label: locales.RecentHistory, ptr: func(s *config.Settings) *string { return &s.HistoryShortcut }},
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
		enter: &tahoe.PanelEnterState{},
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

		Panel:         false,
		AlwaysOnTop:   true,
		DisableResize: true,

		Content: ui.View(func(c *ui.Context) {
			a.paintSettingsView(c, sw)
		}),
	})
	sw.win.OnClosed(func() {
		wasRecording := sw.recordingID != ""
		sw.recordingID = ""
		sw.recordingMods = 0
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
		old.recordingMods = 0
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
	sw.recordingMods = 0
	sw.recordingErr = nil
	if mygo.App.IsReady() {
		mygo.GlobalShortcut.UnregisterAll()
		mygo.App.Focus()
	}
	if sw.win != nil && !sw.win.IsDestroyed() {
		sw.win.Focus()
		sw.win.Invalidate()
	}
}

func (a *app) stopShortcutRecording(sw *settingsWindow, restoreHotkeys bool) {
	sw.recordingID = ""
	sw.recordingMods = 0
	if restoreHotkeys {
		a.registerAllShortcuts()
	}
	if sw.win != nil && !sw.win.IsDestroyed() {
		sw.win.Invalidate()
	}
}

func (a *app) applyAndSaveSettings(next config.Settings) {
	next.Normalize(a.picturesDir)
	if next.OpenAtLogin != a.cfg.OpenAtLogin && mygo.App.IsReady() {
		_ = mygo.App.SetOpenAtLogin(next.OpenAtLogin)
	}
	ipcChanged := next.AllowAgentIPC != a.cfg.AllowAgentIPC
	prevAuto := a.cfg.AutoCheckUpdates
	prevPre := a.cfg.IncludePrereleases
	a.cfg = next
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

func (a *app) paintSettingsView(c *ui.Context, sw *settingsWindow) {
	c.Root().Background(ui.Transparent)
	withAppTheme(c, func() {
		if sw.recordingID == "" && handlePanelWindowShortcuts(c, func() { a.closeSettingsWindow() }) {
			return
		}

		p := tahoe.CurrentPalette(c)
		card := tahoe.PanelEnter(c, tahoe.ContentPanel(c, sw.win), sw.enter)
		defCfg := config.Default(a.picturesDir)

		card.Children(func() {
			tahoe.PanelHeader(c, iconSettings, locales.SettingsWindowTitle(), func() {
				txt := sw.badge.Text(sw.saved)
				tahoe.StatusBadge(c, txt, txt != locales.ShortcutConflict() && txt != locales.SettingsSaveFailed())
			})

			ui.Row(c).Padding(0, 18, 12, 18).AlignItems(ui.Center).Children(func() {
				tabs := []string{locales.AppearanceAndTheme(), locales.GlobalShortcuts(), locales.GeneralAndUpdates(), locales.CommandLineAndAgent()}
				width, _ := c.Size()
				// Segmented gives every tab the width of the longest label.
				if settingsTabsWidth(c, tabs) > width-36 {
					tabs = []string{locales.Appearance(), locales.Shortcuts(), locales.General(), locales.CommandLine()}
				}
				if picked := tahoe.Segmented(c, "set-tab", sw.tab, tabs); picked >= 0 && picked != sw.tab {
					sw.tab = picked
					if sw.recordingID != "" {
						a.stopShortcutRecording(sw, true)
					}
				}
			})

			tabBody := ui.Box(c).Grow(1).FillWidth().Padding(0, 18, 0, 18).Clip()
			tabBody.Children(func() {
				switch sw.tab {
				case 0:
					a.paintSettingsAppearanceTab(c, p, sw)
				case 1:
					a.paintSettingsShortcutTab(c, p, sw, defCfg)
				case 3:
					ui.Column(c).FillWidth().Gap(10).Children(func() { a.paintCommandLineCard(c, p, sw) })
				default:
					a.paintSettingsGeneralTab(c, p, sw)
				}
			})

			footer := ui.Row(c).
				Height(54).
				Padding(0, 18).
				Gap(8).
				AlignItems(ui.Center).
				ZIndex(2)
			footer.Children(func() {
				if actionPillBtn(c, iconUndo, locales.RestoreDefaults(), locales.RestoreDefaultsTip(), false, true) {
					sw.recordingID = ""
					sw.recordingMods = 0
					sw.recordingErr = nil
					sw.draft = config.Default(a.picturesDir)
					a.applyAndSaveSettings(sw.draft)
					sw.setSavedBadge(locales.RestoredDefaults())
				}
				ui.Spacer(c)
				if actionPillBtn(c, iconCheck, locales.Done(), locales.SaveCloseSettingsTip(), true, false) {
					a.applyAndSaveSettings(sw.draft)
					if sw.win != nil {
						go mygo.RunOnMain(func() { a.closeSettingsWindow() })
					}
				}
			})
		})
	})
}

func settingsTabsWidth(c *ui.Context, labels []string) float32 {
	var widest float32
	for _, label := range labels {
		width, _ := c.MeasureText(0, ui.Span{Text: label, Size: tahoe.TextSize(c, 11.5) * 1.08, Weight: 600})
		widest = max(widest, width)
	}
	return float32(len(labels))*float32(math.Ceil(float64(widest+2*tahoe.TextSize(c, 11)))) + 6
}

func (a *app) paintSettingsAppearanceTab(c *ui.Context, p tahoe.Palette, sw *settingsWindow) {
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		settingsCard(c.Key("language-card")).Children(func() {
			chosen := ""
			if mygo.App.IsReady() {
				chosen = mygo.App.ChosenLocale()
			}
			paintLanguageSetting(c, chosen, func(tag string) {
				if mygo.App.IsReady() {
					a.deferUI(func() {
						mygo.App.SetLocale(tag)
						// The override can change even when the resolved language stays the same.
						if sw.win != nil && !sw.win.IsDestroyed() {
							sw.win.Invalidate()
						}
					})
				}
			})
		})

		secTheme := settingsCard(c)
		secTheme.Children(func() {
			appModes := []string{"system", "light", "dark"}
			appSel := 0
			for i, m := range appModes {
				if sw.draft.ThemeAppearance == m {
					appSel = i
					break
				}
			}
			ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, locales.AppearanceMode()).MinWidth(68).FontSize(tahoe.TextSize(c, 12)).TextColor(p.TextSecondary)
				if picked := tahoe.Segmented(c, "set-app", appSel, []string{locales.FollowSystem(), locales.LightAppearance(), locales.DarkAppearance()}); picked >= 0 && appModes[picked] != sw.draft.ThemeAppearance {
					sw.draft.ThemeAppearance = appModes[picked]
					a.applyAndSaveSettings(sw.draft)
					sw.setSavedBadge(locales.AppliedLive())
				}
			})

			glassModes := []string{"clear", "regular", "frosted"}
			glassSel := 1
			for i, g := range glassModes {
				if sw.draft.GlassLevel == g {
					glassSel = i
					break
				}
			}
			ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, locales.LiquidGlass()).MinWidth(68).FontSize(tahoe.TextSize(c, 12)).TextColor(p.TextSecondary)
				if picked := tahoe.Segmented(c, "set-glass", glassSel, []string{locales.GlassClear(), locales.Standard(), locales.GlassFrosted()}); picked >= 0 && glassModes[picked] != sw.draft.GlassLevel {
					sw.draft.GlassLevel = glassModes[picked]
					a.applyAndSaveSettings(sw.draft)
					sw.setSavedBadge(locales.AppliedLive())
				}
			})

			accentRow := ui.Row(c).AlignItems(ui.Center).Gap(7)
			accentRow.Children(func() {
				ui.Text(c, locales.AccentColor()).MinWidth(68).FontSize(tahoe.TextSize(c, 12)).TextColor(p.TextSecondary)
				accentGroup := behaviors.RadioGroup(c.Key("set-accent-group"), behaviors.RadioGroupOptions{
					Label: locales.AccentColor(),
				})
				accentGroup.Root.AlignItems(ui.Center).Gap(7).Children(func() {
					autoActive := sw.draft.AccentColor == "" || sw.draft.AccentColor == "system"
					if miniPillBtn(c.Key("acc-system"), nil, locales.Automatic(), autoActive) && !autoActive {
						sw.draft.AccentColor = "system"
						a.applyAndSaveSettings(sw.draft)
						sw.setSavedBadge(locales.AppliedLive())
					}
					for _, opt := range accentOptions {
						if opt.ID == "system" {
							continue
						}
						opt := opt
						active := sw.draft.AccentColor == opt.ID
						dotCol := opt.Light
						if p.Dark {
							dotCol = opt.Dark
						}
						swBtn := accentGroup.Item(c.Key(opt.ID), accentName(opt), active, behaviors.RadioItemOptions{
							Tooltip: accentName(opt),
						}).
							Size(26, 26).
							Radius(12).
							Shrink(0).
							Padding(2.5, 2.5).
							Cursor(ui.CursorPointer)
						targetScale := float32(1.0)
						if swBtn.Pressed() {
							targetScale = 0.94
						} else if active || swBtn.Hovered() {
							targetScale = 1.08
						}
						sc := swBtn.AnimateTo("acc-pop", targetScale, tahoe.SpringPop())
						if sc != 1.0 && !c.Preferences().ReduceMotion {
							swBtn.Scale(sc, sc)
						}
						ringCol := ui.Transparent
						if active {
							ringCol = dotCol
						} else if swBtn.Hovered() {
							ringCol = p.TextSecondary
						}
						animRing := swBtn.AnimateColor("acc-ring", ringCol, tahoe.ColorMorph())
						swBtn.Border(1.5, animRing).Children(func() {
							ui.Box(c).Fill().Radius(9).Background(dotCol).Border(1, ui.RGBA(255, 255, 255, 0.38))
						})
						if swBtn.Clicked() && !active {
							sw.draft.AccentColor = opt.ID
							a.applyAndSaveSettings(sw.draft)
							sw.setSavedBadge(locales.AppliedLive())
						}
					}
				})
			})
		})

		sectionTitle(c, locales.AppearancePreview())
		previewCard := settingsCard(c)
		previewCard.Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Box(c).Size(8, 8).Radius(4).Background(p.Accent)
				ui.Text(c, locales.AppearancePreviewDetail()).
					FontSize(12).Grow(1).TextColor(p.TextSecondary)
				tahoe.StatusBadge(c, locales.AppearancePreviewReady(), true)
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).IgnoreInput(true).Children(func() {
				paintPreviewPillChip(c, iconOCR, locales.Ocr(), false)
				paintPreviewPillChip(c, iconPin, locales.Pin(), false)
				ui.Spacer(c)
				paintPreviewPillChip(c, iconCheck, locales.CopySelection(), true)
			})
		})
	})
}

func (a *app) paintSettingsShortcutTab(c *ui.Context, p tahoe.Palette, sw *settingsWindow, defCfg config.Settings) {
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		sec2 := settingsCard(c)
		sec2.Children(func() {
			for _, def := range shortcutDefs {
				a.shortcutRecorderRow(c, p, sw, def, defCfg)
			}
			if sw.recordingErr != nil {
				ui.Row(c.Key("sc-err-bar")).
					Padding(6, 10).Radius(10).Gap(6).AlignItems(ui.Center).
					Background(ui.RGBA(235, 68, 60, 0.14)).
					Border(1, ui.RGBA(235, 68, 60, 0.42)).
					Children(func() {
						ui.Text(c, sw.recordingErr.Text()).FontSize(tahoe.TextSize(c, 11)).TextColor(ui.RGB(235, 68, 60))
					})
			}
		})
		ui.Row(c).Padding(0, 4).Children(func() {
			ui.Text(c, locales.ShortcutInstructions()).
				FontSize(11).TextColor(p.TextMuted)
		})
	})
}

func (a *app) paintSettingsGeneralTab(c *ui.Context, p tahoe.Palette, sw *settingsWindow) {
	sc := ui.Scroll(c).Fill().ScrollbarInsets(4, 0, 4)
	sc.Children(func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			sectionTitle(c, locales.QuickSaveAndWorkflow())
			sec1 := settingsCard(c)
			sec1.Children(func() {
				if tahoe.Switch(c, "keep-startup-frame", &sw.draft.KeepStartupFrame, locales.KeepStartupFrame()) {
					a.applyAndSaveSettings(sw.draft)
					sw.setSavedBadge(locales.SettingsSaved())
				}
				ui.Text(c, locales.KeepStartupFrameHint()).
					FontSize(tahoe.TextSize(c, 11)).TextColor(p.TextSecondary)
				if tahoe.Switch(c, "quicksave", &sw.draft.QuickSave, locales.QuickSaveSwitch()) {
					a.applyAndSaveSettings(sw.draft)
					sw.setSavedBadge(locales.SettingsSaved())
				}
				if tahoe.Switch(c, "copyonsave", &sw.draft.CopyOnSave, locales.CopyOnSaveSwitch()) {
					a.applyAndSaveSettings(sw.draft)
					sw.setSavedBadge(locales.SettingsSaved())
				}
				if tahoe.Switch(c, "openatlogin", &sw.draft.OpenAtLogin, locales.OpenAtLogin()) {
					a.applyAndSaveSettings(sw.draft)
					sw.setSavedBadge(locales.SettingsSaved())
				}
				saveHistory := !sw.draft.DisableHistory
				if tahoe.Switch(c, "savehistory", &saveHistory, locales.SaveHistorySwitch()) {
					sw.draft.DisableHistory = !saveHistory
					a.applyAndSaveSettings(sw.draft)
					sw.setSavedBadge(locales.SettingsSaved())
				}

				dirRow := ui.Row(c).AlignItems(ui.Center).Gap(6)
				dirRow.Children(func() {
					ui.Icon(c, iconFolder).FontSize(14).TextColor(p.TextSecondary)
					ui.Text(c, sw.draft.QuickSaveDir).FontSize(tahoe.TextSize(c, 11.5)).MaxLines(1).Ellipsis("…").Grow(1).
						TextColor(p.TextSecondary)
					if miniPillBtn(c, nil, locales.ChangeDirectory(), false) {
						curDir := sw.draft.QuickSaveDir
						go func() {
							dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
								Title:             locales.ChooseQuickSaveDirectory(),
								DefaultPath:       curDir,
								Directory:         true,
								CreateDirectories: true,
							})
							if err == nil && len(dirs) > 0 && dirs[0] != "" {
								mygo.RunOnMain(func() {
									sw.draft.QuickSaveDir = dirs[0]
									a.applyAndSaveSettings(sw.draft)
									sw.setSavedBadge(locales.DirectoryUpdated())
									if sw.win != nil && !sw.win.IsDestroyed() {
										sw.win.Invalidate()
									}
								})
							}
						}()
					}
				})

				if tahoe.Switch(c, "record-countdown", &sw.draft.RecordCountdown, locales.RecordCountdownSwitch()) {
					a.applyAndSaveSettings(sw.draft)
					sw.setSavedBadge(locales.SettingsSaved())
				}
				delayVals := []int{3, 5, 10}
				delaySel := 0
				for i, sec := range delayVals {
					if sw.draft.DelaySeconds == sec {
						delaySel = i
						break
					}
				}
				ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, locales.DelayCountdown()).FontSize(tahoe.TextSize(c, 12)).TextColor(p.TextSecondary)
					ui.Spacer(c)
					if picked := tahoe.Segmented(c, "set-delay", delaySel, []string{locales.Seconds(3), locales.Seconds(5), locales.Seconds(10)}); picked >= 0 && delayVals[picked] != sw.draft.DelaySeconds {
						sw.draft.DelaySeconds = delayVals[picked]
						a.applyAndSaveSettings(sw.draft)
						sw.setSavedBadge(locales.SettingsSaved())
					}
				})

				fmtVals := []string{"hex", "rgb", "oklch", "tailwind"}
				fmtSel := 0
				for i, key := range fmtVals {
					if sw.draft.ColorFormat == key {
						fmtSel = i
						break
					}
				}
				ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, locales.DefaultColorFormat()).Shrink(0).FontSize(tahoe.TextSize(c, 12)).TextColor(p.TextSecondary)
					ui.Spacer(c)
					if picked := tahoe.Segmented(c, "set-colorfmt", fmtSel, []string{"HEX", "RGB", "OKLCH", "Tailwind"}); picked >= 0 && fmtVals[picked] != sw.draft.ColorFormat {
						sw.draft.ColorFormat = fmtVals[picked]
						a.applyAndSaveSettings(sw.draft)
						sw.setSavedBadge(locales.SettingsSaved())
					}
				})
			})

			sectionTitle(c, locales.SoftwareUpdates())
			sec3 := settingsCard(c)
			sec3.Children(func() {
				verRow := ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8)
				verRow.Children(func() {
					ui.Text(c, locales.CurrentVersion(formatVersion(currentAppVersion()))).
						FontSize(12).FontWeight(500).FontFeatures("tnum").NoWrap().TextColor(p.Text)
					if a.upd != nil && a.upd.stagedVersion != "" {
						tahoe.StatusBadge(c, locales.UpdateRestartAvailable(formatVersion(a.upd.stagedVersion)), true)
					} else if rel := a.availableUpdate(); rel != nil {
						tahoe.StatusBadge(c, locales.UpdateNewVersion(formatVersion(rel.Version)), false)
					} else if a.upd != nil && a.upd.state == updUpToDate {
						tahoe.StatusBadge(c, locales.UpToDate(), true)
					} else if sw.draft.AutoCheckUpdates {
						tahoe.StatusBadge(c, locales.AutoCheck(), false)
					}
					ui.Spacer(c)
					if miniPillBtn(c, iconUpdate, locales.CheckForUpdates(), false) {
						a.checkForUpdates(true)
					}
				})
				if tahoe.Switch(c, "autoupd", &sw.draft.AutoCheckUpdates, locales.AutoCheckUpdatesSwitch()) {
					a.applyAndSaveSettings(sw.draft)
					sw.setSavedBadge(locales.SettingsSaved())
				}
				if tahoe.Switch(c, "preupd", &sw.draft.IncludePrereleases, locales.PrereleaseUpdatesSwitch()) {
					a.applyAndSaveSettings(sw.draft)
					sw.setSavedBadge(locales.SettingsSaved())
				}
				if sw.draft.SkippedVersion != "" {
					skipRow := ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8)
					skipRow.Children(func() {
						ui.Text(c, locales.SkippedVersion(formatVersion(sw.draft.SkippedVersion))).
							FontSize(11.5).FontFeatures("tnum").TextColor(p.TextSecondary)
						ui.Spacer(c)
						if miniPillBtn(c, nil, locales.ClearSkipped(), false) {
							sw.draft.SkippedVersion = ""
							a.applyAndSaveSettings(sw.draft)
							sw.setSavedBadge(locales.ClearedSkipped())
						}
					})
				}
			})
		})
	})
}

func sectionTitle(c *ui.Context, title string) {
	ui.Text(c, title).FontSize(tahoe.TextSize(c, 11.5)).FontWeight(600).TextColor(tahoe.CurrentPalette(c).TextSecondary)
}

func settingsCard(c *ui.Context) ui.Element {
	return tahoe.Card(c, ui.Column(c).Padding(12, 14).Gap(9))
}

func paintPreviewPillChip(c *ui.Context, ic *ui.SVG, label string, primary bool) {
	p := tahoe.CurrentPalette(c)
	el := ui.Row(c).Height(26).Padding(0, 9).Gap(4).AlignItems(ui.Center).Radius(13).Shrink(0)
	if primary {
		tahoe.PrimaryChrome(c, el, 13)
	} else {
		tahoe.SecondaryChrome(c, el, false, 13)
	}
	el.Children(func() {
		col := p.Text
		if primary {
			col = p.AccentText
		}
		if ic != nil {
			ui.Icon(c, ic).FontSize(14).TextColor(col)
		}
		ui.Text(c, label).FontSize(tahoe.TextSize(c, 12)).FontWeight(500).NoWrap().TextColor(col)
	})
}

func (a *app) paintCommandLineCard(c *ui.Context, p tahoe.Palette, sw *settingsWindow) {
	sectionTitle(c, locales.CommandLineAndAgent())
	settingsCard(c).Children(func() {
		if tahoe.Switch(c, "agent-ipc", &sw.draft.AllowAgentIPC, locales.AgentConsentSwitch()) {
			a.applyAndSaveSettings(sw.draft)
		}
		ui.Text(c, locales.AgentConsentDetail()).FontSize(tahoe.TextSize(c, 12)).TextColor(p.TextSecondary)
		home, homeErr := os.UserHomeDir()
		exe, exeErr := os.Executable()
		link := filepath.Join(home, ".local", "bin", "snipgo")
		status := locales.CliNotInstalled()
		target, err := os.Readlink(link)
		installed := err == nil && target == exe
		if installed {
			status = locales.CliInstalled()
			if found, _ := exec.LookPath("snipgo"); found != link {
				status = locales.CliInstalledNeedsPath()
			}
		}
		ui.Text(c, status).FontSize(tahoe.TextSize(c, 12)).TextColor(p.TextSecondary)
		if miniPillBtn(c, nil, locales.InstallCLI(), false) {
			switch {
			case installed:
				sw.setSavedBadge(locales.CliAlreadyInstalled())
			case homeErr != nil || exeErr != nil:
				sw.setSavedBadge(locales.CliPathNotFound())
			default:
				err := os.MkdirAll(filepath.Dir(link), 0755)
				if err == nil {
					err = os.Symlink(exe, link)
				}
				if err != nil {
					sw.setSavedBadge(locales.CliInstallFailed(err.Error()))
				} else {
					sw.setSavedBadge(locales.CliInstallDone())
				}
			}
		}
	})
}
