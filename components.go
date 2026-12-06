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
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"snipgo/locales"
)

const dragTempDirName = "snipgo-drag"

type badgeState struct {
	mu    sync.Mutex
	text  string
	gen   uint64
	timer *time.Timer
}

func (b *badgeState) Text(fallback string) string {
	b.mu.Lock()
	s := b.text
	b.mu.Unlock()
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
	b.text = text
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
				b.text = ""
				b.timer = nil
				b.mu.Unlock()
				if fallback != nil {
					*fallback = ""
				}
				if !win.IsDestroyed() {
					win.Invalidate()
				}
			})
		})
	}
	b.mu.Unlock()
}

// The recording glyph occupies 16 pt in the SDK's 26 pt control.
func recordToolButton(c *ui.Context) bool {
	btn := tahoe.IconToolControl(c, nil, locales.Record(), locales.RecordRegionTip(), false, false, ui.Transparent)
	btn.Children(func() {
		ui.Icon(c, iconRecord).Absolute().Top(5).Left(5).FontSize(16).TextColor(ui.RGB(220, 56, 51)).IgnoreInput(true)
	})
	return btn.Clicked()
}

func actionPillBtn(c *ui.Context, ic *ui.SVG, label, tip string, primary, subtleBg bool) bool {
	return tahoe.PillButton(c, ic, label, tip, 28, 9, 14, 12, primary, subtleBg)
}

func miniPillBtn(c *ui.Context, ic *ui.SVG, label string, primary bool) bool {
	return tahoe.PillButton(c, ic, label, "", 26, 10, 11.5, 11, primary, true)
}

func miniPillBtnLabeled(c *ui.Context, ic *ui.SVG, text, accessLabel string, primary bool) bool {
	return tahoe.PillButtonLabeled(c, ic, text, accessLabel, "", 26, 10, 11.5, 11, primary, true)
}

func strokeDotBtn(c *ui.Context, label, tip string, dotR float32, active bool) bool {
	p := tahoe.CurrentPalette(c)
	btn := ui.ButtonBase(c).
		Role(ui.RoleRadio).
		Checked(active).
		Label(label).
		Tooltip(tip).
		Size(26, 26).
		Radius(12).
		Shrink(0).
		Cursor(ui.CursorPointer)
	targetScale := float32(1.0)
	if btn.Pressed() {
		targetScale = 0.96
	}
	if sc := btn.AnimateTo("btn-sc", targetScale, tahoe.SpringPop()); sc != 1.0 && !c.Preferences().ReduceMotion {
		btn.Scale(sc, sc)
	}
	hovered := btn.Hovered()
	switch {
	case active:
		tahoe.ActiveChipChrome(c, btn, 12)
	case hovered:
		tahoe.SecondaryChrome(c, btn, true, 12)
	}
	btn.Draw(func(painter *ui.Painter, r ui.Rect) {
		col := p.TextSecondary
		if active {
			col = p.ActiveText
		}
		cx := r.X + r.W*0.5
		cy := r.Y + r.H*0.5
		painter.Fill(ui.Rect{X: cx - dotR, Y: cy - dotR, W: dotR * 2, H: dotR * 2}, col, dotR)
	})
	return btn.Clicked()
}

func pinMiniIconBtn(c *ui.Context, ic *ui.SVG, label, tip string) bool {
	p := tahoe.CurrentPalette(c)
	btn := ui.ButtonBase(c).
		Label(label).
		Tooltip(tip).
		Size(26, 26).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Radius(12).
		Shrink(0).
		Cursor(ui.CursorPointer)
	if btn.Pressed() && !c.Preferences().ReduceMotion {
		btn.Scale(0.96, 0.96)
	}
	if btn.Hovered() {
		tahoe.SecondaryChrome(c, btn, true, 12)
	}
	btn.Children(func() {
		ui.Icon(c, ic).FontSize(13.5).TextColor(p.Text)
	})
	return btn.Clicked()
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
