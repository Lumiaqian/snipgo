package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/Lumiaqian/mygo-ui-sdk/uitest"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/annotate"
	"snipgo/internal/beautify"
	"snipgo/internal/config"
	"snipgo/internal/crop"
	"snipgo/internal/scrollcap"
	"snipgo/internal/session"
	"snipgo/internal/store"
	"snipgo/internal/vision"
	"snipgo/locales"
)

func makeTestSampleImage(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{R: 48, G: 112, B: 210, A: 255})
		}
	}
	return img
}

func TestUITestPilotOverlayToolbarAgentReady(t *testing.T) {
	a := &app{}
	o := &overlay{bounds: image.Rect(0, 0, 1440, 900), index: 0}
	a.overlays = []*overlay{o}
	sel := image.Rect(200, 160, 960, 520)
	a.session = &session.Session{
		Live: func() (session.Snapshot, error) {
			return session.Snapshot{
				Frames:      []crop.Screen{{Bounds: o.bounds, Scale: 2}},
				FrontWindow: sel,
				FrontWinID:  42,
				Windows:     []image.Rectangle{sel},
				WindowInfos: []session.WinTarget{{ID: 42, Bounds: sel}},
			}, nil
		},
		CaptureWindow: func(_ context.Context, _ uint32, _ float64) (*image.NRGBA, error) {
			return image.NewNRGBA(image.Rect(0, 0, 100, 100)), nil
		},
		UI: testOCRUI{},
	}
	a.session.StartLive()
	a.session.InitCursor(500, 300)

	tt := ui.NewTester(a.selectionView(o), 1440, 900)
	tt.Frame()
	tt.ClickAt(ui.Point{X: 500, Y: 300})
	tt.Frame()

	tt.SetPreferences(ui.Preferences{TextScale: 1.5})
	tt.Frame()
	bar, ok := tt.AccessNamed("标注工具栏")
	if !ok {
		t.Fatal("missing toolbar")
	}
	copyButton, ok := tt.AccessNamed("复制")
	if !ok {
		t.Fatal("missing copy button")
	}
	if copyButton.Bounds.Y < bar.Bounds.Y || copyButton.Bounds.Y+copyButton.Bounds.H > bar.Bounds.Y+bar.Bounds.H {
		t.Fatalf("scaled copy button %+v exceeds toolbar %+v", copyButton.Bounds, bar.Bounds)
	}
	tt.SetPreferences(ui.Preferences{TextScale: 1})
	tt.Frame()
	walkThemes(t, tt, "toolbar")
	// Click 放大 to activate loupe tool and open the style sub-toolbar.
	if err := tt.Click("放大"); err != nil {
		t.Fatalf("click 放大: %v", err)
	}
	tt.Frame()
	if a.session.Annotations().Tool != annotate.ToolLoupe {
		t.Fatalf("expected ToolLoupe after clicking 放大, got %v", a.session.Annotations().Tool)
	}
	if !tt.Focused("放大") {
		t.Fatalf("expected 放大 to keep focus while sub-bar is shown")
	}

	opts := uitest.AuditOptions{
		RequiredLabels: []string{"标注工具栏", "标注样式栏"},
		RequiredInteractive: []string{
			"框", "圆", "箭头", "放大", "录屏", "撤销", "识图", "贴图", "保存", "取消", "复制",
			"颜色 1", "细", "中", "粗", "2×", "2.5×", "3×", "4×",
		},
		RequireFocusable: true,
	}
	uitest.AssertAgentReady(t, tt, opts)

	// Verify active toggle and swatch radio roles are exposed to assistive tech / agents.
	loupeInfo, ok := tt.AccessNamed("放大")
	if !ok || loupeInfo.Role != ui.RoleToggleButton || !loupeInfo.Checked || !loupeInfo.Focusable {
		t.Fatalf("放大 access info=%+v ok=%v, want focusable checked RoleToggleButton", loupeInfo, ok)
	}
	colorInfo, ok := tt.AccessNamed("颜色 1")
	if !ok || colorInfo.Role != ui.RoleRadio || !colorInfo.Focusable {
		t.Fatalf("颜色 1 access info=%+v ok=%v, want focusable RoleRadio", colorInfo, ok)
	}

	// The recording action belongs to the same roving-focus toolbar as the other tools.
	for i := 0; i < len(tt.AccessAll()) && !tt.Focused("录屏"); i++ {
		tt.Key(0, ui.KeyRight)
	}
	if !tt.Focused("录屏") {
		t.Fatal("recording action unreachable by toolbar arrow navigation")
	}

	// Verify single-click agent/accessibility driving works on every sub-bar control.
	if err := tt.Click("颜色 2"); err != nil {
		t.Fatalf("click 颜色 2: %v", err)
	}
	if a.session.Annotations().Color != annotate.Palette[1] {
		t.Fatalf("expected Color=Palette[1], got %+v", a.session.Annotations().Color)
	}
	if info, ok := tt.AccessNamed("颜色 2"); !ok || !info.Checked || !info.Focused {
		t.Fatalf("颜色 2 should report Checked=true Focused=true after single click: ok=%v info=%+v", ok, info)
	}

	if err := tt.Click("粗"); err != nil {
		t.Fatalf("click 粗: %v", err)
	}
	if a.session.Annotations().Stroke != 6.0 {
		t.Fatalf("expected Stroke=6.0, got %v", a.session.Annotations().Stroke)
	}

	if err := tt.Click("3×"); err != nil {
		t.Fatalf("click 3×: %v", err)
	}
	if a.session.Annotations().LoupeZoom != 3.0 {
		t.Fatalf("expected LoupeZoom=3.0, got %v", a.session.Annotations().LoupeZoom)
	}

	uitest.AssertThemeParity(t, tt, opts)
}

func TestLiquidSwitchAccessibleAndKeyboardToggle(t *testing.T) {
	on := ui.NewSignal(false)
	changes := 0
	tt := ui.NewTester(func() {
		withAppTheme(func() {
			ui.Column().Style(style.Padding(16)).Children(func() {
				tahoe.Switch("demo", on, "启用快存").OnChange(func() { changes++ })
			})
		})
	}, 360, 80)

	opts := uitest.AuditOptions{
		RequiredInteractive: []string{"启用快存"},
		RequireFocusable:    true,
	}
	uitest.AssertAgentReady(t, tt, opts)

	info, ok := tt.AccessNamed("启用快存")
	if !ok || info.Role != ui.RoleSwitch || info.Checked || !info.Focusable {
		t.Fatalf("initial switch info=%+v ok=%v, want unchecked focusable RoleSwitch", info, ok)
	}

	if err := tt.Click("启用快存"); err != nil {
		t.Fatalf("click switch: %v", err)
	}
	tt.Frame()
	if !on.Peek() || changes != 1 {
		t.Fatalf("after click: on=%v changes=%d, want true 1", on.Peek(), changes)
	}
	if info, ok := tt.AccessNamed("启用快存"); !ok || !info.Checked {
		t.Fatalf("after click: checked=%v ok=%v, want true", info.Checked, ok)
	}

	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if on.Peek() || changes != 2 {
		t.Fatalf("after Space: on=%v changes=%d, want false 2", on.Peek(), changes)
	}
}

func TestAgentReadySettingsAllTabs(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default(dir)
	cfg.SkippedVersion = "0.1.9"
	a := &app{
		userDataDir: dir,
		picturesDir: dir,
		cfg:         cfg,
	}
	sw := &settingsWindow{draft: cfg}

	tt := ui.NewTester(func() {
		a.paintSettingsView(sw)
	}, settingsWinW, settingsWinH)

	// Tab 0: 外观与主题
	tab0Opts := uitest.AuditOptions{
		RequiredInteractive: []string{
			"外观", "快捷键", "通用",
			"跟随系统", "浅色", "深色", "清透", "标准", "浓磨砂",
			"自动", "海湾蓝", "恢复默认", "完成",
		},
		RequireFocusable: true,
	}
	uitest.AssertAgentReady(t, tt, tab0Opts)
	uitest.AssertThemeParity(t, tt, tab0Opts)

	if err := tt.Click("海湾蓝"); err != nil {
		t.Fatalf("click 海湾蓝: %v", err)
	}
	tt.Frame()
	if sw.draft.AccentColor != "blue" {
		t.Fatalf("expected AccentColor=blue, got %q", sw.draft.AccentColor)
	}
	if info, ok := tt.AccessNamed("海湾蓝"); !ok || info.Role != ui.RoleRadio || !info.Checked {
		t.Fatalf("海湾蓝 access info=%+v ok=%v, want checked RoleRadio", info, ok)
	}

	// Tab 1: 全局快捷键（含重置与录制态）
	sw.draft.SnipShortcut = "Shift+Cmd+9"
	sw.draftChanged()
	if err := tt.Click(locales.Shortcuts()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tab1Opts := uitest.AuditOptions{
		RequiredInteractive: []string{
			"重置区域截图快捷键", "录制区域截图", "录制截图识图 (OCR)", "录制屏幕取色器", "恢复默认", "完成",
		},
		RequireFocusable: true,
	}
	uitest.AssertAgentReady(t, tt, tab1Opts)
	uitest.AssertThemeParity(t, tt, tab1Opts)

	a.startShortcutRecording(sw, "snip")
	tt.Frame()
	recOpts := uitest.AuditOptions{
		RequiredInteractive: []string{"录制区域截图快捷键", "完成"},
		RequireFocusable:    true,
	}
	uitest.AssertAgentReady(t, tt, recOpts)
	a.stopShortcutRecording(sw, true)

	// Tab 2: 通用与更新
	if err := tt.Click(locales.General()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tab2Opts := uitest.AuditOptions{
		RequiredInteractive: []string{locales.Language(), locales.OpenAtLogin(), locales.QuickSaveSwitch(),
			locales.CopyOnSaveSwitch(), locales.ChangeDirectory(), locales.SaveHistorySwitch(), locales.RestoreDefaults(), locales.Done()},
		RequireFocusable: true,
	}
	uitest.AssertAgentReady(t, tt, tab2Opts)
	uitest.AssertThemeParity(t, tt, tab2Opts)
	scroll := ui.Point{X: settingsWinW / 2, Y: settingsWinH / 2}
	for _, label := range []string{locales.KeepStartupFrame(), locales.CaptureDiagnostics(), locales.OpenCaptureDiagnosticsFolder(), locales.Seconds(3), locales.Seconds(5), locales.Seconds(10),
		"HEX", "RGB", "OKLCH", "Tailwind", locales.AgentConsentSwitch(), locales.InstallCLI(), locales.CheckForUpdates(), locales.ClearSkipped()} {
		revealUIControl(t, tt, scroll, label)
	}
	if dir := os.Getenv("SNIPGO_PREVIEW_DIR"); dir != "" {
		for _, dark := range []bool{false, true} {
			tt.SetDark(dark)
			tt.Advance(time.Second)
			tt.Frame()
			name := "agent-cli-light.png"
			if dark {
				name = "agent-cli-dark.png"
			}
			savePNGFile(t, filepath.Join(dir, name), tt.Image())
		}
	}
}

// revealUIControl scrolls a content viewport until a named control is fully
// visible. Test the wheel path, including the outer ScrollBody gutter.
func revealUIControl(t *testing.T, tt *ui.Tester, scroll ui.Point, label string) ui.AccessInfo {
	t.Helper()
	for i := 0; i < 12; i++ {
		seen, found := tt.AccessNamed(label)
		for _, node := range tt.Access().Nodes {
			if node.Label != label || seen.Role != node.Role {
				continue
			}
			if found && !seen.Offscreen && seen.Bounds.W > 1 && seen.Bounds.H > 1 &&
				seen.Bounds.W+.9 >= float32(node.Bounds.W) && seen.Bounds.H+.9 >= float32(node.Bounds.H) {
				return seen
			}
			direction := float32(160)
			if float32(node.Bounds.Y) < scroll.Y {
				direction = -direction
			}
			tt.Scroll(scroll, 0, direction)
			tt.Advance(250 * time.Millisecond)
			break
		}
	}
	t.Fatalf("%q cannot be fully revealed by scrolling", label)
	return ui.AccessInfo{}
}

func TestGeneralSettingsFirstScreen(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default(dir)
	a := &app{cfg: cfg, picturesDir: dir, userDataDir: dir}
	sw := &settingsWindow{draft: cfg, tab: 2}
	tt := ui.NewTester(func() { a.paintSettingsView(sw) }, settingsMinW, settingsMinH)
	tt.SetPreferences(ui.Preferences{TextScale: 1.5})
	tt.Advance(time.Second)
	checkScaledTargets(t, tt, settingsMinW, settingsMinH, locales.Language(), locales.RestoreDefaults(), locales.Done())
	scroll := ui.Point{X: settingsMinW / 2, Y: settingsMinH / 2}
	revealUIControl(t, tt, scroll, locales.CheckForUpdates())
	revealUIControl(t, tt, scroll, locales.PrereleaseUpdatesSwitch())
	revealUIControl(t, tt, scroll, locales.InstallCLI())
	checkScaledTargets(t, tt, settingsMinW, settingsMinH, locales.RestoreDefaults(), locales.Done())
}

func TestAgentReadyTemplateStudio(t *testing.T) {
	a := &app{cfg: config.Default(t.TempDir())}
	src := makeTestSampleImage(320, 200)
	tw := &templateWindow{
		srcImg:       src,
		srcScale:     2.0,
		previewSrc:   src,
		previewScale: 2.0,
		opts:         beautify.DefaultTemplateOptions(),
	}
	tw.refreshPreview()

	tt := ui.NewTester(func() {
		a.paintTemplateView(tw)
	}, templateWinW, templateWinH)
	walkThemes(t, tt, "template")

	opts := uitest.AuditOptions{
		RequiredLabels: []string{"拖出PNG"},
		RequiredInteractive: []string{
			"光影画布", "原生窗口", "终端展台", "刊物卡片", "发布分栏", "评审工单",
			"卡片标题", "卡片配文", "显示日期水印",
			"紧凑", "标准", "宽幅",
			"保存 PNG", "贴图", "复制成图",
		},
		RequireFocusable: true,
	}
	uitest.AssertAgentReady(t, tt, opts)
	uitest.AssertThemeParity(t, tt, opts)

	if err := tt.Click("原生窗口"); err != nil {
		t.Fatalf("click 原生窗口: %v", err)
	}
	tt.Frame()
	if tw.opts.Kind != beautify.TemplateWindow {
		t.Fatalf("expected TemplateWindow, got %v", tw.opts.Kind)
	}
	if info, ok := tt.AccessNamed("原生窗口"); !ok || info.Role != ui.RoleRadio || !info.Checked {
		t.Fatalf("原生窗口 access info=%+v ok=%v, want checked RoleRadio", info, ok)
	}
}

func TestAgentReadyHistoryPanel(t *testing.T) {
	a := &app{cfg: config.Default(t.TempDir())}
	bmp := ui.NewBitmap(makeTestSampleImage(80, 60))

	t.Run("empty", func(t *testing.T) {
		hw := &historyWindow{thumbs: map[string]*ui.Bitmap{}}
		tt := ui.NewTester(func() {
			a.paintHistoryView(hw)
		}, historyWinW, historyWinH)
		opts := uitest.AuditOptions{
			RequiredLabels:   []string{"最近截图历史（0）"},
			RequireFocusable: true,
		}
		uitest.AssertAgentReady(t, tt, opts)
		uitest.AssertThemeParity(t, tt, opts)
	})

	t.Run("multiple_entries", func(t *testing.T) {
		now := time.Now()
		hw := &historyWindow{
			entries: []store.Entry{
				{ID: "e1", Width: 640, Height: 480, CreatedAt: now},
				{ID: "e2", Width: 800, Height: 600, CreatedAt: now.Add(-time.Minute)},
			},
			thumbs: map[string]*ui.Bitmap{"e1": bmp, "e2": bmp},
		}
		tt := ui.NewTester(func() {
			a.paintHistoryView(hw)
		}, historyWinW, historyWinH)
		walkThemes(t, tt, "history")
		opts := uitest.AuditOptions{
			RequiredInteractive: []string{
				"清空全部",
				"历史截图 1", "复制历史 1", "贴图历史 1", "保存历史 1", "套模板历史 1", "识图历史 1", "删除历史 1",
				"历史截图 2", "复制历史 2", "贴图历史 2", "保存历史 2", "套模板历史 2", "识图历史 2", "删除历史 2",
			},
			RequireFocusable: true,
		}
		uitest.AssertAgentReady(t, tt, opts)
		uitest.AssertThemeParity(t, tt, opts)
	})
}

func TestAgentReadyOCRPanel(t *testing.T) {
	a := &app{cfg: config.Default(t.TempDir())}

	t.Run("table_and_links", func(t *testing.T) {
		var copied string
		tbl := vision.Table{
			Cols: 2,
			Rows: [][]string{
				{"项目", "状态"},
				{"SnipGo", "通过"},
				{"Loopwall", "通过"},
			},
		}
		ow := &ocrWindow{
			text:       tbl.Markdown(),
			plainText:  "SnipGo 通过\nLoopwall 通过",
			mdText:     tbl.Markdown(),
			mdReady:    true,
			tsvText:    tbl.TSV(),
			tsvReady:   true,
			table:      tbl,
			hasTable:   true,
			mode:       ocrModeMarkdown,
			links:      []string{"https://example.com/a", "https://example.com/b"},
			onCopyText: func(s string) { copied = s },
		}
		tt := ui.NewTester(func() {
			a.paintOCRView(ow)
		}, ocrWinW, ocrWinH)

		opts := uitest.AuditOptions{
			RequiredInteractive: []string{
				"纯文本", "Markdown", "表格 TSV", "表格", "源码",
				"打开链接 1", "复制链接 1", "打开链接 2", "复制链接 2",
				"单元格 1-1：项目", "单元格 2-2：通过", "单元格 3-2：通过",
				"重新识图", "贴为便签", "复制 Markdown",
			},
			RequireFocusable: true,
		}
		uitest.AssertAgentReady(t, tt, opts)
		uitest.AssertThemeParity(t, tt, opts)

		if err := tt.Click("单元格 2-1：SnipGo"); err != nil {
			t.Fatalf("click table cell: %v", err)
		}
		if copied != "SnipGo" {
			t.Fatalf("expected copied cell SnipGo, got %q", copied)
		}
	})

	t.Run("plain_text_and_loading", func(t *testing.T) {
		ow := &ocrWindow{text: "hello world", plainText: "hello world"}
		tt := ui.NewTester(func() {
			a.paintOCRView(ow)
		}, ocrWinW, ocrWinH)
		opts := uitest.AuditOptions{
			RequiredInteractive: []string{"识图文本", "重新识图", "贴为便签", "复制全文"},
			RequireFocusable:    true,
		}
		uitest.AssertAgentReady(t, tt, opts)
		uitest.AssertKeyboardTabOrder(t, tt, []string{"识图文本", "重新识图", "贴为便签", "复制全文"})
		tt.Key(ui.Shift, ui.KeyTab)
		if !tt.Focused("贴为便签") {
			t.Fatal("Shift+Tab did not return focus to the pin action")
		}

		ow.loading = true
		tt.Frame()
		uitest.AssertAgentReady(t, tt, uitest.AuditOptions{
			RequiredInteractive: []string{"重新识图"},
			RequireFocusable:    true,
		})
	})
}

func TestAgentReadyPinModes(t *testing.T) {
	img := makeTestSampleImage(480, 320)
	bmp := ui.NewBitmap(img)
	p := &pinWin{
		img:     img,
		baseImg: img,
		bmp:     bmp,
		baseBmp: bmp,
		png:     []byte{1, 2, 3},
		origW:   480,
		origH:   320,
		curW:    480,
		curH:    320,
		zoom:    1.0,
		opacity: 100,
		annot:   annotate.NewCanvas(),
	}
	peerImg := makeTestSampleImage(480, 320)
	peer := &pinWin{img: peerImg, bmp: ui.NewBitmap(peerImg), curW: 480, curH: 320}
	a := &app{
		cfg:  config.Default(t.TempDir()),
		pins: []*pinWin{p, peer},
	}

	t.Run("hover_bar", func(t *testing.T) {
		tt := ui.NewTester(func() {
			a.pinView(p)
		}, 480, 320)
		tt.MoveTo(ui.Point{X: 240, Y: 160})
		tt.Frame()
		opts := uitest.AuditOptions{
			RequiredLabels: []string{"贴图工具栏", "拖出文件"},
			RequiredInteractive: []string{
				"原地标注", "套模板", "主体抠图", "拉帘对比", "识图", "点击穿透", "折叠胶囊", "复制贴图", "关闭贴图",
			},
			RequireFocusable: true,
		}
		uitest.AssertAgentReady(t, tt, opts)
		uitest.AssertThemeParity(t, tt, opts)
	})

	t.Run("edit_bar", func(t *testing.T) {
		p.editMode = true
		defer func() { p.editMode = false }()
		tt := ui.NewTester(func() {
			a.pinView(p)
		}, 480, 320)
		opts := uitest.AuditOptions{
			RequiredLabels: []string{"贴图标注栏"},
			RequiredInteractive: []string{
				"矩形", "椭圆", "箭头", "荧光笔", "序号", "马赛克", "无痕擦除", "放大镜特写", "撤销贴图标注", "完成",
			},
			RequireFocusable: true,
		}
		uitest.AssertAgentReady(t, tt, opts)
		uitest.AssertThemeParity(t, tt, opts)
	})

	t.Run("compare_bar", func(t *testing.T) {
		p.compareMode = true
		p.compareSplit = 0.5
		p.comparePeer = img
		p.comparePeerBmp = bmp
		defer func() { p.compareMode = false }()
		tt := ui.NewTester(func() {
			a.pinView(p)
		}, 480, 320)
		opts := uitest.AuditOptions{
			RequiredLabels:      []string{"贴图对比栏"},
			RequiredInteractive: []string{"拉帘", "热力图 · 0.00%", "复制", "退出"},
			RequireFocusable:    true,
		}
		uitest.AssertAgentReady(t, tt, opts)
		uitest.AssertThemeParity(t, tt, opts)
		p.win = &mygo.Window{}
		defer func() { p.win = nil }()
		tt.Press(ui.Point{X: 120, Y: 100}, 0)
		tt.MoveTo(ui.Point{X: 360, Y: 100})
		tt.Release(ui.Point{X: 360, Y: 100})
		if p.compareSplit != 0.75 || p.compareDrag {
			t.Fatalf("split drag ended at %v, dragging=%v", p.compareSplit, p.compareDrag)
		}
		for _, diff := range []bool{false, true} {
			p.compareMode, p.compareDiff = true, diff
			p.comparePeer, p.comparePeerBmp = peer.img, peer.bmp
			p.compareDiffBmp = bmp
			p.repaint()
			tt.Frame()
			tt.Key(0, ui.KeyX)
			tt.Frame()
			if !p.compareMode {
				t.Fatal("X unexpectedly exited comparison")
			}
			for _, key := range []ui.Key{ui.KeyEscape, ui.KeyD} {
				tt.Key(0, key)
				tt.Frame()
				if p.compareMode || p.compareDiff || len(a.pins) != 2 {
					t.Fatalf("key %v failed to exit diff=%v", key, diff)
				}
				p.compareMode, p.compareDiff = true, diff
				p.comparePeer, p.comparePeerBmp = peer.img, peer.bmp
				p.compareDiffBmp = bmp
				p.repaint()
				tt.Frame()
			}
			if err := tt.Click("退出"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if p.compareMode || p.compareDrag || p.comparePeer != nil || len(a.pins) != 2 || p.img != img || peer.img != peerImg {
				t.Fatalf("exit failed in diff=%v: mode=%v drag=%v", diff, p.compareMode, p.compareDrag)
			}
		}
	})

	t.Run("collapsed_pill", func(t *testing.T) {
		p.collapsed = true
		defer func() { p.collapsed = false }()
		tt := ui.NewTester(func() {
			a.pinView(p)
		}, collapsedPillW, collapsedPillH)
		opts := uitest.AuditOptions{
			RequiredInteractive: []string{"展开"},
			RequireFocusable:    true,
		}
		uitest.AssertAgentReady(t, tt, opts)
		uitest.AssertThemeParity(t, tt, opts)
	})
}

func TestAgentReadyScrollUpdateCountdown(t *testing.T) {
	a := &app{cfg: config.Default(t.TempDir())}

	t.Run("scroll_ctrl", func(t *testing.T) {
		sc := &scrollCaptureSession{
			stitch: scrollcap.New(),
			pxW:    400,
			pxH:    900,
			frames: 4,
		}
		tt := ui.NewTester(func() {
			a.paintScrollCtrlView(sc)
		}, scrollCtrlW, scrollCtrlH)
		opts := uitest.AuditOptions{
			RequiredInteractive: []string{"取消长截图", "暂停拼接", "长图贴图", "保存长图", "完成复制"},
			RequireFocusable:    true,
		}
		uitest.AssertAgentReady(t, tt, opts)
		uitest.AssertThemeParity(t, tt, opts)
	})

	t.Run("updater_states", func(t *testing.T) {
		u := &updateManager{
			state:         updAvailable,
			canSelfUpdate: true,
			release: &updateCandidate{
				Version: "0.1.9",
				Notes:   "## 更新内容\n- 完善全浮窗无障碍与键盘导航",
				Size:    8 * 1024 * 1024,
			},
		}
		tt := ui.NewTester(func() {
			a.paintUpdateView(u)
		}, updateWinW, updateWinH)

		availOpts := uitest.AuditOptions{
			RequiredInteractive: []string{"跳过", "稍后", "发布页", "立即更新"},
			RequireFocusable:    true,
		}
		uitest.AssertAgentReady(t, tt, availOpts)
		uitest.AssertThemeParity(t, tt, availOpts)

		u.state = updReady
		u.stagedVersion = "0.1.9"
		u.invalidateUI()
		tt.Frame()
		uitest.AssertAgentReady(t, tt, uitest.AuditOptions{
			RequiredInteractive: []string{"下次启动生效", "立即重启应用"},
			RequireFocusable:    true,
		})

		u.state = updUpToDate
		u.invalidateUI()
		tt.Frame()
		uitest.AssertAgentReady(t, tt, uitest.AuditOptions{
			RequiredInteractive: []string{"GitHub 发布页", "好"},
			RequireFocusable:    true,
		})

		u.state = updError
		u.err = errors.New("网络超时")
		u.invalidateUI()
		tt.Frame()
		uitest.AssertAgentReady(t, tt, uitest.AuditOptions{
			RequiredInteractive: []string{"手动下载", "重新检查"},
			RequireFocusable:    true,
		})
	})

	t.Run("countdown", func(t *testing.T) {
		cd := &countdownSession{remaining: 3}
		tt := ui.NewTester(func() {
			a.paintCountdownView(cd)
		}, countdownWinW, countdownWinH)
		opts := uitest.AuditOptions{
			RequiredInteractive: []string{"立即定格", "取消"},
			RequireFocusable:    true,
		}
		uitest.AssertAgentReady(t, tt, opts)
		uitest.AssertThemeParity(t, tt, opts)
	})
}

func TestAppAndBundleLanguages(t *testing.T) {
	if langs := mygo.App.Languages(); !slices.Equal(langs, []string{"zh-Hans", "en"}) {
		t.Fatalf("App.Languages() = %v, want [zh-Hans en]", langs)
	}
	raw, err := os.ReadFile("mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		I18n struct {
			Dir    string
			Source string
		}
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.I18n.Dir != "locales" || cfg.I18n.Source != "zh-Hans" {
		t.Fatalf("catalog config = %+v, want locales with zh-Hans source", cfg.I18n)
	}
}

func walkThemes(t *testing.T, tt *ui.Tester, stem string) {
	t.Helper()
	dir := os.Getenv("SNIPGO_PREVIEW_DIR")
	if dir == "" {
		return
	}
	if stem != "toolbar" {
		tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 76, Bottom: 30})
	}
	if err := uitest.SaveThemeSnapshots(tt, dir, stem, false); err != nil {
		t.Fatal(err)
	}
	tt.SetPreferences(ui.Preferences{ReduceTransparency: true, TextScale: 1})
	tt.SetDark(false)
	tt.Advance(time.Second)
	tt.Frame()
	savePNGFile(t, filepath.Join(dir, stem+"-reduced.png"), tt.Image())
	tt.SetPreferences(ui.Preferences{TextScale: 1})
}

func TestPanelDisplayPreferences(t *testing.T) {
	var got tahoe.Palette
	var font float32
	tt := ui.NewTesterWith(func() {
		got = tahoe.CurrentPalette()
		font = tahoe.TextSize(12)
		tahoe.PanelEnter(tahoe.ContentPanel(nil)).Children(func() {
			tahoe.PanelHeader(nil, "Native header", nil)
		})
	}, 500, 200, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, HighContrast: true, ReduceMotion: true, TextScale: 1.5}})
	tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 76})
	tt.Frame()
	title, ok := tt.AccessNamed("Native header")
	if !ok || title.Bounds.X < 76 {
		t.Fatalf("title under traffic lights: %+v", title)
	}
	if got.CardBg.A != 255 || got.TextMuted != got.Text || font != 18 || title.Bounds.Y > 48 {
		t.Fatalf("display preferences: card alpha %d, font %v", got.CardBg.A, font)
	}
}

func checkScaledTargets(t *testing.T, tt *ui.Tester, w, h int, labels ...string) {
	t.Helper()
	for _, label := range labels {
		target, ok := tt.AccessNamed(label)
		b := target.Bounds
		if !ok || target.Offscreen || b.W <= 0 || b.H <= 0 || b.X < 0 || b.Y < 0 || b.X+b.W > float32(w) || b.Y+b.H > float32(h) {
			t.Errorf("scaled target %q out of %dx%d viewport: %+v", label, w, h, b)
		}
	}
}

type startupSourceTestUI struct {
	testOCRUI
	o     *overlay
	saved []byte
}

func (u *startupSourceTestUI) ShowSelection(screens []crop.Screen) {
	u.o.setPixels(screens[0].Pixels)
}

func (u *startupSourceTestUI) SavePNG(png []byte) { u.saved = png }

func TestStartupSourceCanBeChosenBeforeAndAfterDragging(t *testing.T) {
	a := &app{}
	o := &overlay{bounds: image.Rect(0, 0, 1024, 640)}
	a.overlays = []*overlay{o}
	view := &startupSourceTestUI{o: o}
	pixels := makeTestSampleImage(o.bounds.Dx(), o.bounds.Dy())
	pixel := color.NRGBA{R: 200, G: 90, B: 28, A: 255}
	pixels.SetNRGBA(100, 100, pixel)
	a.session = &session.Session{
		UI:               view,
		KeepStartupFrame: func() bool { return true },
		Live: func() (session.Snapshot, error) {
			return session.Snapshot{Frames: []crop.Screen{{Bounds: o.bounds, Scale: 1}}}, nil
		},
	}
	a.session.Launch = func(gen int) {
		a.session.Deliver(gen, session.Snapshot{Frames: []crop.Screen{{Bounds: o.bounds, Scale: 1, Pixels: pixels}}}, nil)
	}
	a.session.StartLive()
	tt := ui.NewTester(a.selectionView(o), float32(o.bounds.Dx()), float32(o.bounds.Dy()))
	opts := uitest.AuditOptions{
		RequiredLabels: []string{"截图画面"}, RequiredInteractive: []string{"启动画面", "实时画面"}, RequireFocusable: true,
	}
	uitest.AssertAgentReady(t, tt, opts)
	uitest.AssertThemeParity(t, tt, opts)
	uitest.AssertDirectionParity(t, tt, opts)
	tt.SetPreferences(ui.Preferences{TextScale: 1.5})
	tt.Frame()
	checkScaledTargets(t, tt, o.bounds.Dx(), o.bounds.Dy(), "启动画面", "实时画面")
	tt.SetPreferences(ui.Preferences{TextScale: 1})
	tt.Frame()
	assertSource := func(label string, live bool) {
		t.Helper()
		info, ok := tt.AccessNamed(label)
		if !ok || !info.Checked || a.session.IsLive() != live || (o.bitmap == nil) != live {
			t.Fatalf("%s was not selected and displayed: ok=%v access=%+v live=%v", label, ok, info, a.session.IsLive())
		}
	}
	choose := func(label string, live bool) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			info, _ := tt.AccessByRole(ui.RoleRadio, label)
			t.Fatalf("%v (access=%+v)", err, info)
		}
		tt.Frame()
		assertSource(label, live)
	}
	assertSource("启动画面", false)
	if got := color.NRGBAModel.Convert(tt.Image().At(100, 100)); got != pixel {
		t.Fatalf("startup image must be visible before dragging: %+v", got)
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("启动画面") {
		t.Fatal("Tab must reach the startup source before any selection")
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	assertSource("实时画面", true)
	choose("启动画面", false)

	tt.Press(ui.Point{X: 100, Y: 100}, 0)
	tt.MoveTo(ui.Point{X: 500, Y: 300})
	tt.Release(ui.Point{X: 500, Y: 300})
	tt.Press(ui.Point{X: 500, Y: 300}, 0)
	tt.MoveTo(ui.Point{X: 550, Y: 320})
	tt.Release(ui.Point{X: 550, Y: 320})
	choose("实时画面", true)
	choose("启动画面", false)
	if got, locked, ok := a.session.ActiveRect(); !ok || !locked || got != image.Rect(100, 100, 550, 320) {
		t.Fatalf("source changes must retain the resized region: %v, %v, %v", got, locked, ok)
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(view.saved))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Size() != image.Pt(450, 220) || color.NRGBAModel.Convert(img.At(0, 0)) != pixel {
		t.Fatalf("unexpected saved PNG: %v, top-left=%v", img.Bounds(), img.At(0, 0))
	}
}
