package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/config"
	"snipgo/internal/session"
	"snipgo/internal/uitext"
	"snipgo/locales"
)

//go:embed resources/icon.png
var appIconPNG []byte

const (
	defaultAppVersion = "0.1.21"
	updateGitHubRepo  = "Lumiaqian/snipgo"
	updateWinW        = 500
	updateWinH        = 440
	autoCheckDelay    = 12 * time.Second
	autoCheckInterval = 24 * time.Hour
)

var buildVersion string

func currentAppVersion() string {
	if v := strings.TrimSpace(buildVersion); v != "" {
		return v
	}
	if v := strings.TrimSpace(mygo.App.Version()); v != "" {
		return v
	}
	return defaultAppVersion
}

type updateState int

const (
	updIdle updateState = iota
	updChecking
	updAvailable
	updDownloading
	updVerifying
	updExtracting
	updReady
	updUpToDate
	updError
)

type updateCandidate struct {
	Version    string
	Notes      string
	Date       time.Time
	Prerelease bool
	Size       int64

	raw *mygo.Update
}

type updateBackend interface {
	Enabled() bool
	SetPrereleases(on bool)
	Check(ctx context.Context) (*updateCandidate, error)
	Install(ctx context.Context, cand *updateCandidate, progress func(downloaded, total int64)) error
	Relaunch()
}

type mygoUpdateBackend struct{}

func (mygoUpdateBackend) Enabled() bool {
	return mygo.Updater.Enabled()
}

func (mygoUpdateBackend) SetPrereleases(on bool) {
	mygo.Updater.SetPrereleases(on)
}

func (mygoUpdateBackend) Check(ctx context.Context) (*updateCandidate, error) {
	up, err := mygo.Updater.Check(ctx)
	if err != nil || up == nil {
		return nil, err
	}
	return &updateCandidate{
		Version:    up.Version,
		Notes:      strings.TrimSpace(up.Notes),
		Date:       up.Date,
		Prerelease: strings.Contains(up.Version, "-"),
		raw:        up,
	}, nil
}

func (mygoUpdateBackend) Install(ctx context.Context, cand *updateCandidate, progress func(downloaded, total int64)) error {
	if cand == nil || cand.raw == nil {
		return errors.New(locales.MissingSignedUpdateMetadata())
	}
	return cand.raw.Install(ctx, progress)
}

func (mygoUpdateBackend) Relaunch() {
	mygo.App.Relaunch()
}

type updateManager struct {
	backend       updateBackend
	win           *mygo.Window
	iconBmp       *ui.Bitmap
	state         updateState
	release       *updateCandidate
	stagedVersion string

	downloaded  int64
	total       int64
	err         error
	lastChecked time.Time
	notifiedVer string

	canSelfUpdate bool

	opSeq    uint64
	opCancel context.CancelFunc
	bgCancel context.CancelFunc
	changed  ui.Signal[uint64]
	onMain   func(func())
	onOpen   func()
}

func (u *updateManager) runMain(fn func()) {
	if u != nil && u.onMain != nil {
		u.onMain(fn)
		return
	}
	mygo.RunOnMain(fn)
}

func (u *updateManager) activeBackend() updateBackend {
	if u != nil && u.backend != nil {
		return u.backend
	}
	return mygoUpdateBackend{}
}

func (a *app) initUpdater() {
	u := &updateManager{
		backend: mygoUpdateBackend{},
	}
	if bmp, err := ui.DecodeBitmap(appIconPNG); err == nil {
		u.iconBmp = bmp
	}
	u.canSelfUpdate = u.backend.Enabled()
	a.upd = u
	a.restartUpdateScheduler()
}

func (a *app) restartUpdateScheduler() {
	u := a.upd
	if u == nil {
		return
	}
	u.activeBackend().SetPrereleases(a.cfg.IncludePrereleases)
	if u.bgCancel != nil {
		u.bgCancel()
		u.bgCancel = nil
	}
	if !a.cfg.AutoCheckUpdates || !u.activeBackend().Enabled() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.bgCancel = cancel
	go func() {
		timer := time.NewTimer(autoCheckDelay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		u.runMain(func() {
			if a.quitting || a.upd != u {
				return
			}
			a.checkForUpdates(false)
		})

		ticker := time.NewTicker(autoCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				u.runMain(func() {
					if a.quitting || a.upd != u {
						return
					}
					a.checkForUpdates(false)
				})
			}
		}
	}()
}

func (a *app) shutdownUpdater() {
	u := a.upd
	if u == nil {
		return
	}
	if u.bgCancel != nil {
		u.bgCancel()
		u.bgCancel = nil
	}
	if u.opCancel != nil {
		u.opCancel()
		u.opCancel = nil
	}
	a.closeUpdateWindow()
}

func (a *app) availableUpdate() *updateCandidate {
	u := a.upd
	if u == nil || u.release == nil {
		return nil
	}
	if u.release.Version == a.cfg.SkippedVersion && u.state == updIdle {
		return nil
	}
	return u.release
}

func (u *updateManager) isBusyDownloading() bool {
	return u.state == updDownloading || u.state == updVerifying || u.state == updExtracting
}

func (u *updateManager) invalidateUI() {
	u.changed.Update(func(v uint64) uint64 { return v + 1 })
}

func (a *app) invalidateSettingsWin() {
	if sw := a.setWin; sw != nil {
		sw.draft.SkippedVersion = a.cfg.SkippedVersion
		sw.draftChanged()
		sw.updateStatus.Update(func(v uint64) uint64 { return v + 1 })
	}
}

func (a *app) checkForUpdates(manual bool) {
	u := a.upd
	if u == nil {
		return
	}
	backend := u.activeBackend()
	u.canSelfUpdate = backend.Enabled()
	backend.SetPrereleases(a.cfg.IncludePrereleases)

	if u.isBusyDownloading() || u.state == updReady {
		if manual {
			a.openUpdateWindow()
		}
		return
	}
	if u.opCancel != nil {
		u.opCancel()
		u.opCancel = nil
	}

	u.opSeq++
	seq := u.opSeq
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	u.opCancel = cancel
	u.state = updChecking
	u.err = nil
	if manual {
		a.openUpdateWindow()
	} else {
		u.invalidateUI()
	}

	go func() {
		cand, err := backend.Check(ctx)
		u.runMain(func() {
			if a.quitting || a.upd != u || u.opSeq != seq {
				return
			}
			u.opCancel = nil
			u.lastChecked = time.Now()
			winVisible := u.win != nil && !u.win.IsDestroyed()
			if err != nil {
				log.Printf("updater check failed: %v", err)
				if !manual && !winVisible {
					u.state = updIdle
					return
				}
				u.err = err
				u.state = updError
				u.invalidateUI()
				a.refreshMenu()
				a.invalidateSettingsWin()
				return
			}
			if cand == nil {
				u.release = nil
				u.state = updUpToDate
				u.invalidateUI()
				a.refreshMenu()
				a.invalidateSettingsWin()
				return
			}

			u.release = cand
			u.state = updAvailable
			u.err = nil
			a.refreshMenu()
			a.invalidateSettingsWin()

			if manual || winVisible {
				a.openUpdateWindow()
				return
			}
			// 用户正在截图/标注/贴图编辑等操作时不抢焦点：保留菜单角标，且不记 notifiedVer，下次检查仍可弹出。
			if a.userBusy() {
				return
			}
			if cand.Version != a.cfg.SkippedVersion && cand.Version != u.notifiedVer {
				u.notifiedVer = cand.Version
				a.openUpdateWindow()
			}
		})
	}()
}

// userBusy 报告用户是否正处于截图选区、文字输入、贴图编辑、长截图或倒计时中；
// 这些时刻后台弹窗会抢走焦点打断操作。
func (a *app) userBusy() bool {
	if a.session != nil && a.session.Phase() != session.PhaseIdle {
		return true
	}
	if a.textEditing || a.scrollCap != nil || a.countdown != nil {
		return true
	}
	for _, p := range a.pins {
		if p != nil && p.editMode {
			return true
		}
	}
	return false
}

func (a *app) startUpdateDownload() {
	u := a.upd
	if u == nil || u.release == nil || u.isBusyDownloading() {
		return
	}
	backend := u.activeBackend()
	u.canSelfUpdate = backend.Enabled()
	if !u.canSelfUpdate {
		a.openReleasePage(u.release)
		return
	}
	if u.opCancel != nil {
		u.opCancel()
		u.opCancel = nil
	}

	u.opSeq++
	seq := u.opSeq
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	u.opCancel = cancel
	u.state = updDownloading
	u.downloaded = 0
	u.total = u.release.Size
	u.err = nil
	u.invalidateUI()

	candCopy := *u.release

	go func() {
		err := backend.Install(ctx, &candCopy, func(dl, total int64) {
			u.runMain(func() {
				if a.quitting || a.upd != u || u.opSeq != seq {
					return
				}
				if total > 0 && dl >= total {
					u.state = updVerifying
				} else {
					u.state = updDownloading
				}
				u.downloaded = dl
				u.total = total
				u.invalidateUI()
			})
		})
		u.runMain(func() {
			if a.quitting || a.upd != u || u.opSeq != seq {
				return
			}
			u.opCancel = nil
			if err != nil {
				if errors.Is(err, context.Canceled) {
					u.state = updAvailable
					u.err = nil
				} else {
					log.Printf("updater download/install failed: %v", err)
					u.state = updError
					u.err = err
				}
				u.invalidateUI()
				a.refreshMenu()
				a.invalidateSettingsWin()
				return
			}

			u.stagedVersion = candCopy.Version
			u.state = updReady
			u.err = nil
			u.invalidateUI()
			a.refreshMenu()
			a.invalidateSettingsWin()
		})
	}()
}

func (a *app) cancelUpdateOp() {
	u := a.upd
	if u == nil {
		return
	}
	if u.opCancel != nil {
		u.opCancel()
		u.opCancel = nil
	}
	if u.isBusyDownloading() {
		u.opSeq++
		u.state = updAvailable
		u.invalidateUI()
	} else if u.state == updChecking {
		u.opSeq++
		u.state = updIdle
		a.closeUpdateWindow()
	}
}

func (a *app) relaunchWithUpdate() {
	u := a.upd
	if u == nil || u.stagedVersion == "" {
		return
	}
	u.activeBackend().Relaunch()
}

func (a *app) openReleasePage(rel *updateCandidate) {
	target := fmt.Sprintf("https://github.com/%s/releases/latest", updateGitHubRepo)
	if rel != nil && strings.TrimSpace(rel.Version) != "" {
		target = fmt.Sprintf("https://github.com/%s/releases/tag/%s", updateGitHubRepo, formatVersion(rel.Version))
	}
	go func() { _ = mygo.Shell.OpenExternal(target) }()
}

func (a *app) openUpdateWindow() {
	u := a.upd
	if u == nil {
		return
	}
	if u.onOpen != nil {
		u.onOpen()
		return
	}
	if u.win != nil && !u.win.IsDestroyed() {
		if mygo.App.IsReady() {
			mygo.App.Focus()
		}
		u.win.Focus()
		u.invalidateUI()
		return
	}
	pos := a.placeCenteredPanel(updateWinW, updateWinH)
	u.win = mygo.NewWindow(mygo.WindowOptions{
		Title:                locales.UpdateWindowTitle(),
		Width:                updateWinW,
		Height:               updateWinH,
		X:                    pos.X,
		Y:                    pos.Y,
		TitleBarStyle:        mygo.TitleBarHiddenInset,
		TrafficLightPosition: &mygo.Point{X: 16, Y: 16},

		Panel:       false,
		AlwaysOnTop: true,

		MinWidth:  440,
		MinHeight: 360,
		Content: ui.View(func() {
			a.paintUpdateView(u)
		}),
	})
	u.win.OnClosed(func() {
		if a.upd == u {
			u.win = nil
		}
	})
	applyContentTheme(u.win, themeStateFromConfig(a.cfg))
	if mygo.App.IsReady() {
		mygo.App.Focus()
	}
	u.win.Focus()
}

func (a *app) closeUpdateWindow() {
	u := a.upd
	if u != nil && u.win != nil && !u.win.IsDestroyed() {
		old := u.win
		u.win = nil
		old.Close()
	}
}

func (a *app) paintUpdateView(u *updateManager) {
	_ = ui.Current().Locale()
	state := func() updateState { _ = u.changed.Get(); return u.state }
	withAppTheme(func() {
		handlePanelWindowShortcuts(a.closeUpdateWindow)
		tahoe.PanelEnter(tahoe.ContentPanel(u.win)).Children(func() {
			tahoe.PanelHeader(iconUpdate, locales.UpdateWindowTitle(), nil)
			tahoe.ScrollBody(func() {
				ui.DynamicOn(state, func(updateState) {
					a.paintUpdateHero(u)
					a.paintUpdateBody(u)
				})
			})
			ui.DynamicOn(state, func(updateState) { a.paintUpdateFooter(u) })
		})
	})
}

func (a *app) paintUpdateHero(u *updateManager) {
	headline, summary := a.updateHeroText(u)
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
		ui.Box().Style(s.Width(44), s.Height(44), s.Radius(10), s.Overflow(s.Clip),
			s.Shrink(0), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Palette.Accent.Alpha(.12))).Children(func() {
			if u.iconBmp != nil {
				ui.Image(u.iconBmp).Style(s.Width(s.Fill), s.Height(s.Fill)).AccessHidden(true)
			} else {
				ui.Icon(iconUpdate).Style(s.FontSize(textSize(19)), s.TextColor(s.Palette.Accent)).AccessHidden(true)
			}
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(headline).Style(s.FontSize(textSize(15)), s.FontWeight(600))
			ui.Text(summary).Style(s.FontSize(textSize(12)), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted))
			switch u.state {
			case updReady:
				tahoe.StatusBadge(locales.UpdateReady(), true).Style(s.AlignSelf(s.Start))
			case updAvailable:
				label := locales.NewVersionFound()
				if u.release != nil && u.release.Prerelease {
					label = locales.BetaRelease()
				}
				tahoe.StatusBadge(label, false).Style(s.AlignSelf(s.Start))
			case updUpToDate:
				tahoe.StatusBadge(locales.UpToDate(), true).Style(s.AlignSelf(s.Start))
			}
		})
	})
}

func (a *app) updateHeroText(u *updateManager) (string, string) {
	cur := formatVersion(currentAppVersion())
	target := ""
	if u.release != nil {
		target = formatVersion(u.release.Version)
	} else if u.stagedVersion != "" {
		target = formatVersion(u.stagedVersion)
	}

	switch u.state {
	case updChecking:
		return locales.UpdateChecking(), locales.CurrentVersion(cur)
	case updAvailable:
		if u.release != nil && u.release.Size > 0 {
			return locales.UpdateAvailableHeadline(target), locales.UpdateVersionDiffWithSize(cur, target, formatBytes(u.release.Size))
		}
		return locales.UpdateAvailableHeadline(target), locales.UpdateVersionDiff(cur, target)
	case updDownloading:
		return locales.UpdateDownloading(target), locales.UpdateDownloadingDetail(cur, target)
	case updVerifying:
		return locales.VerifyUpdate(), locales.VerifyUpdateDetail()
	case updExtracting:
		return locales.StageUpdate(), locales.StageUpdateDetail()
	case updReady:
		return locales.UpdateStagedHeadline(target), locales.UpdateRestartDetail()
	case updUpToDate:
		return locales.SnipGoUpToDate(), locales.UpdateNativeVersion(cur)
	case updError:
		return locales.UpdateFailedTitle(), locales.UpdateFailureVersion(cur)
	default:
		return locales.UpdateWindowTitle(), locales.CurrentVersion(cur)
	}
}

func (a *app) paintUpdateBody(u *updateManager) {
	switch u.state {
	case updAvailable:
		notes := locales.UpdateDefaultNotes()
		if u.release != nil && strings.TrimSpace(u.release.Notes) != "" {
			notes = u.release.Notes
		}
		tahoe.Card(ui.Column()).Style(s.Padding(10, 12), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(5), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true)).Children(func() {
				ui.Text(locales.ReleaseNotes()).Role(ui.RoleHeading).Style(s.FontSize(textSize(13)), s.FontWeight(600))
				miniPillBtn(iconExternal, locales.ReleasePage(), false).Tooltip(locales.ReleasePageTip()).
					OnClick(func() { a.openReleasePage(u.release) })
			})
			for _, line := range parseReleaseNoteLines(notes) {
				switch line.kind {
				case noteHeading:
					ui.Text(line.text).Role(ui.RoleHeading).Style(s.FontSize(textSize(12.5)), s.FontWeight(600), s.Padding(2, 0, 0))
				case noteBullet:
					ui.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
						ui.Box().Style(s.Width(5), s.Height(5), s.Radius(3), s.Margin(6, 0, 0),
							s.Shrink(0), s.Background(s.Palette.Accent))
						ui.Text(line.text).Style(s.FontSize(textSize(12)), s.LineHeight(1.45), s.Grow(1), s.MinWidth(0))
					})
				default:
					ui.Text(line.text).Style(s.FontSize(textSize(12)), s.LineHeight(1.45), s.TextColor(s.Palette.TextMuted))
				}
			}
		})
		if !u.canSelfUpdate {
			ui.Text(locales.UpdateManualInstallHint()).Style(s.FontSize(textSize(11.5)), s.TextColor(s.Palette.TextMuted))
		}

	case updDownloading, updVerifying, updExtracting:
		progress := ui.NewMemo(func() struct {
			value float32
			label string
		} {
			_ = u.changed.Get()
			switch u.state {
			case updVerifying:
				return struct {
					value float32
					label string
				}{.92, locales.UpdateVerifyingPackage()}
			case updExtracting:
				return struct {
					value float32
					label string
				}{.97, locales.UpdateUnpacking()}
			default:
				if u.total > 0 {
					return struct {
						value float32
						label string
					}{
						max(.03, min(1, float32(u.downloaded)/float32(u.total))),
						locales.UpdateDownloadedOfTotal(formatBytes(u.downloaded), formatBytes(u.total)),
					}
				}
				return struct {
					value float32
					label string
				}{.35, locales.UpdateDownloaded(formatBytes(u.downloaded))}
			}
		})
		tahoe.Card(ui.Column()).Style(s.Padding(12), s.Gap(8)).Children(func() {
			ui.Text(func() string { return progress.Get().label }).Style(s.FontSize(textSize(12.5)), s.FontWeight(500))
			ui.ProgressBar(func() float64 { return float64(progress.Get().value) }).Label(locales.UpdateDownloadingDetail("", "")).
				Style(s.Width(s.Fill))
			ui.Text(locales.UpdateVerifyAndReplaceHint()).Style(s.FontSize(textSize(11.5)), s.TextColor(s.Palette.TextMuted))
		})

	case updReady:
		tahoe.Card(ui.Column()).Style(s.Padding(12), s.Gap(7)).Children(func() {
			tahoe.StatusBadge(locales.UpdateVerified(), true).Style(s.AlignSelf(s.Start))
			ui.Text(locales.UpdateReadyHint()).Style(s.FontSize(textSize(12.5)), s.LineHeight(1.5))
			ui.Text(locales.UpdateOnNextLaunchHint()).Style(s.FontSize(textSize(11.5)), s.TextColor(s.Palette.TextMuted))
		})

	default:
		tahoe.Card(ui.Column()).Style(s.Padding(12), s.Gap(6)).Children(func() {
			var headline, sub string
			color := s.Palette.TextMuted
			switch u.state {
			case updChecking:
				headline, sub = locales.UpdateFetchingManifest(), locales.UpdateFetchingManifestDetail()
			case updUpToDate:
				headline, sub = locales.UpdateLatestStable(), locales.UpdateNoActionNeeded()
			case updError:
				headline, sub = locales.UpdateCheckOrDownloadFailed(), friendlyUpdateError(u.err)
				if sub == "" {
					sub = locales.UpdateNetworkFailed()
				}
				color = s.Palette.Danger
			}
			if headline != "" {
				ui.Text(headline).Style(s.FontSize(textSize(13)), s.FontWeight(600))
			}
			if sub != "" {
				ui.Text(sub).Style(s.FontSize(textSize(11.5)), s.LineHeight(1.45), s.TextColor(color))
			}
			if !u.lastChecked.IsZero() {
				ui.Text(locales.UpdateLastChecked(u.lastChecked)).
					Style(s.FontSize(textSize(11)), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted))
			}
		})
	}
}

func (a *app) paintUpdateFooter(u *updateManager) {
	closeWindow := a.closeUpdateWindow
	ui.Row().Style(s.Padding(8, 18), s.Gap(6), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true), s.Shrink(0)).Children(func() {
		switch u.state {
		case updAvailable:
			ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
				actionPillBtn(nil, locales.Skip(), locales.SkipVersionTip(), false, true).OnClick(func() {
					if u.release != nil {
						a.cfg.SkippedVersion = u.release.Version
						if a.userDataDir != "" {
							if err := config.Save(a.userDataDir, a.cfg); err != nil {
								log.Printf("save settings: %v", err)
							}
						}
						u.release = nil
						u.state = updIdle
						a.refreshMenu()
						a.invalidateSettingsWin()
					}
					closeWindow()
				})
				actionPillBtn(nil, locales.Later(), locales.DismissUpdateTip(), false, true).OnClick(closeWindow)
			})
			if u.canSelfUpdate && u.release != nil {
				actionPillBtn(iconUpdate, locales.UpdateNow(), locales.UpdateNowTip(), true, false).OnClick(a.startUpdateDownload)
			} else {
				actionPillBtn(iconExternal, locales.OpenDownload(), locales.OpenReleasePageTip(), true, false).
					OnClick(func() { a.openReleasePage(u.release) })
			}
		case updDownloading, updVerifying, updExtracting:
			ui.Text(locales.UpdateSignatureRequired()).Style(s.Grow(1), s.Basis(0), s.MinWidth(90),
				s.FontSize(textSize(11)), s.TextColor(s.Palette.TextMuted))
			if u.state == updDownloading {
				actionPillBtn(iconClose, locales.CancelDownload(), locales.CancelDownloadTip(), false, true).OnClick(a.cancelUpdateOp)
			}
		case updReady:
			actionPillBtn(nil, locales.UpdateOnExit(), "", false, true).OnClick(closeWindow)
			actionPillBtn(iconCheck, locales.RestartNow(), locales.RestartNowTip(), true, false).OnClick(a.relaunchWithUpdate)
		case updUpToDate:
			actionPillBtn(iconExternal, locales.GitHubReleases(), "", false, true).OnClick(func() { a.openReleasePage(nil) })
			actionPillBtn(iconCheck, locales.Ok(), locales.CloseWindow(), true, false).OnClick(closeWindow)
		case updError:
			actionPillBtn(iconExternal, locales.ManualDownload(), "", false, true).OnClick(func() { a.openReleasePage(u.release) })
			actionPillBtn(iconUpdate, locales.CheckAgain(), locales.CheckAgainTip(), true, false).
				OnClick(func() { a.checkForUpdates(true) })
		default:
			ui.Text(locales.ConnectingGitHub()).Style(s.FontSize(textSize(11)), s.TextColor(s.Palette.TextMuted))
			actionPillBtn(nil, locales.Cancel(), "", false, true).OnClick(a.cancelUpdateOp)
		}
	})
}

func formatVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if strings.HasPrefix(v, "v") || strings.HasPrefix(v, "V") {
		return "v" + v[1:]
	}
	return "v" + v
}

func formatBytes(n int64) string {
	if n < 0 {
		return "0 B"
	}
	const (
		kb = 1024
		mb = 1024 * kb
	)
	switch {
	case n < kb:
		return fmt.Sprintf("%d B", n)
	case n < mb:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	}
}

func friendlyUpdateError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, mygo.ErrUpdatesDisabled) {
		return locales.UpdateUnsupported()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return locales.UpdateTimeout()
	}
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "404") || strings.Contains(low, "not found"):
		return locales.UpdateNoManifest()
	case strings.Contains(low, "403"):
		return locales.UpdatePrereleaseLimited()
	case strings.Contains(low, "not signed") || strings.Contains(low, "signature"):
		return locales.UpdateSignatureFailed()
	case strings.Contains(low, "timeout") || strings.Contains(low, "timed out"):
		return locales.UpdateNetworkTimeout()
	default:
		return locales.UpdateErrorDetail(uitext.Error(err))
	}
}

type noteKind int

const (
	noteParagraph noteKind = iota
	noteHeading
	noteBullet
)

type noteLine struct {
	kind noteKind
	text string
}

func parseReleaseNoteLines(md string) []noteLine {
	var out []noteLine
	for _, raw := range strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n") {
		s := strings.TrimSpace(raw)
		if s == "" || s == "---" || s == "***" {
			continue
		}
		kind := noteParagraph
		switch {
		case strings.HasPrefix(s, "#"):
			s = strings.TrimSpace(strings.TrimLeft(s, "#"))
			kind = noteHeading
		case strings.HasPrefix(s, "- ") || strings.HasPrefix(s, "* "):
			s = strings.TrimSpace(s[2:])
			kind = noteBullet
		case strings.HasPrefix(s, ">"):
			s = strings.TrimSpace(strings.TrimLeft(s, ">"))
		}
		s = strings.ReplaceAll(s, "**", "")
		s = strings.ReplaceAll(s, "`", "")
		if s != "" {
			out = append(out, noteLine{kind: kind, text: s})
		}
	}
	return out
}
