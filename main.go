package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/agentipc"
	"snipgo/internal/beautify"
	"snipgo/internal/capture"
	"snipgo/internal/capturediag"
	"snipgo/internal/cli"
	"snipgo/internal/config"
	"snipgo/internal/crop"
	"snipgo/internal/session"
	"snipgo/internal/store"
	"snipgo/internal/uitext"
	"snipgo/internal/videocap"
	"snipgo/locales"
)

const (
	appBundleID       = "app.snipgo"
	restoreShortcut   = "Shift+Alt+Cmd+2"
	unghostShortcut   = "Ctrl+Alt+Cmd+2"
	screenSettingsURL = "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture"
)

// app 是菜单栏里的 SnipGo。关窗不退出，只从菜单退出。
type app struct {
	clips               clipboardHistory
	agentServer         *agentipc.Server
	tray                *mygo.Tray
	session             *session.Session
	captureDiagnostics  capturediag.Recorder
	cfg                 config.Settings
	userDataDir         string
	picturesDir         string
	history             *store.HistoryStore
	shortcutErr         error
	ocrShortErr         error
	freezeShortEr       error
	pinShortErr         error
	histShortErr        error
	delayShortErr       error
	colorPickerShortErr error
	permDenied          bool
	alertShowing        atomic.Bool
	redacting           bool
	extraStatus         textMessage
	overlays            []*overlay
	lastOverlayIdx      int
	pins                []*pinWin
	closedPins          []closedPinRecord
	ocr                 *ocrWindow
	histWin             *historyWindow
	setWin              *settingsWindow
	recStudio           *recordStudio
	tplWin              *templateWindow
	colorToast          *colorToastWin
	paletteBarNotice    badgeState
	paletteNoticeText   string
	clipboardTextHook   func(string)
	savePNGHook         func([]byte, bool, func(string, error))
	lastTplOpts         beautify.TemplateOptions
	hasTplOpts          bool
	countdown           *countdownSession
	scrollCap           *scrollCaptureSession
	recording           *regionRecording
	snappingPin         bool
	upd                 *updateManager

	// 选区内文字批注临时编辑态
	textEditing bool
	textOverlay *overlay
	textEditIdx int
	textEditX   float64
	textEditY   float64
	textEditBuf string

	// 实时模式下给放大镜 / 马赛克 / 无痕擦除预览提供局部像素快照
	previewSnapGen     uint64
	previewSnapRect    image.Rectangle
	previewSnapPending image.Rectangle
	previewSnapImg     *image.NRGBA
	previewSnapBmp     *ui.Bitmap
	// previewSnapCancel 取消在途的预览快照采集（选区变化、隐藏选区或被自动脱敏快照取代时）。
	previewSnapCancel context.CancelFunc

	quitting bool
}

func main() {
	if len(os.Args) > 1 && cli.Known(os.Args[1]) {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		version := buildVersion
		if version == "" {
			version = defaultAppVersion
		}
		code := cli.Run(ctx, os.Args[1:], version, exportAgentGIF, os.Stdout, os.Stderr)
		stop()
		os.Exit(code)
	}
	if len(os.Args) == 2 && os.Args[1] == "--check-recorder" {
		helperArch, err := videocap.CheckRecorder()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("Recorder created: host=%s helper=%s\n", runtime.GOARCH, helperArch)
		return
	}
	initLogFile()
	a := &app{}
	mygo.App.SetName("SnipGo")
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if a.recording != nil && !e.SessionEnding {
			e.PreventDefault()
			a.endRecording(false)
			return
		}
		a.quitting = true
		a.clips.stop()
		a.stopAgentServer()
		if a.session != nil {
			a.session.Cancel()
		}
		a.stopCountdown()
		a.stopScrollCapture()
		a.shutdownUpdater()
		a.closeOCRWindow()
		a.closeHistoryWindow()
		a.closeSettingsWindow()
		a.closeTemplateWindow()
		a.closeRecordStudio()
		a.closeColorToast()
		a.closeAllPins()
		cleanupAllDragTempFiles()
		mygo.GlobalShortcut.UnregisterAll()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		if a.tray != nil {
			a.tray.Destroy()
		}
	})
	mygo.App.WhenReady(a.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *app) ready() {
	go pruneOldRecordings()
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil {
		a.userDataDir = dir
	} else if home, err := os.UserHomeDir(); err == nil {
		a.userDataDir = filepath.Join(home, "Library", "Application Support", "SnipGo")
	}
	if pDir, err := mygo.App.Path(mygo.PathPictures); err == nil {
		a.picturesDir = pDir
	}
	cfg, cfgErr := config.LoadChecked(a.userDataDir, a.picturesDir)
	a.cfg = cfg
	if cfgErr != nil {
		log.Printf("load settings: %v", cfgErr)
		a.extraStatus = locales.SettingsRecovered
	}
	a.cfg.OpenAtLogin = mygo.App.OpenAtLogin()
	a.applyThemeLive(a.cfg)
	mygo.Theme.OnUpdated(func() {
		if a.cfg.ThemeAppearance == "" || a.cfg.ThemeAppearance == "system" {
			a.applyThemeLive(a.cfg)
		}
	})
	if a.userDataDir != "" {
		if st, err := store.Open(a.userDataDir, store.DefaultMaxEntries); err == nil {
			a.history = st
		}
	}

	a.syncClipboard()
	a.syncAgentServer()
	a.syncCaptureDiagnostics()
	a.session = &session.Session{
		Allowed:                   a.allowCapture,
		CaptureDiagnostics:        &a.captureDiagnostics,
		DiagnosticWindows:         capture.DiagnosticWindows,
		Live:                      a.liveSnapshot,
		KeepStartupFrame:          func() bool { return a.cfg.KeepStartupFrame },
		OnStartupFrameUnavailable: func() { a.showActionToast(locales.StartupFrameUnavailable()) },
		CaptureRect:               a.captureRect,
		PreviewFrame:              a.previewFrame,
		CaptureWindow:             a.captureWindow,
		Capture:                   a.captureFrozen,
		Clip:                      sysClip{},
		UI:                        a,
		OnOutput:                  a.recordHistory,
		OnCutout:                  a.cutoutSelection,
		OnTemplate:                a.openTemplateWindow,
		OnSaveAs:                  a.SavePNGAs,
		OnColorCopied:             a.showColorToast,
		OnRulerCopied:             func(txt string) { a.showActionToast(locales.CopiedValue(txt)) },
		OnPalettePinned:           a.showPalettePin,
		OnMain:                    mygo.RunOnMain,
	}
	a.syncSessionColorFormat()
	a.session.OnColorFormatChanged = func(f beautify.ColorFormat) {
		key := beautify.ColorFormatKey(f)
		if a.cfg.ColorFormat == key {
			return
		}
		a.cfg.ColorFormat = key
		if a.userDataDir != "" {
			if err := config.Save(a.userDataDir, a.cfg); err != nil {
				log.Printf("save settings (color format): %v", err)
			}
		}
		if a.setWin != nil {
			a.setWin.draft.ColorFormat = key
			a.setWin.draftChanged()
		}
	}
	var err error
	a.tray, err = mygo.NewTray(mygo.TrayOptions{
		ID:             "snipgo",
		Icon:           trayIcon(),
		IconIsTemplate: true,
		ToolTip:        "SnipGo",
	})
	if err != nil {
		log.Fatal(err)
	}
	a.tray.SetAccessibilityLabel("SnipGo")
	a.registerAllShortcuts()
	a.refreshMenu()
	mygo.App.OnLocaleChanged(func(string) { a.localeChanged() })
	a.initUpdater()
	if !capture.HasPermission() {
		go func() { _ = capture.RequestPermission() }()
	}
}

func (a *app) registerAllShortcuts() {
	if !mygo.App.IsReady() {
		return
	}
	mygo.GlobalShortcut.UnregisterAll()
	a.shortcutErr = mygo.GlobalShortcut.Register(a.cfg.SnipShortcut, func() {
		if a.recording != nil {
			a.endRecording(false)
			return
		}
		a.extraStatus = nil
		a.session.StartLive()
	})
	a.ocrShortErr = mygo.GlobalShortcut.Register(a.cfg.OCRShortcut, func() {
		a.extraStatus = nil
		a.session.StartLiveOCR()
	})
	a.freezeShortEr = mygo.GlobalShortcut.Register(a.cfg.FreezeShortcut, func() {
		a.extraStatus = nil
		a.session.StartFrozen()
	})
	a.pinShortErr = mygo.GlobalShortcut.Register(a.cfg.PinShortcut, a.PasteClipboardPin)
	a.histShortErr = mygo.GlobalShortcut.Register(a.cfg.HistoryShortcut, a.toggleHistoryWindow)
	a.delayShortErr = mygo.GlobalShortcut.Register(a.cfg.DelayShortcut, func() {
		a.startDelayedCapture(a.cfg.DelaySeconds)
	})
	a.colorPickerShortErr = mygo.GlobalShortcut.Register(a.cfg.ColorPickerShortcut, func() {
		a.extraStatus = nil
		a.session.StartColorPicker()
	})
	_ = mygo.GlobalShortcut.Register(restoreShortcut, a.RestoreLastPin)
	_ = mygo.GlobalShortcut.Register(unghostShortcut, a.restorePassthroughPins)
}

func (a *app) captureDiagnosticsPath() string {
	if a.userDataDir == "" {
		return ""
	}
	return filepath.Join(a.userDataDir, capturediag.Filename)
}

func (a *app) syncCaptureDiagnostics() {
	a.captureDiagnostics.SetEnabled(a.captureDiagnosticsPath(), a.cfg.CaptureDiagnostics)
}

func (a *app) syncSessionColorFormat() {
	if a.session != nil {
		a.session.SetColorFormat(beautify.ParseColorFormat(a.cfg.ColorFormat))
	}
}

func (a *app) shortcutError(id string) error {
	switch id {
	case "snip":
		return a.shortcutErr
	case "ocr":
		return a.ocrShortErr
	case "freeze":
		return a.freezeShortEr
	case "delay":
		return a.delayShortErr
	case "colorpicker":
		return a.colorPickerShortErr
	case "pin":
		return a.pinShortErr
	case "history":
		return a.histShortErr
	default:
		return nil
	}
}

func (a *app) currentDisplays() ([]capture.Display, error) {
	list := mygo.Screen.Displays()
	displays := make([]capture.Display, 0, len(list))
	for _, d := range list {
		b := d.Bounds
		if b.Width <= 0 || b.Height <= 0 || d.ScaleFactor <= 0 {
			return nil, uitext.WithText(fmt.Errorf("显示器 %d 的尺寸无效", d.ID), func() string { return locales.CaptureDisplaySize(int(d.ID)) })
		}
		displays = append(displays, capture.Display{
			ID:     d.ID,
			Bounds: image.Rect(b.X, b.Y, b.X+b.Width, b.Y+b.Height),
			Scale:  d.ScaleFactor,
		})
	}
	return displays, nil
}

func toWinTargets(infos []capture.WindowInfo) ([]image.Rectangle, []session.WinTarget) {
	rects := make([]image.Rectangle, len(infos))
	targets := make([]session.WinTarget, len(infos))
	for i, wi := range infos {
		rects[i] = wi.Bounds
		targets[i] = session.WinTarget{ID: wi.ID, Bounds: wi.Bounds}
	}
	return rects, targets
}

func (a *app) liveSnapshot() (session.Snapshot, error) {
	displays, err := a.currentDisplays()
	if err != nil {
		return session.Snapshot{}, err
	}
	frames := make([]crop.Screen, len(displays))
	for i, d := range displays {
		frames[i] = crop.Screen{Bounds: d.Bounds, Scale: d.Scale}
	}
	cur := mygo.Screen.CursorScreenPoint()
	frontInfo, winInfos := capture.VisibleWindowInfos(image.Pt(cur.X, cur.Y), displays, overlayTitle)
	rects, targets := toWinTargets(winInfos)
	hasMenu := false
	for _, w := range winInfos {
		if w.PopupMenu {
			hasMenu = true
			break
		}
	}
	return session.Snapshot{
		HasPopupMenu: hasMenu,
		Frames:       frames,
		FrontWindow:  frontInfo.Bounds,
		FrontWinID:   frontInfo.ID,
		Windows:      rects,
		WindowInfos:  targets,
	}, nil
}

func (a *app) captureRect(ctx context.Context, sel image.Rectangle) (*image.NRGBA, error) {
	var displays []capture.Display
	var dispErr error
	done := make(chan struct{})
	mygo.RunOnMain(func() {
		displays, dispErr = a.currentDisplays()
		close(done)
	})
	select {
	case <-done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if dispErr != nil {
		return nil, dispErr
	}
	img, err := capture.GrabRect(ctx, displays, sel, overlayTitle)
	a.trackPerm(err)
	return img, err
}

func (a *app) captureWindow(ctx context.Context, winID uint32, scale float64) (*image.NRGBA, error) {
	img, err := capture.GrabWindow(ctx, winID, scale)
	a.trackPerm(err)
	return img, err
}

func (a *app) captureFrozen(ctx context.Context) (session.Snapshot, error) {
	var displays []capture.Display
	var cursor mygo.Point
	var dispErr error
	done := make(chan struct{})
	mygo.RunOnMain(func() {
		displays, dispErr = a.currentDisplays()
		cursor = mygo.Screen.CursorScreenPoint()
		close(done)
	})
	select {
	case <-done:
	case <-ctx.Done():
		return session.Snapshot{}, ctx.Err()
	}
	if dispErr != nil {
		return session.Snapshot{}, dispErr
	}
	frontInfo, winInfos := capture.VisibleWindowInfos(image.Pt(cursor.X, cursor.Y), displays, overlayTitle)
	rects, targets := toWinTargets(winInfos)
	frames, err := capture.Grab(ctx, displays, overlayTitle)
	a.trackPerm(err)
	if err != nil {
		return session.Snapshot{}, err
	}
	return session.Snapshot{
		Frames:      frames,
		FrontWindow: frontInfo.Bounds,
		FrontWinID:  frontInfo.ID,
		Windows:     rects,
		WindowInfos: targets,
	}, nil
}

func initLogFile() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	dir := filepath.Join(home, "Library", "Logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	logPath := filepath.Join(dir, "SnipGo.log")
	rotateLogIfLarge(logPath, maxLogBytes)
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	log.Printf("SnipGo starting (pid=%d)", os.Getpid())
}

// deferUI 把会关闭蒙层窗口或创建贴图窗口的操作放到当前 ui.View 渲染帧结束后的下一轮主循环执行。
func (a *app) deferUI(fn func()) {
	if len(a.overlays) > 0 && a.overlays[0].win == nil {
		fn()
		return
	}
	go mygo.RunOnMain(fn)
}

func (a *app) trackPerm(err error) {
	if err != nil {
		// 长截图每 160ms 重试一次，相同错误限流，避免日志刷屏。
		if ok, suppressed := captureErrLog.Allow(err.Error()); ok {
			if suppressed > 0 {
				log.Printf("capture error: (上一条相同错误已重复 %d 次)", suppressed)
			}
			log.Printf("capture error: %v", err)
		}
		if errors.Is(err, capture.ErrPermissionDenied) {
			go a.promptPermission()
		}
		return
	}
	mygo.RunOnMain(func() {
		if a.permDenied {
			a.permDenied = false
			a.refreshMenu()
		}
	})
}

// permissionPromptOptions 是屏幕录制权限提示：同时照顾「从未授权」和「签名变化后旧授权失效」两种情况。
func permissionPromptOptions() mygo.MessageOptions {
	return mygo.MessageOptions{
		Title:         locales.ScreenPermissionTitle(),
		Message:       locales.ScreenPermissionMessage(),
		Detail:        locales.ScreenPermissionDetail(),
		Buttons:       []string{locales.ScreenPermissionReset(), locales.ScreenPermissionRelaunch(), locales.Cancel()},
		DefaultButton: 0,
		CancelButton:  2,
	}
}

func (a *app) promptPermission() {
	if !a.alertShowing.CompareAndSwap(false, true) {
		return
	}
	defer a.alertShowing.Store(false)

	mygo.RunOnMain(func() {
		a.permDenied = true
		a.refreshMenu()
	})
	mygo.App.Focus()
	res, err := mygo.Dialog.Message(permissionPromptOptions())
	if err != nil {
		return
	}
	switch res.Button {
	case 0:
		if runtime.GOOS == "darwin" {
			if out, resetErr := exec.Command("/usr/bin/tccutil", "reset", "ScreenCapture", appBundleID).CombinedOutput(); resetErr != nil {
				log.Printf("tccutil reset failed: %v (%s)", resetErr, string(out))
			} else {
				log.Printf("tccutil reset ScreenCapture %s succeeded", appBundleID)
			}
		}
		_ = capture.RequestPermission()
		_ = mygo.Shell.OpenExternal(screenSettingsURL)
		mygo.App.Focus()
		next, nextErr := mygo.Dialog.Message(mygo.MessageOptions{
			Title:         locales.ScreenPermissionRestartTitle(),
			Message:       locales.ScreenPermissionResetDone(),
			Detail:        locales.ScreenPermissionEnableHint(),
			Buttons:       []string{locales.RestartSnipGo(), locales.Later()},
			DefaultButton: 0,
			CancelButton:  1,
		})
		if nextErr == nil && next.Button == 0 {
			mygo.App.Relaunch()
		}
	case 1:
		mygo.App.Relaunch()
	}
}

func (a *app) showErrorAlert(title, detail string) {
	if !a.alertShowing.CompareAndSwap(false, true) {
		return
	}
	defer a.alertShowing.Store(false)
	mygo.App.Focus()
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Title:   title,
		Message: detail,
		Buttons: []string{locales.Ok()},
	})
}

// showAbortedAlert 在实时采集失败且保留了选区时，让用户选择恢复重试或放弃。
func (a *app) showAbortedAlert(msg string) {
	if !a.alertShowing.CompareAndSwap(false, true) {
		return
	}
	defer a.alertShowing.Store(false)
	mygo.App.Focus()
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Title:         locales.CaptureOrPinFailed(),
		Message:       msg,
		Detail:        locales.CaptureSelectionRetained(),
		Buttons:       []string{locales.RestoreCaptureRetry(), locales.Discard()},
		DefaultButton: 0,
		CancelButton:  1,
	})
	// 对话框出错时保留快照，仍可从菜单栏恢复。
	if err != nil {
		return
	}
	mygo.RunOnMain(func() {
		if res.Button == 0 {
			if !a.session.RestoreAborted() {
				a.session.DiscardAborted()
				a.extraStatus = locales.RestoreSelectionFailed
			}
		} else {
			a.session.DiscardAborted()
		}
		a.refreshMenu()
	})
}

func (a *app) SetStatus(msg string) {
	if msg != "" {
		log.Printf("session status: %s", msg)
		if a.session == nil || !errors.Is(a.session.StatusError(), capture.ErrPermissionDenied) {
			if a.session != nil && a.session.HasAborted() {
				go a.showAbortedAlert(msg)
			} else {
				go a.showErrorAlert(locales.CaptureOrPinFailed(), msg)
			}
		}
	}
	a.extraStatus = nil
	a.refreshMenu()
}

func (a *app) refreshMenu() {
	if a.tray != nil && a.session != nil {
		a.tray.SetMenu(mygo.NewMenu(a.trayMenuItems()))
	}
}

func (a *app) trayMenuItems() []*mygo.MenuItem {
	snipAcc := a.cfg.SnipShortcut
	if a.shortcutErr != nil {
		snipAcc = ""
	}
	ocrAcc := a.cfg.OCRShortcut
	if a.ocrShortErr != nil {
		ocrAcc = ""
	}
	freezeAcc := a.cfg.FreezeShortcut
	if a.freezeShortEr != nil {
		freezeAcc = ""
	}
	pinAcc := a.cfg.PinShortcut
	if a.pinShortErr != nil {
		pinAcc = ""
	}
	histAcc := a.cfg.HistoryShortcut
	if a.histShortErr != nil {
		histAcc = ""
	}
	delayAcc := a.cfg.DelayShortcut
	if a.delayShortErr != nil {
		delayAcc = ""
	}
	colorPickerAcc := a.cfg.ColorPickerShortcut
	if a.colorPickerShortErr != nil {
		colorPickerAcc = ""
	}
	delaySec := a.cfg.DelaySeconds
	if delaySec <= 0 {
		delaySec = 3
	}
	var histBadge string
	historyLabel := locales.RecentHistory()
	if a.defaultHistoryPage() == historyTimeline {
		historyLabel = locales.ClipCombinedHistory()
	} else if a.history != nil && a.history.Count() > 0 {
		histBadge = strconv.Itoa(a.history.Count())
	}

	items := []*mygo.MenuItem{
		{
			Label:       locales.RegionCapture(),
			Accelerator: snipAcc,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.extraStatus = nil
				a.session.StartLiveFromMenu()
			},
		},
		{
			Label:       locales.ScreenshotOCR(),
			Accelerator: ocrAcc,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.extraStatus = nil
				a.session.StartLiveOCRFromMenu()
			},
		},
		{
			Label:       locales.FreezeCaptureRuler(),
			Accelerator: freezeAcc,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.extraStatus = nil
				a.session.StartFrozenFromMenu()
			},
		},
		{
			Label:       locales.ScreenColorPicker(),
			Accelerator: colorPickerAcc,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.extraStatus = nil
				a.session.StartColorPickerFromMenu()
			},
		},
		{
			Label:       locales.DelayedCaptureMenu(delaySec),
			Accelerator: delayAcc,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.startDelayedCapture(delaySec)
			},
		},
		mygo.Separator(),
		{
			Label:       locales.PinFromClipboard(),
			Accelerator: pinAcc,
			Click:       func(*mygo.MenuItem, *mygo.Window) { a.PasteClipboardPin() },
		},
		{
			Label: locales.ClipHistory(),
			Click: func(*mygo.MenuItem, *mygo.Window) { a.openHistoryWindow(historyClipboard) },
		},
		{
			Label:       historyLabel,
			Accelerator: histAcc,
			Badge:       histBadge,
			Click:       func(*mygo.MenuItem, *mygo.Window) { a.openHistoryWindow(a.defaultHistoryPage()) },
		},
	}
	if ghostN := a.passthroughPinCount(); ghostN > 0 {
		items = append(items, &mygo.MenuItem{
			Label:       locales.RestorePinInteraction(),
			Accelerator: unghostShortcut,
			Badge:       strconv.Itoa(ghostN),
			Click:       func(*mygo.MenuItem, *mygo.Window) { a.restorePassthroughPins() },
		})
	}
	if len(a.closedPins) > 0 {
		items = append(items, &mygo.MenuItem{
			Label:       locales.RestoreClosedPin(),
			Accelerator: restoreShortcut,
			Badge:       strconv.Itoa(len(a.closedPins)),
			Click:       func(*mygo.MenuItem, *mygo.Window) { a.RestoreLastPin() },
		})
	}
	if len(a.pins) > 0 {
		items = append(items, &mygo.MenuItem{
			Label: locales.CloseAllPins(),
			Badge: strconv.Itoa(len(a.pins)),
			Click: func(*mygo.MenuItem, *mygo.Window) { a.closeAllPins() },
		})
	}
	if a.session.HasAborted() {
		items = append(items, &mygo.MenuItem{
			Label: locales.RestoreAbortedWithCount(a.session.AbortedItemCount()),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if !a.session.RestoreAborted() {
					a.session.DiscardAborted()
					a.extraStatus = locales.RestoreSelectionFailed
					a.refreshMenu()
				}
			},
		})
	}
	status := a.session.Status()
	if status == "" {
		status = a.extraStatus.Text()
	}
	if status != "" {
		items = append(items, &mygo.MenuItem{Label: status, Disabled: true})
	}
	var conflictLabels []string
	for _, def := range shortcutDefs {
		if a.shortcutError(def.id) != nil {
			conflictLabels = append(conflictLabels, def.label())
		}
	}
	if len(conflictLabels) > 0 {
		items = append(items, &mygo.MenuItem{Label: locales.ShortcutConflicts(strings.Join(conflictLabels, locales.ListSeparator())), Disabled: true})
	}
	if a.permDenied {
		items = append(items,
			&mygo.MenuItem{
				Label: locales.RequestScreenPermissionMenu(),
				Click: func(*mygo.MenuItem, *mygo.Window) {
					go a.promptPermission()
				},
			},
			&mygo.MenuItem{
				Label: locales.RestartSnipGo(),
				Click: func(*mygo.MenuItem, *mygo.Window) {
					mygo.App.Relaunch()
				},
			},
		)
	}
	items = append(items, mygo.Separator())
	if a.upd != nil && a.upd.stagedVersion != "" {
		items = append(items, &mygo.MenuItem{
			Label: locales.RestartAndUpdate(formatVersion(a.upd.stagedVersion)),
			Badge: locales.Ready(),
			Click: func(*mygo.MenuItem, *mygo.Window) { a.openUpdateWindow() },
		})
	} else if rel := a.availableUpdate(); rel != nil {
		items = append(items, &mygo.MenuItem{
			Label: locales.NewVersionMenu(formatVersion(rel.Version)),
			Badge: locales.New(),
			Click: func(*mygo.MenuItem, *mygo.Window) { a.openUpdateWindow() },
		})
	}
	items = append(items,
		&mygo.MenuItem{
			Label: locales.CheckUpdatesMenu(),
			Click: func(*mygo.MenuItem, *mygo.Window) { a.checkForUpdates(true) },
		},
		&mygo.MenuItem{
			Label:       locales.PreferencesMenu(),
			Accelerator: "Cmd+,",
			Click:       func(*mygo.MenuItem, *mygo.Window) { a.openSettingsWindow() },
		},
		&mygo.MenuItem{Label: locales.Quit(), Role: mygo.RoleQuit},
	)
	if r := a.recording; r != nil {
		items = append(r.menu(a), items...)
	}
	return items
}

type sysClip struct{}

func (sysClip) WritePNG(b []byte) error {
	return mygo.Clipboard.WriteImage(b)
}

func (sysClip) WriteText(s string) {
	mygo.Clipboard.WriteText(s)
}

func (a *app) applyThemeLive(cfg config.Settings) {
	st := themeStateFromConfig(cfg)
	setActiveTheme(st)
	if a.recStudio != nil {
		applyContentTheme(a.recStudio.win, st)
	}
	if a.recording != nil {
		applyWindowTheme(a.recording.ctrl, st)
	}
	if a.tplWin != nil {
		applyContentTheme(a.tplWin.win, st)
	}
	if a.setWin != nil {
		applyContentTheme(a.setWin.win, st)
	}
	if a.histWin != nil {
		applyContentTheme(a.histWin.win, st)
	}
	if a.ocr != nil {
		applyContentTheme(a.ocr.win, st)
	}
	if a.upd != nil {
		applyContentTheme(a.upd.win, st)
	}
	if a.scrollCap != nil {
		applyWindowTheme(a.scrollCap.ctrlWin, st)
	}
	if a.countdown != nil {
		applyWindowTheme(a.countdown.win, st)
	}
	if a.colorToast != nil {
		applyWindowAppearance(a.colorToast.win, st.Appearance)
	}
	for _, o := range a.overlays {
		if o != nil && o.win != nil && !o.win.IsDestroyed() {
			applyWindowAppearance(o.win, st.Appearance)
		}
	}
	for _, p := range a.pins {
		if p != nil && p.win != nil && !p.win.IsDestroyed() {
			applyWindowAppearance(p.win, st.Appearance)
		}
	}
}

// trayIcon 绘制 36×36 (@2x) 抗锯齿纯黑模板取景框图标（圆角 L 形四角 + 中心对焦点）。macOS 会按模板自动适配深/浅菜单栏着色。
func trayIcon() []byte {
	const (
		size       = 36
		center     = 17.5
		midHalf    = 11.2 // stroke centerline: outer edge = 11.2 + 1.4 = 12.6
		rMid       = 3.8  // outer corner radius = 3.8 + 1.4 = 5.2px
		gap        = 4.2
		halfStroke = 1.4 // 2.8px stroke width
		dotRadius  = 2.6
	)
	cx0 := midHalf - rMid
	distSeg := func(px, py, ax, ay, bx, by float64) float64 {
		vx, vy := bx-ax, by-ay
		wx, wy := px-ax, py-ay
		l2 := vx*vx + vy*vy
		if l2 <= 0 {
			return math.Hypot(wx, wy)
		}
		t := max(0.0, min(1.0, (wx*vx+wy*vy)/l2))
		return math.Hypot(px-(ax+t*vx), py-(ay+t*vy))
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			ax := math.Abs(float64(x) - center)
			ay := math.Abs(float64(y) - center)

			dH := distSeg(ax, ay, gap, midHalf, cx0, midHalf)
			dV := distSeg(ax, ay, midHalf, gap, midHalf, cx0)
			var dArc float64
			if ax >= cx0 && ay >= cx0 {
				dArc = math.Abs(math.Hypot(ax-cx0, ay-cx0) - rMid)
			} else {
				dArc = min(math.Hypot(ax-cx0, ay-midHalf), math.Hypot(ax-midHalf, ay-cx0))
			}
			dBracket := min(dH, min(dV, dArc)) - halfStroke
			dDot := math.Hypot(ax, ay) - dotRadius
			d := min(dBracket, dDot)

			cov := max(0.0, min(1.0, 0.5-d/1.1))
			if cov > 0 {
				img.SetNRGBA(x, y, color.NRGBA{A: uint8(math.Round(cov * 255))})
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// previewFrame 返回与选区一致的预览像素快照，供确认时按「所见即所得」渲染打码/擦除/放大镜。
func (a *app) previewFrame(sel image.Rectangle) (*image.NRGBA, bool) {
	if a.previewSnapImg == nil || a.previewSnapRect.Empty() || a.previewSnapRect != sel.Canon() {
		return nil, false
	}
	return a.previewSnapImg, true
}
