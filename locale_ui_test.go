package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Lumiaqian/mygo-ui-sdk/uitest"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/beautify"
	"snipgo/internal/config"
	"snipgo/internal/session"
	"snipgo/internal/store"
	"snipgo/locales"
)

var testLocale atomic.Pointer[string]

func init() {
	// The existing UI assertions use source-language labels. Keep the test
	// binary independent of the language chosen on the host.
	source := "zh-Hans"
	testLocale.Store(&source)
	i18n.SetLocaleFunc(func() string { return *testLocale.Load() })
}

func useTestLocale(t *testing.T, initial string) func(string) {
	t.Helper()
	before := testLocale.Load()
	set := func(next string) { testLocale.Store(&next) }
	set(initial)
	t.Cleanup(func() { testLocale.Store(before) })
	return set
}

func TestLanguageSelectorKeepsIdentityAndUsesKeyboard(t *testing.T) {
	setLocale := useTestLocale(t, "zh-Hans")
	chosen := ""
	tt := ui.NewTester(func() {
		paintLanguageSetting(chosen, func(tag string) {
			chosen = tag
			setLocale(tag)
		})
	}, 320, 190)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	uitest.AssertAgentReady(t, tt, uitest.AuditOptions{RequireFocusable: true, RequiredInteractive: []string{locales.Language()}})
	uitest.AssertThemeParity(t, tt, uitest.AuditOptions{RequireFocusable: true})
	uitest.AssertDirectionParity(t, tt, uitest.AuditOptions{RequireFocusable: true})

	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeySpace)
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	tt.SetLocale("en")
	tt.Frame()
	if chosen != "en" {
		t.Fatalf("keyboard selected %q", chosen)
	}
	node, ok := tt.AccessByRole(ui.RolePopUpButton, "Language")
	if !ok || !node.Focused {
		t.Fatalf("lost focus after relabeling: %+v", node)
	}
	tt.Key(0, ui.KeySpace)
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyEnter)
	if chosen != "" {
		t.Fatalf("follow system selected %q", chosen)
	}
}

func TestTrayRelabelPreservesRecordingAndShortcut(t *testing.T) {
	set := useTestLocale(t, "zh-Hans")
	a := &app{
		cfg:     config.Default(""),
		session: &session.Session{},
		recording: &regionRecording{
			pausedAt: time.Now(),
		},
		extraStatus: locales.SettingsRecovered,
	}
	find := func(label string) int {
		t.Helper()
		return slices.IndexFunc(a.trayMenuItems(), func(item *mygo.MenuItem) bool { return item.Label == label })
	}
	if find("继续录制") < 0 {
		t.Fatal("Chinese recording menu missing")
	}
	set("en")
	items := a.trayMenuItems()
	for _, label := range []string{"Resume Recording", "Discard Recording", "Capture Region", "Settings were corrupt. SnipGo backed them up and restored defaults."} {
		if find(label) < 0 {
			t.Errorf("missing English tray item %q", label)
		}
	}
	if index := find("Capture Region"); index >= 0 {
		item := items[index]
		if item.Accelerator != a.cfg.SnipShortcut || item.Click == nil {
			t.Fatalf("capture accelerator or action changed: %+v", item)
		}
	}
}

func TestLocalizedCompactLayouts(t *testing.T) {
	set := useTestLocale(t, "en")
	dir := t.TempDir()
	a := &app{cfg: config.Default(dir), picturesDir: dir}
	sample := makeTestSampleImage(320, 200)
	for _, tag := range []string{"en", "en-XA"} {
		set(tag)
		for _, scale := range []float32{1, 1.5} {
			t.Run(fmt.Sprintf("%s/%.1f", tag, scale), func(t *testing.T) {
				check := func(name string, width, height int, view func(), labels ...string) {
					t.Helper()
					tt := ui.NewTesterWith(view, float32(width), float32(height), ui.TesterOptions{
						Preferences: ui.Preferences{TextScale: scale, ReduceMotion: true},
					})
					tt.SetLocale(tag)
					defer tt.SetLocale("")
					tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 76})
					tt.Advance(time.Second)
					tt.Frame()
					for _, label := range labels {
						node, ok := tt.AccessNamed(label)
						if ok && !node.Focusable && label == locales.Language() {
							node, ok = tt.AccessByRole(ui.RolePopUpButton, label)
						}
						b := node.Bounds
						if !ok || !node.Focusable || node.Offscreen || b.X < 0 || b.Y < 0 || b.X+b.W > float32(width)+.01 || b.Y+b.H > float32(height)+.01 {
							t.Errorf("%s: %q isn't within the viewport: %+v", name, label, node)
						}
					}
				}
				sw := &settingsWindow{draft: a.cfg, tab: 2}
				check("settings", 500, 570, func() {
					a.paintSettingsView(sw)
				}, locales.Language(), locales.Done(), locales.RestoreDefaults())
				hw := &historyWindow{entries: []store.Entry{{ID: "fixture", Width: 320, Height: 200, CreatedAt: time.Now()}}, thumbs: map[string]*ui.Bitmap{"fixture": ui.NewBitmap(sample)}}
				check("history", 540, 320, func() {
					a.paintHistoryView(hw)
				}, locales.ClearAll(), locales.CopyHistoryEntry(1))
				ow := &ocrWindow{text: "Synthetic input", plainText: "Synthetic input"}
				check("OCR", 500, 470, func() {
					a.paintOCRView(ow)
				}, locales.OcrRetry(), locales.CopyAllText())
				tw := &templateWindow{srcImg: sample, srcScale: 2, previewSrc: sample, previewScale: 2, opts: beautify.DefaultTemplateOptions()}
				tw.refreshPreview()
				check("template", 800, 540, func() {
					a.paintTemplateView(tw)
				}, locales.SavePNG(), locales.Pin(), locales.CopyRenderedImage())
				s := &recordStudio{source: "synthetic.mp4", output: "synthetic.mp4", width: 1, rate: 1, duration: 8, end: 8}
				check("record", 700, 520, func() {
					a.paintRecordStudio(s)
				}, locales.Save(), locales.CopyFile())
				cd := &countdownSession{remaining: 3}
				check("countdown", countdownWinW, countdownWinH, func() {
					a.paintCountdownView(cd)
				}, locales.CaptureImmediately(), locales.Cancel())
			})
		}
	}
}

func TestEnglishCatalogPluralAndPermission(t *testing.T) {
	m := locales.In("en")
	if one, many := m.OcrCopiedChars(1), m.OcrCopiedChars(2); one != "Copied · 1 character" || many != "Copied · 2 characters" {
		t.Fatalf("English quantities = %q, %q", one, many)
	}
	useTestLocale(t, "en")
	opts := permissionPromptOptions()
	if !strings.Contains(opts.Detail, "Screen & System Audio Recording") || opts.Buttons[opts.CancelButton] != "Cancel" {
		t.Fatalf("English permission prompt = %+v", opts)
	}
}

func TestLanguageSelectorUsesPointer(t *testing.T) {
	setLocale := useTestLocale(t, "en")
	chosen := ""
	tt := ui.NewTester(func() {
		paintLanguageSetting(chosen, func(tag string) {
			chosen = tag
			if tag == "" {
				tag = "en"
			}
			setLocale(tag)
		})
	}, 500, 260)
	tt.SetLocale("en")
	defer tt.SetLocale("")
	for _, step := range []struct{ option, tag string }{
		{"English", "en"},
		{"简体中文", "zh-Hans"},
		{"跟随系统", ""},
	} {
		trigger, ok := tt.AccessByRole(ui.RolePopUpButton, locales.Language())
		if !ok {
			t.Fatal("language trigger missing")
		}
		tt.ClickAt(ui.Point{X: trigger.Bounds.X + trigger.Bounds.W/2, Y: trigger.Bounds.Y + trigger.Bounds.H/2})
		row, ok := tt.AccessByRole(ui.RoleListItem, step.option)
		if !ok || row.Offscreen {
			t.Fatalf("popup option %q missing: %+v", step.option, row)
		}
		tt.ClickAt(ui.Point{X: row.Bounds.X + row.Bounds.W/2, Y: row.Bounds.Y + row.Bounds.H/2})
		tt.Frame()
		if chosen != step.tag {
			t.Fatalf("click %q: chosen %q, want %q", step.option, chosen, step.tag)
		}
		if chosen != "" {
			tt.SetLocale(chosen)
		}
	}
}

func TestLanguageSelectorSettingsLayout(t *testing.T) {
	setLocale := useTestLocale(t, "en")
	a := &app{}
	for _, tag := range []string{"en", "zh-Hans"} {
		setLocale(tag)
		for _, dark := range []bool{false, true} {
			for _, scale := range []float32{1, 1.5} {
				name := fmt.Sprintf("%s-dark-%t-scale-%g", tag, dark, scale)
				t.Run(name, func(t *testing.T) {
					sw := &settingsWindow{tab: 2}
					tt := ui.NewTesterWith(func() {
						a.paintSettingsView(sw)
					}, settingsWinW, settingsWinH, ui.TesterOptions{
						Preferences: ui.Preferences{TextScale: scale, ReduceMotion: true},
					})
					tt.SetLocale(tag)
					defer tt.SetLocale("")
					tt.SetDark(dark)
					tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 76})
					tt.Frame()
					tt.Advance(time.Second)
					trigger, ok := tt.AccessByRole(ui.RolePopUpButton, locales.Language())
					if !ok || !trigger.Focusable || trigger.Offscreen {
						t.Fatalf("language trigger unavailable: %+v", trigger)
					}
					if dir := os.Getenv("SNIPGO_LANGUAGE_PREVIEWS"); dir != "" {
						savePNGFile(t, filepath.Join(dir, name+"-closed.png"), tt.Image())
					}
					r := trigger.Bounds
					tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					if dir := os.Getenv("SNIPGO_LANGUAGE_PREVIEWS"); dir != "" {
						savePNGFile(t, filepath.Join(dir, name+"-selected-highlight.png"), tt.Image())
					}
					item, ok := tt.AccessByRole(ui.RoleListItem, "English")
					if !ok || item.Offscreen {
						t.Fatalf("English popup option unavailable: %+v", item)
					}
					if item.Bounds.X < r.X || item.Bounds.X+item.Bounds.W > r.X+r.W+1 ||
						item.Bounds.Y < r.Y+r.H+6 || item.Bounds.Y+item.Bounds.H > settingsWinH {
						t.Fatalf("popup row %+v is outside its trigger alignment %+v or window", item.Bounds, r)
					}
					r = item.Bounds
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					tt.Advance(time.Second)
					if dir := os.Getenv("SNIPGO_LANGUAGE_PREVIEWS"); dir != "" {
						savePNGFile(t, filepath.Join(dir, name+"-open.png"), tt.Image())
					}
				})
			}
		}
	}
}

func TestLanguageSelectorPopupFlipsAboveTrigger(t *testing.T) {
	useTestLocale(t, "en")
	chosen := ""
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Justify(style.End)).Children(func() {
			paintLanguageSetting(chosen, func(tag string) { chosen = tag })
		})
	}, 250, 210)
	trigger, ok := tt.AccessByRole(ui.RolePopUpButton, "Language")
	if !ok {
		t.Fatal("language trigger missing")
	}
	b := trigger.Bounds
	tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	row, ok := tt.AccessByRole(ui.RoleListItem, "English")
	if !ok || row.Offscreen || row.Bounds.Y < 0 || row.Bounds.Y+row.Bounds.H+6 > b.Y {
		t.Fatalf("popup row %+v should fit above trigger %+v with clearance", row.Bounds, b)
	}
	r := row.Bounds
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	if chosen != "en" {
		t.Fatalf("click above trigger chose %q", chosen)
	}
}
