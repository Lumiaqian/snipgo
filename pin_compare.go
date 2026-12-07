package main

import (
	"bytes"
	"image"
	"image/png"
	"math"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/pinops"
	"snipgo/locales"
)

// togglePinCompare 开关 Before/After 拉帘对比与像素 Diff 热力图模式（自动配对最近/重叠的另一张贴图）。
func (a *app) togglePinCompare(p *pinWin) {
	if p == nil || p.collapsed {
		return
	}
	if p.compareMode {
		p.exitCompareMode()
		return
	}
	peer := a.findComparePeer(p)
	if peer == nil || peer.img == nil || p.img == nil {
		a.sessionStatus(locales.CompareNeedsTwoPins)
		return
	}
	if p.editMode {
		p.finishPinEdit()
	}
	p.rulerMode = false
	p.compareMode = true
	p.compareDiff = false
	p.comparePeer = peer.img
	p.comparePeerBmp = ui.NewBitmap(peer.img)
	p.compareDiffRes = pinops.DiffResult{}
	p.compareDiffBmp = nil
	p.compareGen++
	p.startPixelDiff(peer.img, p.img)
	if p.compareSplit <= 0.02 || p.compareSplit >= 0.98 {
		p.compareSplit = 0.5
	}
	if p.win != nil && !p.win.IsDestroyed() {
		p.win.Focus()
		p.repaint()
	}
}

// startPixelDiff 在后台计算整图像素 Diff，完成后回到主线程应用；
// 对比已退出/重进、或配对图与当前图已变化时丢弃结果。
func (p *pinWin) startPixelDiff(peerImg, selfImg *image.NRGBA) {
	gen := p.compareGen
	p.comparePending = true
	runBackground(func() {
		res := pinops.RenderPixelDiff(peerImg, selfImg, 12)
		runOnMain(func() {
			if !p.compareMode || p.compareGen != gen || p.comparePeer != peerImg || p.img != selfImg {
				return
			}
			p.comparePending = false
			p.compareDiffRes = res
			if res.Image != nil {
				p.compareDiffBmp = ui.NewBitmap(res.Image)
			}
			p.repaint()
		})
	})
}

func (p *pinWin) exitCompareMode() {
	p.compareGen++
	p.comparePending = false
	p.compareDiffRes = pinops.DiffResult{}
	p.compareMode = false
	p.compareDiff = false
	p.compareDrag = false
	p.comparePeer = nil
	p.comparePeerBmp = nil
	p.compareDiffBmp = nil
	p.repaint()
}

func (a *app) findComparePeer(self *pinWin) *pinWin {
	if self == nil {
		return nil
	}
	var selfR image.Rectangle
	if self.win != nil && !self.win.IsDestroyed() {
		b := self.win.Bounds()
		selfR = image.Rect(b.X, b.Y, b.X+b.Width, b.Y+b.Height)
	}
	var best *pinWin
	bestScore := math.MaxFloat64
	for _, q := range a.pins {
		if q == self || q.collapsed || q.img == nil {
			continue
		}
		score := 0.0
		if q.win != nil && !q.win.IsDestroyed() && !selfR.Empty() {
			qb := q.win.Bounds()
			qr := image.Rect(qb.X, qb.Y, qb.X+qb.Width, qb.Y+qb.Height)
			inter := selfR.Intersect(qr)
			if !inter.Empty() {
				// 有重叠的贴图最优先配对（重叠面积越大越优先）。
				score = -float64(inter.Dx() * inter.Dy())
			} else {
				dx := float64((selfR.Min.X+selfR.Max.X)/2 - (qr.Min.X+qr.Max.X)/2)
				dy := float64((selfR.Min.Y+selfR.Max.Y)/2 - (qr.Min.Y+qr.Max.Y)/2)
				score = math.Hypot(dx, dy)
			}
		}
		if score < bestScore {
			bestScore = score
			best = q
		}
	}
	return best
}

func (a *app) paintPinCompareLayer(p *pinWin) {
	c := ui.Current()
	w := func() float32 { return c.Size().Get().Width }
	split := func() float32 { _ = p.viewChanged.Get(); return max(2, min(w()-2, float32(p.compareSplit)*w())) }
	ui.DynamicOn(func() *ui.Bitmap {
		_ = p.viewChanged.Get()
		if p.compareDiff {
			return p.compareDiffBmp
		}
		return nil
	}, func(heatmap *ui.Bitmap) {
		if heatmap != nil {
			ui.Image(heatmap).Style(s.Width(s.Fill), s.Height(s.Fill)).IgnoreInput(true)
			return
		}
		if p.bmp != nil {
			ui.Image(p.bmp).Style(s.Width(s.Fill), s.Height(s.Fill)).IgnoreInput(true)
		}
		if p.comparePeerBmp != nil {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(split), s.Height(s.Fill), s.Overflow(s.Clip)).
				IgnoreInput(true).Children(func() { ui.Image(p.comparePeerBmp).Style(s.Width(w), s.Height(s.Fill)) })
		}
		handle := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.ZIndex(4),
			s.Cursor(s.CursorResizeEW)).OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 || ev.Mods == ui.Ctrl {
					return
				}
				p.compareDrag = true
			case ui.PointerMove:
				if !p.compareDrag {
					return
				}
			case ui.PointerRelease, ui.PointerCancel:
				p.compareDrag = false
				return
			}
			if w() > 0 {
				p.compareSplit = max(.02, min(.98, float64(ev.X)/float64(w())))
				p.repaint()
			}
		})
		handle.Children(func() {
			ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(split), s.Top(0), s.Width(2), s.Height(s.Fill),
				s.Background(s.RGBA(255, 255, 255, .95)))
			ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(func() float32 { return split() - 13 }),
				s.Top(func() float32 { return c.Size().Get().Height/2 - 13 }), s.Width(26), s.Height(26),
				s.Align(s.Center), s.Justify(s.Center), s.Radius(13), s.Background(s.RGBA(22, 24, 30, .94)),
				s.BorderWidth(1), s.BorderColor(s.RGB(255, 255, 255))).Children(func() {
				ui.Text("↔").Style(s.FontSize(12), s.FontWeight(700), s.TextColor(s.RGB(255, 255, 255)))
			})
			for i, label := range []string{locales.CompareA(), locales.CompareB()} {
				pos := s.Left(6)
				if i == 1 {
					pos = s.Right(6)
				}
				liquidGlassCapsule(ui.Row().Style(s.Position(s.Absolute), pos, s.Top(6), s.Padding(3, 7)).
					IgnoreInput(true), 10, false).Children(func() { ui.Text(label).Style(s.FontSize(textSize(10.5))) })
			}
		})
	})
	selected := ui.NewSignal(0)
	ui.Watch(func() bool { _ = p.viewChanged.Get(); return p.compareDiff }, func(diff, _ bool) {
		i := 0
		if diff {
			i = 1
		}
		selected.Set(i)
	})
	toggle := func(diff bool) { p.compareDiff = diff; p.repaint() }
	tahoe.FloatingCapsule(ui.Row().Role(ui.RoleToolbar).Label(locales.PinCompareToolbar()).
		Style(s.Position(s.Absolute), s.Right(6), s.Bottom(6), s.MaxWidth(func() float32 { return max(20, w()-12) }), s.Padding(4),
			s.Align(s.Center), s.Gap(4), s.ZIndex(8)), 16, s.Palette.Border).Children(func() {
		ui.Show(func() bool { return w() < textSizeFor(c, 260) }, func() {
			miniPillBtn(nil, locales.PinCompareToolbar(), false).Menu(func(menu *ui.Menu) {
				menu.Item(locales.Wipe()).Radio(!p.compareDiff).OnClick(func() { toggle(false) })
				menu.Item(pinDiffLabel(p)).Radio(p.compareDiff).OnClick(func() { toggle(true) })
				menu.Item(locales.Copy()).OnClick(func() { a.copyCompareComposite(p) })
				menu.Item(locales.Exit()).OnClick(p.exitCompareMode)
			})
		}, func() {
			ui.DynamicOn(func() string { _ = p.viewChanged.Get(); return pinDiffLabel(p) }, func(label string) {
				tahoe.SegmentedControl(selected, tahoe.SegmentedOptions{Key: "pin-compare-view",
					Label: locales.PinCompareToolbar(), Compact: true, Labels: []string{locales.Wipe(), label}}).
					OnChange(func() { toggle(selected.Peek() == 1) })
			})
			pinMiniIconBtn(iconCopy, locales.Copy(), "").OnClick(func() { a.copyCompareComposite(p) })
			pinMiniIconBtn(iconClose, locales.Exit(), "").OnClick(p.exitCompareMode)
		})
	})
}

func pinDiffLabel(p *pinWin) string {
	if p.comparePending {
		return locales.HeatmapWorking()
	}
	return locales.HeatmapPercent(p.compareDiffRes.DiffPercent)
}

// copyCompareComposite 复制当前对比结果；合成与 PNG 编码在后台完成，剪贴板与历史在主线程写入。
func (a *app) copyCompareComposite(p *pinWin) {
	if p == nil || !p.compareMode || p.img == nil {
		return
	}
	diff := p.compareDiff
	if diff && p.comparePending {
		a.sessionStatus(locales.HeatmapWait)
		return
	}
	diffImg := p.compareDiffRes.Image
	peer, cur, split := p.comparePeer, p.img, p.compareSplit
	scale := max(1.0, float64(cur.Bounds().Dx())/float64(max(1, p.origW)))
	runBackground(func() {
		out := diffImg
		if !diff {
			out = pinops.RenderSplitCompare(peer, cur, split, scale)
		}
		if out == nil || out.Bounds().Empty() {
			return
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, out); err != nil {
			return
		}
		data := buf.Bytes()
		w, h := out.Bounds().Dx(), out.Bounds().Dy()
		runOnMain(func() {
			_ = mygo.Clipboard.WriteImage(data)
			a.recordHistory(data, w, h, 0)
			a.sessionStatus(locales.CopiedComparison)
			p.setPinNotice(locales.CopiedComparisonImage())
		})
	})
}
