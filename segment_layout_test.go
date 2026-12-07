package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"snipgo/internal/beautify"
	"snipgo/internal/config"
	"snipgo/internal/store"
	"snipgo/locales"
)

func TestSegmentLayout(t *testing.T) {
	// Accessibility bounds can differ by floating-point roundoff.
	const widthTolerance = 0.01
	for _, scale := range []float32{1, 1.5} {
		for _, v := range []struct {
			name string
			w, h int
		}{{"settings", 500, 660}, {"history", 540, 320}, {"history", 620, 448}, {"template", 800, 540}, {"template", 940, 660}, {"record", 700, 520}, {"record", 780, 580}} {
			t.Run(fmt.Sprintf("%s-%d-%g", v.name, v.w, scale), func(t *testing.T) {
				previous := getActiveTheme()
				t.Cleanup(func() { setActiveTheme(previous) })
				dir := t.TempDir()
				a := &app{cfg: config.Default(dir), userDataDir: dir, picturesDir: dir}
				sw := &settingsWindow{draft: a.cfg, tab: 2}
				sw.draft.QuickSaveDir = "/Pictures/SnipGo"
				sample := makeTestSampleImage(320, 200)
				tw := &templateWindow{srcImg: sample, srcScale: 2, previewSrc: sample, previewScale: 2, opts: beautify.DefaultTemplateOptions()}
				if v.name == "template" {
					tw.refreshPreview()
				}
				hw := &historyWindow{entries: []store.Entry{{ID: "fixture", Width: 320, Height: 200, CreatedAt: time.Date(2026, 1, 2, 12, 30, 0, 0, time.UTC)}}, thumbs: map[string]*ui.Bitmap{"fixture": ui.NewBitmap(sample)}}

				s := &recordStudio{source: "fixture.mp4", output: "fixture.mp4", format: 1, width: 1, rate: 1, duration: 8, end: 8, hadAudio: true}
				tt := ui.NewTesterWith(func() {
					switch v.name {
					case "settings":
						a.paintSettingsView(sw)
					case "template":
						a.paintTemplateView(tw)
					case "history":
						a.paintHistoryView(hw)
					case "record":
						a.paintRecordStudio(s)
					}
				}, float32(v.w), float32(v.h), ui.TesterOptions{Preferences: ui.Preferences{TextScale: scale, ReduceMotion: true}})
				tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 76})
				tt.Advance(time.Second)
				tt.Frame()
				if dir := os.Getenv("SNIPGO_LAYOUT_DIR"); dir != "" {
					savePNGFile(t, filepath.Join(dir, fmt.Sprintf("%s-%d-%g.png", v.name, v.w, scale)), tt.Image())
				}
				var groups [][]string
				switch v.name {
				case "settings":
					groups = [][]string{{locales.Appearance(), locales.Shortcuts(), locales.General()}, {"3 秒", "5 秒", "10 秒"}, {"HEX", "RGB", "OKLCH", "Tailwind"}}
				case "history":
					checkScaledTargets(t, tt, v.w, v.h, "历史截图 1", "复制历史 1", "删除历史 1")
				case "template":
					groups = [][]string{{"紧凑", "标准", "宽幅"}}
				case "record":
					groups = [][]string{{"MP4", "GIF"}, {"640", "960", "1280"}, {"10", "15", "24", "30"}}
				}
				scroll := ui.Point{X: float32(v.w / 2), Y: float32(v.h / 2)}
				if v.name == "template" {
					scroll.X = float32(v.w - 100)
				}
				for i, labels := range groups {
					if v.name == "template" || v.name == "settings" && i > 0 {
						revealUIControl(t, tt, scroll, labels[0])
					}
					var first ui.Rect
					for i, label := range labels {
						node, ok := tt.AccessByRole(ui.RoleRadio, label)
						b := node.Bounds
						if !ok || node.Offscreen || b.W <= 0 || b.H <= 0 || b.X < 0 || b.X+b.W > float32(v.w) || b.Y < 0 || b.Y+b.H > float32(v.h) {
							t.Errorf("%s outside viewport: %+v", label, b)
						}
						if i == 0 {
							first = b
						} else if math.Abs(float64(b.W)-float64(first.W)) > widthTolerance {
							t.Errorf("%s width %g vs %g", label, b.W, first.W)
						}
					}
				}
				clickEdge := func(label string, right bool) {
					t.Helper()
					r, ok := tt.Find(label)
					if !ok {
						t.Fatalf("missing %q", label)
					}
					x := r.X + 2
					if right {
						x = r.X + r.W - 2
					}
					tt.ClickAt(ui.Point{X: x, Y: r.Y + r.H/2})
					tt.Frame()
				}
				switch v.name {
				case "settings":
					revealUIControl(t, tt, scroll, "Tailwind")
					clickEdge("Tailwind", true)
					if sw.draft.ColorFormat != "tailwind" {
						t.Error("Tailwind edge missed")
					}
					before := sw.draft.QuickSave
					revealUIControl(t, tt, scroll, locales.QuickSaveSwitch())
					clickEdge(locales.QuickSaveSwitch(), false)
					if sw.draft.QuickSave == before {
						t.Error("switch label edge missed")
					}
					clickEdge(locales.Shortcuts(), true)
					if sw.tab != 1 {
						t.Error("shortcuts tab edge missed")
					}
					clickEdge(locales.General(), true)
					if sw.tab != 2 {
						t.Error("general tab edge missed")
					}
					clickEdge(locales.Appearance(), false)
					checkScaledTargets(t, tt, v.w, v.h, "跟随系统", "浅色", "深色", "清透", "标准", "浓磨砂")
					clickEdge("浓磨砂", true)
					if sw.draft.GlassLevel != "frosted" {
						t.Error("last glass segment missed")
					}
				case "history":
					entry := &hw.entries[0]
					entry.FilePath = filepath.Join(dir, "sample.png")
					hw.entriesChanged.Update(func(n uint64) uint64 { return n + 1 })
					tt.Frame()
					savePNGFile(t, entry.FilePath, sample)
					copied := false
					hw.onCopyPNG = func(data []byte) error { copied = len(data) > 0; return nil }
					clickEdge("复制历史 1", true)
					if !copied {
						t.Error("history copy edge missed")
					}
				case "record":
					checkScaledTargets(t, tt, v.w, v.h, "保存", "复制文件")
					clickEdge("30", true)
					if s.rate != 3 {
						t.Error("last FPS edge missed")
					}
					clickEdge("MP4", false)
					if s.format != 0 {
						t.Fatal("MP4 edge missed")
					}
					clickEdge("静音导出", true)
					if !s.mute {
						t.Error("mute edge missed")
					}
				case "template":
					clickEdge("宽幅", true)
					if tw.opts.Padding != beautify.PadWide {
						t.Error("padding edge missed")
					}
					before := tw.opts.ShowDate
					revealUIControl(t, tt, scroll, locales.ShowDateWatermark())
					clickEdge(locales.ShowDateWatermark(), false)
					if before == tw.opts.ShowDate {
						t.Error("date switch edge missed")
					}
				}

			})
		}
	}
}
