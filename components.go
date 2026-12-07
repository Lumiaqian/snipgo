package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

const dragTempDirName = "snipgo-drag"

type badgeState struct {
	mu    sync.Mutex
	text  ui.Signal[string]
	gen   uint64
	timer *time.Timer
}

func (b *badgeState) Text(fallback string) string {
	s := b.text.Get()
	if s != "" {
		return s
	}
	return fallback
}

// Set 更新状态胶囊文案，并在真实弹窗窗口下于 2.8 秒后自动淡出清空。
func (b *badgeState) Set(text string, win *mygo.Window, fallback *string) {
	b.setFor(text, win, fallback, 2800*time.Millisecond)
}

func (b *badgeState) setFor(text string, win *mygo.Window, fallback *string, duration time.Duration) {
	if fallback != nil {
		*fallback = text
	}
	b.mu.Lock()
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.gen++
	gen := b.gen
	if text != "" && win != nil && !win.IsDestroyed() && mygo.App.IsReady() {
		b.timer = time.AfterFunc(duration, func() {
			mygo.RunOnMain(func() {
				b.mu.Lock()
				if b.gen != gen {
					b.mu.Unlock()
					return
				}
				b.timer = nil
				b.mu.Unlock()
				if fallback != nil {
					*fallback = ""
				}
				b.text.Set("")
			})
		})
	}
	b.mu.Unlock()
	b.text.Set(text)
}

func actionPillBtn(ic *ui.SVG, label, tip string, primary, subtleBg bool) ui.Element {
	return tahoe.PillButton(ic, label, tip, 28, 9, 14, 12, primary, subtleBg)
}

func miniPillBtn(ic *ui.SVG, label string, primary bool) ui.Element {
	return tahoe.PillButton(ic, label, "", 26, 10, 11.5, 11, primary, true)
}

func miniPillBtnLabeled(ic *ui.SVG, text, accessLabel string, primary bool) ui.Element {
	return tahoe.PillButtonLabeled(ic, text, accessLabel, "", 26, 10, 11.5, 11, primary, true)
}

func strokeDotBtn(label, tip string, dotR float32, active func() bool) ui.Element {
	btn := ui.ButtonBase().Role(ui.RoleRadio).Checked(active).Label(label).Tooltip(tip).
		Style(s.Width(26), s.Height(26), s.Radius(12), s.Shrink(0), s.Cursor(s.CursorPointer),
			s.Hover(s.Background(s.Palette.SurfaceHover)), s.Checked(s.Background(s.Palette.Selection),
				s.BorderWidth(1.5), s.BorderColor(s.RGB(18, 24, 32))))
	btn.Style(s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Box().IgnoreInput(true).Style(s.Width(21), s.Height(21), s.Radius(99), s.Align(s.Center), s.Justify(s.Center),
			s.When(active, s.BorderWidth(1.5), s.BorderColor(s.RGB(255, 255, 255)))).Children(func() {
			ui.Box().Style(s.Width(dotR*2), s.Height(dotR*2), s.Radius(dotR),
				s.Background(s.Palette.TextMuted), s.When(active, s.Background(s.Palette.Accent)))
		})
	})
	return btn
}

func pinMiniIconBtn(ic *ui.SVG, label, tip string) ui.Element {
	side := textSize(26)
	size := func() float32 { return min(34, side()) }
	return ui.ButtonBase().Label(label).Tooltip(tip).
		Style(s.Width(size), s.Height(size), s.Radius(func() float32 { return size() / 2 }), s.Align(s.Center),
			s.Justify(s.Center), s.Shrink(0), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover)),
			ui.Animate(&ui.Transition{Animation: tahoe.SpringPop()}), s.Pressed(s.Scale(.96))).
		Children(func() {
			ui.Icon(ic).Style(s.FontSize(textSize(13.5))).AccessHidden(true)
		})
}

func dragTempDir() string {
	return filepath.Join(os.TempDir(), dragTempDirName)
}

// tempPNGDragData 将内存 PNG 写入临时目录并返回原生文件拖拽载荷，同时定期清理过期临时文件防止磁盘堆积。
func tempPNGDragData(pngBytes []byte, prefix string) transfer.Data {
	if len(pngBytes) == 0 {
		return transfer.Data{}
	}
	full, ok := writeDragTempPNG(dragTempDir(), pngBytes, prefix)
	if !ok {
		return transfer.Data{}
	}
	d, err := transfer.FileData(full)
	if err != nil {
		return transfer.Data{}
	}
	return d
}

// writeDragTempPNG 在 dir 中写入拖拽用临时 PNG：目录 0o700、文件 0o600（截图内容不对其他用户可读），
// 并顺带清理过期文件。返回写入后的完整路径。
func writeDragTempPNG(dir string, pngBytes []byte, prefix string) (string, bool) {
	_ = os.MkdirAll(dir, 0o700)
	_ = os.Chmod(dir, 0o700) // 目录可能由旧版本以 0o755 创建，尽力收紧
	pruneDragTempDirIn(dir, time.Now(), 30*time.Minute, 16)
	name := fmt.Sprintf("%s-%s.png", prefix, time.Now().Format("20060102-150405.000"))
	full := filepath.Join(dir, name)
	if os.WriteFile(full, pngBytes, 0o600) != nil {
		return "", false
	}
	return full, true
}

func pruneDragTempDirIn(dir string, now time.Time, maxAge time.Duration, maxFiles int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		path    string
		modTime time.Time
	}
	var kept []item
	for _, de := range entries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".png") {
			continue
		}
		info, err := de.Info()
		if err != nil {
			continue
		}
		full := filepath.Join(dir, de.Name())
		if maxAge > 0 && now.Sub(info.ModTime()) > maxAge {
			_ = os.Remove(full)
			continue
		}
		kept = append(kept, item{path: full, modTime: info.ModTime()})
	}
	if maxFiles <= 0 || len(kept) < maxFiles {
		return
	}
	sort.Slice(kept, func(i, j int) bool {
		return kept[i].modTime.After(kept[j].modTime)
	})
	for i := maxFiles - 1; i < len(kept); i++ {
		_ = os.Remove(kept[i].path)
	}
}

func cleanupAllDragTempFiles() {
	_ = os.RemoveAll(dragTempDir())
}
