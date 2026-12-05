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
				tt := ui.NewTesterWith(func(c *ui.Context) {
					switch v.name {
					case "settings":
						a.paintSettingsView(c, sw)
					case "template":
						a.paintTemplateView(c, tw)
					case "history":
						a.paintHistoryView(c, hw)
					case "record":
						a.paintRecordStudio(c, s)
					}
				}, v.w, v.h, ui.TesterOptions{Preferences: ui.Preferences{TextScale: scale, ReduceMotion: true}})
				tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 76})
				tt.Advance(time.Second)
				tt.Frame()
				if v.name == "template" {
					tt.Scroll(float32(v.w-100), float32(v.h-140), 0, 600)
					tt.Advance(time.Second)
					tt.Frame()
				}
				if dir := os.Getenv("SNIPGO_LAYOUT_DIR"); dir != "" {
					savePNGFile(t, filepath.Join(dir, fmt.Sprintf("%s-%d-%g.png", v.name, v.w, scale)), tt.Image())
				}
				var groups [][]string
				switch v.name {
				case "settings":
					groups = [][]string{{"外观与主题", "全局快捷键", "通用与更新", "命令行与 Agent"}, {"3 秒", "5 秒", "10 秒"}, {"HEX", "RGB", "OKLCH", "Tailwind"}}
					if scale > 1 {
						groups[0] = []string{"外观", "快捷键", "通用", "命令行"}
					}
				case "history":
					checkScaledTargets(t, tt, v.w, v.h, "历史截图 1", "复制历史 1", "删除历史 1")
				case "template":
					groups = [][]string{{"紧凑", "标准", "宽幅"}}
				case "record":
					groups = [][]string{{"MP4", "GIF"}, {"640", "960", "1280"}, {"10", "15", "24", "30"}}
				}
				for _, labels := range groups {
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
					tt.ClickAt(x, r.Y+r.H/2)
					tt.Frame()
				}
				switch v.name {
				case "settings":
					clickEdge("Tailwind", true)
					if sw.draft.ColorFormat != "tailwind" {
						t.Error("Tailwind edge missed")
					}
					before := sw.draft.QuickSave
					clickEdge("按 ⌘S 免弹窗一键快存到默认文件夹（⇧⌘S 另存为）", false)
					if sw.draft.QuickSave == before {
						t.Error("switch label edge missed")
					}
					clickEdge(groups[0][3], true)
					if sw.tab != 3 {
						t.Error("last tab edge missed")
					}
					clickEdge(groups[0][0], false)
					checkScaledTargets(t, tt, v.w, v.h, "跟随系统", "浅色", "深色", "清透", "标准", "浓磨砂")
					clickEdge("浓磨砂", true)
					if sw.draft.GlassLevel != "frosted" {
						t.Error("last glass segment missed")
					}
				case "history":
					entry := &hw.entries[0]
					entry.FilePath = filepath.Join(dir, "sample.png")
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
					clickEdge("显示日期水印", false)
					if before == tw.opts.ShowDate {
						t.Error("date switch edge missed")
					}
				}

			})
		}
	}
}
