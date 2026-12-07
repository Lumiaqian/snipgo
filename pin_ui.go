package main

import (
	"fmt"
	"image"
	"math"

	"github.com/Lumiaqian/mygo-ui-sdk/behaviors"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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

func (a *app) paintPinHoverBar(p *pinWin) {
	c := ui.Current()
	type action struct {
		icon       *ui.SVG
		label, tip string
		run        func()
	}
	edit := action{iconEdit, locales.EditAnnotations(), locales.EditAnnotationsTip(), p.togglePinEdit}
	template := action{iconTemplate, locales.ApplyTemplate(), locales.PinApplyTemplateTip(), func() { a.openPinTemplate(p) }}
	copyImage := action{iconCopy, locales.CopyPin(), locales.CopyImageTip(), func() {
		data := p.exportPNG()
		if mygo.App.IsReady() {
			_ = mygo.Clipboard.WriteImage(data)
		}
		p.setPinNotice(locales.CopiedImage())
	}}
	closePin := action{iconClose, locales.ClosePin(), locales.ClosePinTip(), p.close}
	optional := []action{
		{iconCutout, locales.SubjectCutout(), locales.PinCutoutTip(), func() {
			if !p.cutting {
				a.cutoutPinInPlace(p)
			}
		}},
		{iconOCR, locales.Ocr(), locales.OcrPinTip(), func() { a.recognizePin(p) }},
		{iconGhost, locales.ClickThrough(), locales.ClickThroughTip(), func() { a.togglePinPassthrough(p) }},
		{iconCollapse, locales.CollapsePin(), locales.CollapsePinTip(), p.toggleCollapsed},
	}
	if len(p.paletteColors) > 0 {
		optional = append(optional, action{iconPalette, locales.CopyCSS(), locales.CopyPaletteCSS(), func() { a.copyPaletteCSS(p) }})
	}
	type layout struct {
		slots                    int
		tiny, hasPNG, canCompare bool
	}
	const barGap, barInset, barPad, barStroke = float32(2), float32(6), float32(4), float32(1)
	ui.DynamicOn(func() layout {
		_ = p.viewChanged.Get()
		size := c.Size().Get()
		side := min(float32(34), textSizeFor(c, 26))
		edge, pad := barInset, barPad
		tiny := size.Height < 44 || size.Width < 58
		if tiny {
			side, edge, pad = 20, 1, 0
		}
		outer := 2 * (edge + pad + barStroke)
		return layout{max(1, int((size.Width-outer+barGap)/(side+barGap))), tiny, len(p.png) > 0, len(a.pins) >= 2}
	}, func(m layout) {
		box := behaviors.Toolbar(behaviors.ToolbarOptions{Label: locales.PinToolbar()})
		edge, pad := barInset, barPad
		if m.tiny {
			edge, pad = 1, 0
		}
		render := func(item action) {
			pinMiniIconBtn(item.icon, item.label, item.tip).OnClick(item.run)
		}
		liquidGlassCapsule(box.Root.Key("pin-hover-toolbar").Style(s.Position(s.Absolute), s.Right(edge), s.Top(edge), s.ZIndex(5),
			s.MaxWidth(func() float32 { return max(1, c.Size().Get().Width-2*edge) }),
			s.Padding(pad), s.Gap(barGap), s.Align(s.Center)).OnPointer(func(ui.PointerEvent) {}), 16, false).Children(func() {
			count := len(optional) + 3
			if m.hasPNG {
				count += 2
			}
			if m.canCompare {
				count++
			}
			if m.slots >= count && !m.tiny {
				if m.hasPNG {
					a.pinFileDrag(p)
				}
				render(edit)
				render(template)
				for _, item := range optional {
					render(item)
				}
				if m.canCompare {
					render(action{iconCompare, locales.WipeCompare(), locales.WipeCompareTip(), func() { a.togglePinCompare(p) }})
				}
				if m.hasPNG {
					render(copyImage)
				}
				render(closePin)
				return
			}
			if !m.tiny {
				if m.slots >= 5 && m.hasPNG {
					a.pinFileDrag(p)
				}
				if m.slots >= 4 {
					render(edit)
				}
				if m.slots >= 6 {
					if len(p.paletteColors) > 0 {
						render(action{iconPalette, locales.CopyCSS(), locales.CopyPaletteCSS(), func() { a.copyPaletteCSS(p) }})
					} else {
						render(template)
					}
				}
				if m.slots >= 3 && m.hasPNG {
					render(copyImage)
				}
			}
			more := ui.ButtonBase().Label(locales.MorePinActions()).Tooltip(locales.MorePinActions())
			side := textSize(26)
			size := func() float32 { return min(34, side()) }
			if m.tiny {
				size = func() float32 { return 20 }
			}
			more.Style(s.Width(size), s.Height(size), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center), s.Radius(99),
				s.Hover(s.Background(s.Palette.SurfaceHover))).Menu(func(menu *ui.Menu) { buildPinMenu(menu, a.pinMenuItems(p), p.win) }).
				Children(func() { ui.Text("⋯").Style(s.FontSize(17), s.FontWeight(600)) })
			if !m.tiny && m.slots >= 2 {
				render(closePin)
			}
		})
	})
}

func (a *app) pinFileDrag(p *pinWin) {
	pinMiniIconBtn(iconDragFile, locales.DragFile(), locales.DragPinTip()).
		Style(s.Cursor(s.CursorGrab)).DragDataFrom(func() transfer.Data {
		return tempPNGDragData(p.exportPNG(), "SnipGo-Pin")
	})
}

func (a *app) paintCollapsedPill(p *pinWin) {
	liquidGlassCapsule(ui.Row().DragWindow().OnWindowDoubleClick(p.toggleCollapsed).
		Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 10), s.Gap(6), s.Align(s.Center), s.Justify(s.SpaceBetween)),
		16, true).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Text(locales.PinDimensions(p.origW, p.origH)).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"),
			s.FontSize(textSize(11.5)), s.FontFeatures("tnum"))
		miniPillBtn(nil, locales.Expand(), false).OnClick(p.toggleCollapsed)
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
		scale := max(1, mygo.Theme.Preferences().TextScale)
		p.win.SetBounds(mygo.Rectangle{X: b.X, Y: b.Y, Width: int(math.Ceil(collapsedPillW * scale)), Height: int(math.Ceil(collapsedPillH * scale))})
	} else {
		p.win.SetBounds(mygo.Rectangle{X: b.X, Y: b.Y, Width: p.curW, Height: p.curH})
	}
	p.repaint()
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
	p.repaint()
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
			p.repaint()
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
		p.repaint()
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
	if p != nil && p.win != nil && !p.win.IsDestroyed() {
		mygo.NewMenu(a.pinMenuItems(p)).Popup(p.win)
	}
}

func buildPinMenu(menu *ui.Menu, items []*mygo.MenuItem, win *mygo.Window) {
	for _, item := range items {
		if item.Type == mygo.MenuItemSeparator {
			menu.Separator()
			continue
		}
		if len(item.Submenu) > 0 {
			menu.Submenu(item.Label, func(sub *ui.Menu) { buildPinMenu(sub, item.Submenu, win) }).Disabled(item.Disabled)
			continue
		}
		entry := menu.Item(item.Label).Disabled(item.Disabled)
		if item.Type == mygo.MenuItemCheckbox {
			entry.Checked(item.Checked)
		}
		if item.Badge != "" {
			entry.Trailing(item.Badge)
		}
		if key, err := ui.ParseKeyShortcut(item.Accelerator); err == nil && item.Accelerator != "" {
			entry.Shortcut(key.Mods, key.Key)
		}
		if item.Click != nil {
			entry.OnClick(func() { item.Click(item, win) })
		}
	}
}

func (a *app) pinMenuItems(p *pinWin) []*mygo.MenuItem {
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
					p.repaint()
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
	return items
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
