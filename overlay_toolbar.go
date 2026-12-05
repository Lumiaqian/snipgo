package main

import (
	"fmt"
	"image"
	"math"
	"snipgo/internal/annotate"

	"github.com/Lumiaqian/mygo-ui-sdk/behaviors"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo/ui"
)

func (a *app) paintStartupSource(c *ui.Context) func() {
	selected := 0
	if a.session.IsLive() {
		selected = 1
	}
	changed := tahoe.CompactSegmented(c.Key("startup-preview-source"), "截图画面", selected, []string{"启动画面", "实时画面"})
	if changed < 0 {
		return nil
	}
	return func() { a.setStartupPreview(changed == 0) }
}

func (a *app) paintToolbar(c *ui.Context, o *overlay) func() {
	sel, locked, ok := a.session.ActiveRect()
	if !ok || !locked || a.session.Dragging() || a.session.AnnotatingDrag() {
		return nil
	}
	anchorPt := image.Pt(sel.Max.X-1, sel.Max.Y-1)
	if !a.ownsPoint(o, anchorPt) {
		return nil
	}
	win := image.Rect(0, 0, o.bounds.Dx(), o.bounds.Dy())
	_, border := dimBands(win, localSelection(o.bounds, sel))
	if border.Empty() {
		return nil
	}

	ac := a.session.Annotations()
	hasSelected := ac.Selected >= 0
	showStyleControls := ac.Tool != annotate.ToolNone || hasSelected
	showSubBar := showStyleControls
	showStartupSource := a.session.HasStartupFrame()
	const (
		estBarW = 774
		edgeGap = 8
	)
	mainBarH := max(float32(40), 8+tahoe.TextSize(c, 28))
	subBarH := max(float32(38), 8+tahoe.TextSize(c, 26))
	totalH := mainBarH
	if showSubBar {
		totalH = mainBarH + 6 + subBarH
	}
	if showStartupSource {
		totalH += 6 + mainBarH
	}
	pos := toolbarTopLeft(win, border, estBarW, int(math.Ceil(float64(totalH))))
	anchorRight := border.Max.X >= min(win.Max.X-edgeGap, estBarW+edgeGap*2)

	var chosen func()
	wrap := ui.Column(c.Key("overlay-toolbar-wrap")).Absolute().
		Top(float32(pos.Y)).
		ZIndex(10).
		Gap(6)
	if anchorRight {
		wrap.Right(float32(max(edgeGap, win.Max.X-border.Max.X))).AlignItems(ui.End)
	} else {
		leftX := max(edgeGap, min(border.Min.X, win.Max.X-estBarW-edgeGap))
		wrap.Left(float32(leftX)).AlignItems(ui.Start)
	}

	nativeGlass := o.bitmap == nil
	wrap.Children(func() {
		mainTB := behaviors.Toolbar(c.Key("overlay-main-toolbar"), behaviors.ToolbarOptions{
			Label: "标注工具栏",
		})
		capsule := func(children func()) {
			bar := liquidGlassCapsule(c, ui.Row(c).Height(mainBarH).Padding(4, 8).Gap(1.5).AlignItems(ui.Center).Shrink(0), mainBarH/2, nativeGlass)
			_ = bar.Clicked()
			bar.Children(children)
		}
		mainTB.Root.Gap(8).Children(func() {
			capsule(func() {
				tools := [...]struct {
					label string
					tip   string
					icon  *ui.SVG
					tool  annotate.Tool
				}{
					{"框", "矩形框 (1)", iconRect, annotate.ToolRect},
					{"圆", "椭圆框 (2)", iconEllipse, annotate.ToolEllipse},
					{"箭头", "箭头指示 (3)", iconArrow, annotate.ToolArrow},
					{"荧光", "荧光马克笔 (4)", iconHighlighter, annotate.ToolPen},
					{"序号", "自动步骤序号 (5)", iconStep, annotate.ToolStep},
					{"打码", "像素马赛克 (6)", iconMosaic, annotate.ToolMosaic},
					{"擦除", "无痕擦除文字 (9)", iconErase, annotate.ToolErase},
					{"聚光", "聚光灯高亮 (8)", iconSpotlight, annotate.ToolSpotlight},
					{"文字", "文字批注 (7)", iconText, annotate.ToolText},
					{"放大", "局部放大镜特写 (0)", iconLoupe, annotate.ToolLoupe},
				}
				for i, t := range tools {
					if tahoe.IconToolButton(c.Key(100+i), t.icon, t.label, t.tip, ac.Tool == t.tool, false) {
						a.commitOrCloseTextEdit()
						ac.ClearSelection()
						if ac.Tool == t.tool {
							ac.Tool = annotate.ToolNone
						} else {
							ac.Tool = t.tool
						}
						a.invalidateAll()
					}
				}
			})
			capsule(func() {
				// 撤销槽位保持固定 30×30 宽度，防止绘制首笔后整个工具栏发生水平跳动。
				canUndo := ac.CanUndo()
				if tahoe.IconToolButton(c, iconUndo, "撤销", "撤销上一笔 (⌘Z)", false, !canUndo) && canUndo {
					ac.Undo()
					a.invalidateAll()
				}

				tahoe.ToolbarDivider(c)

				if tahoe.IconToolButton(c, iconShield, "脱敏", "自动识别并遮盖 API Key / 手机 / 邮箱 / IP (X)", false, a.redacting) && !a.redacting {
					a.commitOrCloseTextEdit()
					a.autoRedactSelection()
				}
				if tahoe.IconToolButton(c, iconCutout, "抠图", "离线 AI 主体抠图并贴为异形贴纸 (K)", false, false) {
					a.commitOrCloseTextEdit()
					chosen = a.session.Cutout
				}
				if a.session.CanWindowOnly() {
					if tahoe.IconToolButton(c, iconWindowOnly, "单窗", "纯净单窗抠图（去壁纸遮挡）(W)", a.session.WindowOnly(), false) {
						a.session.ToggleWindowOnly()
						a.invalidateAll()
					}
				}
				if tahoe.IconToolButton(c, iconTemplate, "模板", "套用便签 / 拍立得 / 浏览器 / 分享卡等模板 (B)", false, false) {
					a.commitOrCloseTextEdit()
					chosen = a.session.Template
				}
				if !a.session.IsLive() {
					if tahoe.IconToolButton(c, iconRuler, "标尺", "像素间距测量尺", a.session.MeasureMode(), false) {
						a.session.ToggleMeasure()
						a.invalidateAll()
					}
				}
				if tahoe.IconToolButton(c, iconScrollCap, "长图", "滚动长截图 (L)", false, false) {
					a.commitOrCloseTextEdit()
					selCopy := sel
					chosen = func() { a.startScrollCapture(selCopy) }
				}
				if recordToolButton(c) {
					a.commitOrCloseTextEdit()
					chosen = func() { a.startRecording(sel) }
				}

				tahoe.ToolbarDivider(c)

				if actionPillBtn(c, iconOCR, "识图", "提取图中文字与二维码 (O)", false, true) {
					a.commitOrCloseTextEdit()
					chosen = a.session.OCR
				}
				if actionPillBtn(c, iconPin, "贴图", "钉在桌面悬浮贴图 (T)", false, true) {
					a.commitOrCloseTextEdit()
					chosen = a.session.Pin
				}
				if tahoe.IconToolButton(c, iconSave, "保存", "保存为 PNG (⌘S)", false, false) {
					a.commitOrCloseTextEdit()
					chosen = a.session.Save
				}
				if tahoe.IconToolButton(c, iconClose, "取消", "取消 (Esc)", false, false) {
					chosen = a.session.Cancel
				}
				if actionPillBtn(c, iconCheck, "复制", "复制到剪贴板 (Enter)", true, false) {
					a.commitOrCloseTextEdit()
					chosen = a.session.Copy
				}
			})

		})
		if showStartupSource {
			ui.Row(c.Key("startup-preview-after-selection")).Height(mainBarH).AlignItems(ui.Center).Children(func() {
				if action := a.paintStartupSource(c); action != nil {
					chosen = action
				}
			})
		}
		if showSubBar {
			subTB := behaviors.Toolbar(c.Key("overlay-style-toolbar"), behaviors.ToolbarOptions{
				Label: "标注样式栏",
			})
			sub := liquidGlassCapsule(
				c,
				subTB.Root.
					Height(subBarH).
					Padding(4, 10).
					Gap(7).
					AlignItems(ui.Center).
					Shrink(0),
				19,
				nativeGlass,
			)
			_ = sub.Clicked()
			sub.Children(func() {
				if showStyleControls {
					paintAnnotStyleControls(
						c,
						subTB,
						ac,
						hasSelected,
						"palette",
						200,
						"删除标注",
						"loupe-zoom",
						a.invalidateAll,
					)
				}
			})
		}
	})
	return chosen
}

func paintAnnotStyleControls(
	c *ui.Context,
	tb behaviors.ToolbarParts,
	ac *annotate.Canvas,
	hasSelected bool,
	palettePrefix string,
	strokeKeyBase int,
	delLabel string,
	loupeKey string,
	onChange func(),
) {
	uiPal := tahoe.CurrentPalette(c)
	curCol := ac.Color
	curStroke := ac.Stroke
	if selIt, ok := ac.SelectedItem(); ok {
		curCol = selIt.Color
		curStroke = selIt.Stroke
	}
	for i, pal := range annotate.Palette {
		pal := pal
		active := curCol == pal
		dot := tb.RadioItem(
			c.Key(fmt.Sprintf("%s-%d", palettePrefix, i)),
			fmt.Sprintf("颜色 %d", i+1),
			active,
			behaviors.ToolbarItemOptions{
				Tooltip: fmt.Sprintf("颜色 #%02X%02X%02X", pal.R, pal.G, pal.B),
			},
		).
			Size(18, 18).Radius(9).
			Shrink(0).
			Background(ui.RGB(pal.R, pal.G, pal.B)).
			Cursor(ui.CursorPointer)
		if dot.Pressed() {
			dot.Scale(0.92, 0.92)
		}
		if active {
			dot.Border(2, uiPal.Accent).
				InsetShadow(0, 0, 0, 1.5, ui.RGB(255, 255, 255))
		} else {
			dot.Border(1, uiPal.SubtleBorder)
		}
		if dot.Clicked() {
			ac.SetColor(pal)
			if onChange != nil {
				onChange()
			}
		}
	}
	tahoe.ToolbarDivider(c)
	for i, st := range [...]struct {
		label string
		tip   string
		w     float64
		dotR  float32
	}{
		{"细", "细笔画", 2.0, 2.0},
		{"中", "中笔画", 3.0, 3.5},
		{"粗", "粗笔画", 6.0, 5.2},
	} {
		if strokeDotBtn(c.Key(strokeKeyBase+i), st.label, st.tip, st.dotR, math.Abs(curStroke-st.w) < 0.4) {
			ac.SetStroke(st.w)
			if onChange != nil {
				onChange()
			}
		}
	}
	if hasSelected {
		tahoe.ToolbarDivider(c)
		if tahoe.IconToolButton(c, iconTrash, delLabel, "删除当前选中的标注 (⌫)", false, false) {
			ac.DeleteSelected()
			if onChange != nil {
				onChange()
			}
		}
	}
	selIt, hasSelIt := ac.SelectedItem()
	if ac.Tool == annotate.ToolLoupe || (hasSelIt && selIt.Tool == annotate.ToolLoupe) {
		tahoe.ToolbarDivider(c)
		curZoom := ac.LoupeZoom
		if hasSelIt && selIt.Tool == annotate.ToolLoupe && selIt.Zoom > 0 {
			curZoom = selIt.Zoom
		}
		zoomVals := [...]float64{2.0, 2.5, 3.0, 4.0}
		zoomSel := 0
		for i, z := range zoomVals {
			if math.Abs(curZoom-z) < 0.15 {
				zoomSel = i
				break
			}
		}
		if picked := tahoe.CompactSegmented(c, loupeKey, zoomSel, []string{"2×", "2.5×", "3×", "4×"}); picked >= 0 && picked != zoomSel {
			ac.SetLoupeZoom(zoomVals[picked])
			if onChange != nil {
				onChange()
			}
		}
	}
}
