package main

import (
	"fmt"
	"image"
	"math"

	"github.com/Lumiaqian/mygo-ui-sdk/behaviors"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/beautify"
	"snipgo/internal/pinops"
	"snipgo/locales"
)

func (a *app) recognizePin(p *pinWin) {
	if p == nil || p.img == nil {
		return
	}
	var anchor image.Rectangle
	if p.win != nil && !p.win.IsDestroyed() {
		b := p.win.Bounds()
		anchor = image.Rect(b.X, b.Y, b.X+b.Width, b.Y+b.Height)
	}
	a.RecognizeImageAt(p.img, anchor)
}

func (a *app) paintPinHoverBar(c *ui.Context, p *pinWin) {
	pal := tahoe.CurrentPalette(c)
	tb := behaviors.Toolbar(c.Key("pin-hover-toolbar"), behaviors.ToolbarOptions{
		Label: locales.PinToolbar(),
	})
	bar := liquidGlassCapsule(
		c,
		tb.Root.Absolute().
			Right(8).Top(8).
			Height(32).
			Padding(0, 6).
			Gap(2).
			AlignItems(ui.Center).
			ZIndex(5),
		16,
		false,
	)
	_ = bar.Clicked()
	bar.Children(func() {
		// 1. 原生文件拖出手柄：按住直接将贴图作为 .png 文件拖进微信/Slack/浏览器/Finder！
		if len(p.png) > 0 {
			dragBtn := ui.Row(c).
				Label(locales.DragFile()).
				Tooltip(locales.DragPinTip()).
				Size(24, 24).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Radius(12).
				Shrink(0).
				Cursor(ui.CursorGrab)
			dragBtn.DragDataFrom(func() transfer.Data {
				// 拖出瞬间才导出，编辑中也包含未完成的标注
				return tempPNGDragData(p.exportPNG(), "SnipGo-Pin")
			})
			if dragBtn.Hovered() {
				tahoe.SecondaryChrome(c, dragBtn, true, 12)
			}
			dragBtn.Children(func() {
				ui.Icon(c, iconDragFile).FontSize(13.5).TextColor(pal.Text)
			})
		}
		// 2. 贴图原地二次矢量标注 / 一键主体抠图 / 套模板 / 像素对比
		if pinMiniIconBtn(c.Key("edit"), iconEdit, locales.EditAnnotations(), locales.EditAnnotationsTip()) {
			p.togglePinEdit()
		}
		if pinMiniIconBtn(c.Key("template"), iconTemplate, locales.ApplyTemplate(), locales.PinApplyTemplateTip()) {
			a.openPinTemplate(p)
		}
		if pinMiniIconBtn(c.Key("cutout"), iconCutout, locales.SubjectCutout(), locales.PinCutoutTip()) && !p.cutting {
			a.cutoutPinInPlace(p)
		}
		if len(a.pins) >= 2 && pinMiniIconBtn(c.Key("compare"), iconCompare, locales.WipeCompare(), locales.WipeCompareTip()) {
			a.togglePinCompare(p)
		}
		if pinMiniIconBtn(c.Key("ocr"), iconOCR, locales.Ocr(), locales.OcrPinTip()) {
			a.recognizePin(p)
		}
		if pinMiniIconBtn(c.Key("ghost"), iconGhost, locales.ClickThrough(), locales.ClickThroughTip()) {
			go mygo.RunOnMain(func() { a.togglePinPassthrough(p) })
		}
		if pinMiniIconBtn(c.Key("collapse"), iconCollapse, locales.CollapsePin(), locales.CollapsePinTip()) {
			go mygo.RunOnMain(func() { p.toggleCollapsed() })
		}
		if len(p.paletteColors) > 0 && pinMiniIconBtn(c.Key("palette"), iconPalette, locales.CopyCSS(), locales.CopyPaletteCSS()) {
			a.copyPaletteCSS(p)
		}
		if len(p.png) > 0 && pinMiniIconBtn(c.Key("copy"), iconCopy, locales.CopyPin(), locales.CopyImageTip()) {
			pngCopy := p.exportPNG()
			if mygo.App.IsReady() {
				go mygo.RunOnMain(func() { _ = mygo.Clipboard.WriteImage(pngCopy) })
			}
			p.setPinNotice(locales.CopiedImage())
		}
		if pinMiniIconBtn(c.Key("close"), iconClose, locales.ClosePin(), locales.ClosePinTip()) {
			go mygo.RunOnMain(func() {
				if p.win != nil && !p.win.IsDestroyed() {
					p.win.Close()
				}
			})
		}
	})
}

func (a *app) paintCollapsedPill(c *ui.Context, p *pinWin) {
	pal := tahoe.CurrentPalette(c)
	pill := liquidGlassCapsule(
		c,
		ui.Row(c).
			Size(collapsedPillW, collapsedPillH).
			Padding(0, 12).
			Gap(6).
			AlignItems(ui.Center).
			Justify(ui.SpaceBetween).
			DragWindow(),
		16,
		true,
	).Border(1, pal.PanelRim)
	if pill.WindowDoubleClicked() {
		go mygo.RunOnMain(func() { p.toggleCollapsed() })
	}
	pill.Children(func() {
		ui.Text(c, locales.PinDimensions(p.origW, p.origH)).
			Grow(1).MaxLines(1).Ellipsis("…").
			FontSize(tahoe.TextSize(c, 11.5)).
			FontFeatures("tnum").
			TextColor(pal.Text)
		if miniPillBtn(c, nil, locales.Expand(), false) {
			go mygo.RunOnMain(func() { p.toggleCollapsed() })
		}
	})
}

func (p *pinWin) toggleCollapsed() {
	if p.win == nil || p.win.IsDestroyed() {
		return
	}
	b := p.win.Bounds()
	p.collapsed = !p.collapsed
	if p.collapsed {
		p.rulerMode = false
		p.win.SetBounds(mygo.Rectangle{X: b.X, Y: b.Y, Width: collapsedPillW, Height: collapsedPillH})
	} else {
		p.win.SetBounds(mygo.Rectangle{X: b.X, Y: b.Y, Width: p.curW, Height: p.curH})
	}
	p.win.Invalidate()
	p.refreshShadowSoon()
}

func (a *app) togglePinPassthrough(p *pinWin) {
	if p == nil || p.win == nil || p.win.IsDestroyed() {
		return
	}
	p.clickThrough = !p.clickThrough
	if p.clickThrough {
		p.prevOpacity = p.opacity
		if p.opacity > 65 {
			p.opacity = 55
			p.win.SetOpacity(0.55)
		}
		p.win.SetIgnoreMouseEvents(true)
	} else {
		p.win.SetIgnoreMouseEvents(false)
		if p.prevOpacity > 0 {
			p.opacity = p.prevOpacity
			p.win.SetOpacity(float64(p.opacity) / 100)
		}
	}
	p.win.Invalidate()
	a.refreshMenu()
}

func (a *app) passthroughPinCount() int {
	n := 0
	for _, p := range a.pins {
		if p.clickThrough {
			n++
		}
	}
	return n
}

func (a *app) restorePassthroughPins() {
	for _, p := range a.pins {
		if p.clickThrough && p.win != nil && !p.win.IsDestroyed() {
			p.clickThrough = false
			p.win.SetIgnoreMouseEvents(false)
			if p.prevOpacity > 0 {
				p.opacity = p.prevOpacity
				p.win.SetOpacity(float64(p.opacity) / 100)
			}
			p.win.Invalidate()
		}
	}
	a.refreshMenu()
}

func (a *app) openPinTemplate(p *pinWin) {
	if p == nil || p.img == nil {
		return
	}
	var anchor image.Rectangle
	if p.win != nil && !p.win.IsDestroyed() {
		b := p.win.Bounds()
		anchor = image.Rect(b.X, b.Y, b.X+b.Width, b.Y+b.Height)
	} else {
		anchor = image.Rect(0, 0, p.origW, p.origH)
	}
	imgCopy := p.img
	go mygo.RunOnMain(func() {
		a.openTemplateWindow(imgCopy, anchor)
	})
}

func (p *pinWin) applyZoom(targetZoom, anchorX, anchorY float64) {
	if p == nil || p.collapsed || p.origW <= 0 || p.origH <= 0 {
		return
	}
	// 长图贴图初始缩放可能低于 0.2，下限取当前值以免滚轮时跳变
	nextZoom := max(min(0.2, p.zoom), min(5.0, targetZoom))
	newW := max(24, int(math.Round(float64(p.origW)*nextZoom)))
	newH := max(24, int(math.Round(float64(p.origH)*nextZoom)))
	changed := newW != p.curW || newH != p.curH || math.Abs(nextZoom-p.zoom) > 1e-4
	if p.win != nil && !p.win.IsDestroyed() && (newW != p.curW || newH != p.curH) {
		b := p.win.Bounds()
		rx := anchorX / float64(max(1, p.curW))
		ry := anchorY / float64(max(1, p.curH))
		newX := b.X + int(math.Round(anchorX-rx*float64(newW)))
		newY := b.Y + int(math.Round(anchorY-ry*float64(newH)))
		p.zoom = nextZoom
		p.curW = newW
		p.curH = newH
		p.win.SetBounds(mygo.Rectangle{X: newX, Y: newY, Width: newW, Height: newH})
		p.win.Invalidate()
		p.refreshShadowSoon()
	} else {
		p.zoom = nextZoom
		p.curW = newW
		p.curH = newH
	}
	if changed || math.Abs(nextZoom-1.0) < 1e-4 {
		p.setPinNotice(fmt.Sprintf("%d%%", int(math.Round(nextZoom*100))))
	}
}

func (a *app) popupPinMenu(p *pinWin) {
	if p == nil || p.win == nil || p.win.IsDestroyed() {
		return
	}
	opacityItems := make([]*mygo.MenuItem, 0, 4)
	for _, pct := range []int{100, 80, 55, 30} {
		pct := pct
		opacityItems = append(opacityItems, &mygo.MenuItem{
			Label:   fmt.Sprintf("%d%%", pct),
			Type:    mygo.MenuItemCheckbox,
			Checked: p.opacity == pct,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				p.opacity = pct
				if p.win != nil && !p.win.IsDestroyed() {
					p.win.SetOpacity(float64(pct) / 100)
				}
				p.setPinNotice(locales.OpacityPercent(float64(pct) / 100))
			},
		})
	}
	zoomPct := int(math.Round(p.zoom * 100))
	moreItems := []*mygo.MenuItem{
		{
			Label:       locales.PixelRuler(),
			Accelerator: "R",
			Type:        mygo.MenuItemCheckbox,
			Checked:     p.rulerMode,
			Disabled:    p.collapsed,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				p.rulerMode = !p.rulerMode
				if p.win != nil && !p.win.IsDestroyed() {
					p.win.Invalidate()
				}
			},
		},
		{
			Label:       locales.ApplyTemplateTip(),
			Accelerator: "B",
			Disabled:    p.img == nil,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.openPinTemplate(p)
			},
		},
		{
			Label:       locales.RestoreOriginalSize(),
			Accelerator: "Cmd+0",
			Badge:       locales.ZoomPercent(float64(zoomPct) / 100),
			Disabled:    zoomPct == 100 || p.collapsed,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				p.applyZoom(1.0, float64(p.curW)/2, float64(p.curH)/2)
			},
		},
	}

	var items []*mygo.MenuItem
	if len(p.paletteColors) > 0 {
		fmtSub := make([]*mygo.MenuItem, 0, 4)
		for _, f := range []beautify.ColorFormat{beautify.ColorHEX, beautify.ColorRGB, beautify.ColorOKLCH, beautify.ColorTailwind} {
			f := f
			fmtSub = append(fmtSub, &mygo.MenuItem{
				Label:   beautify.ColorFormatName(f),
				Type:    mygo.MenuItemCheckbox,
				Checked: p.paletteFmt == f,
				Click: func(*mygo.MenuItem, *mygo.Window) {
					p.paletteFmt = f
					p.setPinNotice(locales.ColorFormat(beautify.ColorFormatName(f)))
				},
			})
		}
		items = append(items,
			&mygo.MenuItem{
				Label: locales.CopyPaletteCSS(),
				Click: func(*mygo.MenuItem, *mygo.Window) {
					a.copyPaletteCSS(p)
				},
			},
			&mygo.MenuItem{
				Label:   locales.CopyFormat(),
				Submenu: fmtSub,
			},
			mygo.Separator(),
		)
	}

	baseItems := []*mygo.MenuItem{
		{
			Label:       locales.CopyImage(),
			Accelerator: "Cmd+C",
			Disabled:    len(p.png) == 0,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				_ = mygo.Clipboard.WriteImage(p.exportPNG())
				p.setPinNotice(locales.CopiedImage())
			},
		},
		{
			Label:       locales.EditAnnotationsMenu(),
			Accelerator: "E",
			Disabled:    p.collapsed,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				p.togglePinEdit()
			},
		},
		{
			Label:       locales.PinCutoutMenu(),
			Accelerator: "K",
			Disabled:    p.collapsed || p.img == nil || p.cutting,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.cutoutPinInPlace(p)
			},
		},
		{
			Label:       locales.PinCompareMenu(),
			Accelerator: "D",
			Type:        mygo.MenuItemCheckbox,
			Checked:     p.compareMode,
			Disabled:    p.collapsed || (!p.compareMode && len(a.pins) < 2),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.togglePinCompare(p)
			},
		},
		{
			Label:       locales.ExtractText(),
			Accelerator: "O",
			Disabled:    p.img == nil,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.recognizePin(p)
			},
		},
		{
			Label:       locales.SavePNGMenu(),
			Accelerator: "Cmd+S",
			Disabled:    len(p.png) == 0,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.SavePNG(p.exportPNG())
			},
		},
		mygo.Separator(),
		{
			Label:       locales.ClickThroughCompare(),
			Accelerator: "P",
			Type:        mygo.MenuItemCheckbox,
			Checked:     p.clickThrough,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.togglePinPassthrough(p)
			},
		},
		{
			Label:       locales.CollapsePinMenu(),
			Accelerator: "M",
			Type:        mygo.MenuItemCheckbox,
			Checked:     p.collapsed,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				p.toggleCollapsed()
			},
		},
		{
			Label:   locales.ToolsAndZoom(),
			Submenu: moreItems,
		},
		{
			Label:   locales.Opacity(),
			Submenu: opacityItems,
		},
		mygo.Separator(),
		{
			Label:       locales.Close(),
			Accelerator: "Esc",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if p.win != nil {
					p.win.Close()
				}
			},
		},
	}
	items = append(items, baseItems...)
	if len(a.pins) > 1 {
		items = append(items,
			mygo.Separator(),
			&mygo.MenuItem{
				Label: locales.StitchPinsHorizontal(),
				Click: func(*mygo.MenuItem, *mygo.Window) { a.mergeAllPins(true) },
			},
			&mygo.MenuItem{
				Label: locales.StitchPinsVertical(),
				Click: func(*mygo.MenuItem, *mygo.Window) { a.mergeAllPins(false) },
			},
			&mygo.MenuItem{
				Label: locales.CloseAllPins(),
				Click: func(*mygo.MenuItem, *mygo.Window) { a.closeAllPins() },
			},
		)
	}
	mygo.NewMenu(items).Popup(p.win)
}

// snapPinWindow 在拖拽移动贴图时自动与相邻贴图的四边/中线进行 8px 磁吸对齐。
func (a *app) snapPinWindow(p *pinWin) {
	if a.snappingPin || p == nil || p.win == nil || p.win.IsDestroyed() || len(a.pins) < 2 {
		return
	}
	b := p.win.Bounds()
	moving := image.Rect(b.X, b.Y, b.X+b.Width, b.Y+b.Height)
	others := make([]image.Rectangle, 0, len(a.pins)-1)
	for _, q := range a.pins {
		if q == p || q.win == nil || q.win.IsDestroyed() {
			continue
		}
		qb := q.win.Bounds()
		others = append(others, image.Rect(qb.X, qb.Y, qb.X+qb.Width, qb.Y+qb.Height))
	}
	snapped, sx, sy := pinops.SnapBounds(moving, others, 8)
	if !sx && !sy {
		return
	}
	a.snappingPin = true
	p.win.SetBounds(mygo.Rectangle{X: snapped.Min.X, Y: snapped.Min.Y, Width: b.Width, Height: b.Height})
	a.snappingPin = false
}
