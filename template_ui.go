package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"strings"

	"github.com/Lumiaqian/mygo-ui-sdk/behaviors"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/beautify"
	"snipgo/internal/config"
	"snipgo/locales"
)

const (
	templateWinW = 940
	templateWinH = 664
)

type templateWindow struct {
	win           *mygo.Window
	srcImg        *image.NRGBA
	srcScale      float64
	previewSrc    *image.NRGBA
	previewScale  float64
	opts          beautify.TemplateOptions
	renderedOpts  beautify.TemplateOptions
	renderedValid bool
	previewImg    *image.NRGBA
	previewBmp    *ui.Bitmap
	fullCacheOpts beautify.TemplateOptions
	fullCacheImg  *image.NRGBA
	fullCachePNG  []byte
	exporting     bool // 整图导出（渲染 + PNG 编码）正在后台进行
	statusBadge   string
	badge         badgeState
	enter         *tahoe.PanelEnterState
}

func (tw *templateWindow) setStatusBadge(msg string) {
	var fallback *string
	if tw.win == nil {
		fallback = &tw.statusBadge
	}
	tw.badge.Set(msg, tw.win, fallback)
}

type tplChoiceMatch struct{}

func (a *app) templateOptionsFromConfig() beautify.TemplateOptions {
	if a.hasTplOpts {
		return a.lastTplOpts
	}
	opts := beautify.DefaultTemplateOptions()
	if k, ok := beautify.ParseTemplateKind(a.cfg.TemplateKind); ok {
		opts.Kind = k
	}
	if themes := beautify.TemplateThemes(opts.Kind); len(themes) > 0 && a.cfg.TemplateTheme >= 0 {
		opts.Theme = a.cfg.TemplateTheme % len(themes)
	}
	opts.Padding = beautify.ParseTemplatePadding(a.cfg.TemplatePadding)
	opts.ShowDate = !a.cfg.TemplateHideDate
	return opts
}

func (a *app) persistTemplatePrefs(opts beautify.TemplateOptions) {
	a.lastTplOpts = opts
	a.hasTplOpts = true
	kindKey := beautify.TemplateKindKey(opts.Kind)
	padKey := beautify.TemplatePaddingKey(opts.Padding)
	hideDate := !opts.ShowDate
	if a.cfg.TemplateKind == kindKey && a.cfg.TemplateTheme == opts.Theme && a.cfg.TemplatePadding == padKey && a.cfg.TemplateHideDate == hideDate {
		return
	}
	a.cfg.TemplateKind = kindKey
	a.cfg.TemplateTheme = opts.Theme
	a.cfg.TemplatePadding = padKey
	a.cfg.TemplateHideDate = hideDate
	if sw := a.setWin; sw != nil {
		sw.draft.TemplateKind = kindKey
		sw.draft.TemplateTheme = opts.Theme
		sw.draft.TemplatePadding = padKey
		sw.draft.TemplateHideDate = hideDate
	}
	if a.userDataDir != "" {
		_ = config.Save(a.userDataDir, a.cfg)
	}
}

func (a *app) openTemplateWindow(img *image.NRGBA, anchor image.Rectangle) {
	if img == nil || img.Bounds().Empty() {
		return
	}
	a.closeTemplateWindow()

	opts := a.templateOptionsFromConfig()

	scale := 2.0
	if !anchor.Empty() && anchor.Dx() > 0 {
		scale = max(1.0, min(3.0, float64(img.Bounds().Dx())/float64(anchor.Dx())))
	}
	prevSrc, factor := downscaleForPreview(img, 620)
	prevScale := max(0.85, scale*factor)

	tw := &templateWindow{
		srcImg:       img,
		srcScale:     scale,
		previewSrc:   prevSrc,
		previewScale: prevScale,
		opts:         opts,
		enter:        &tahoe.PanelEnterState{},
	}
	tw.refreshPreview()
	a.tplWin = tw

	pos := a.placeCenteredPanel(templateWinW, templateWinH)
	tw.win = mygo.NewWindow(mygo.WindowOptions{
		Title:                locales.TemplateWindowTitle(),
		Width:                templateWinW,
		Height:               templateWinH,
		X:                    pos.X,
		Y:                    pos.Y,
		TitleBarStyle:        mygo.TitleBarHiddenInset,
		TrafficLightPosition: &mygo.Point{X: 16, Y: 16},

		Panel:       false,
		AlwaysOnTop: true,

		MinWidth:  800,
		MinHeight: 540,
		Content: ui.View(func(c *ui.Context) {
			a.paintTemplateView(c, tw)
		}),
	})
	tw.win.OnClosed(func() {
		if a.tplWin == tw {
			a.tplWin = nil
		}
	})
	applyContentTheme(tw.win, themeStateFromConfig(a.cfg))
	if mygo.App.IsReady() {
		mygo.App.Focus()
	}
	tw.win.Focus()
}

func (a *app) closeTemplateWindow() {
	if a.tplWin != nil {
		old := a.tplWin
		a.tplWin = nil
		a.persistTemplatePrefs(old.opts)
		if old.win != nil && !old.win.IsDestroyed() {
			old.win.Close()
		}
	}
}

func (tw *templateWindow) refreshPreview() {
	if tw.previewSrc == nil {
		return
	}
	tw.previewImg = beautify.RenderTemplate(tw.previewSrc, tw.previewScale, tw.opts)
	if tw.previewImg != nil {
		tw.previewBmp = ui.NewBitmap(tw.previewImg)
	}
	tw.renderedOpts = tw.opts
	tw.renderedValid = true
}

// renderTemplateExport 渲染模板整图并编码 PNG（耗时，勿在主线程调用）。
func renderTemplateExport(src *image.NRGBA, scale float64, opts beautify.TemplateOptions) (*image.NRGBA, []byte) {
	out := beautify.RenderTemplate(src, scale, opts)
	if out == nil || out.Bounds().Empty() {
		return nil, nil
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, nil
	}
	return out, buf.Bytes()
}

// ensureFullExport 同步取得整图 PNG，仅用于必须立即返回数据的拖出场景（拖拽数据回调无法异步）。
func (tw *templateWindow) ensureFullExport() []byte {
	if tw.fullCacheImg != nil && len(tw.fullCachePNG) > 0 && tw.fullCacheOpts == tw.opts {
		return tw.fullCachePNG
	}
	out, pngBytes := renderTemplateExport(tw.srcImg, tw.srcScale, tw.opts)
	if len(pngBytes) == 0 {
		return nil
	}
	tw.fullCacheImg, tw.fullCachePNG, tw.fullCacheOpts = out, pngBytes, tw.opts
	return pngBytes
}

// withFullExport 取得整图与 PNG 后回调 done（主线程）。缓存命中时同步回调；
// 否则在后台渲染并编码，期间显示“正在导出…”并忽略重复触发。
// 导出完成时窗口已关闭或参数已变化则丢弃本次动作（结果仍写入对应参数的缓存）。
func (a *app) withFullExport(tw *templateWindow, done func(out *image.NRGBA, pngBytes []byte)) {
	if tw.fullCacheImg != nil && len(tw.fullCachePNG) > 0 && tw.fullCacheOpts == tw.opts {
		done(tw.fullCacheImg, tw.fullCachePNG)
		return
	}
	if tw.exporting {
		return
	}
	tw.exporting = true
	if tw.win != nil && !tw.win.IsDestroyed() {
		tw.win.Invalidate()
	}
	src, scale, opts := tw.srcImg, tw.srcScale, tw.opts
	runBackground(func() {
		out, pngBytes := renderTemplateExport(src, scale, opts)
		runOnMain(func() {
			tw.exporting = false
			if tw.win != nil && !tw.win.IsDestroyed() {
				tw.win.Invalidate()
			}
			if len(pngBytes) == 0 {
				if a.tplWin == tw && tw.opts == opts {
					tw.setStatusBadge(locales.TemplateExportFailed())
				}
				return
			}
			tw.fullCacheImg, tw.fullCachePNG, tw.fullCacheOpts = out, pngBytes, opts
			if a.tplWin != tw || tw.opts != opts {
				return
			}
			done(out, pngBytes)
		})
	})
}

func (a *app) copyTemplateResult(tw *templateWindow) {
	a.persistTemplatePrefs(tw.opts)
	a.withFullExport(tw, func(out *image.NRGBA, pngBytes []byte) {
		_ = mygo.Clipboard.WriteImage(pngBytes)
		a.recordHistory(pngBytes, out.Bounds().Dx(), out.Bounds().Dy(), tw.srcScale)
		tw.setStatusBadge(locales.TemplateImageCopiedSize(out.Bounds().Dx(), out.Bounds().Dy()))
		a.sessionStatus(locales.TemplateCopied)
		if tw.win != nil && !tw.win.IsDestroyed() {
			tw.win.Invalidate()
		}
	})
}

func (a *app) saveTemplateResult(tw *templateWindow) {
	a.saveTemplateResultWithMode(tw, false)
}

func (a *app) saveTemplateResultWithMode(tw *templateWindow, saveAs bool) {
	a.persistTemplatePrefs(tw.opts)
	a.withFullExport(tw, func(out *image.NRGBA, pngBytes []byte) {
		a.recordHistory(pngBytes, out.Bounds().Dx(), out.Bounds().Dy(), tw.srcScale)
		if saveAs {
			a.SavePNGAs(pngBytes)
		} else {
			a.SavePNG(pngBytes)
		}
		tw.setStatusBadge(locales.TemplateSaving())
		if tw.win != nil && !tw.win.IsDestroyed() {
			tw.win.Invalidate()
		}
	})
}

func (a *app) pinTemplateResult(tw *templateWindow) {
	a.persistTemplatePrefs(tw.opts)
	a.withFullExport(tw, func(out *image.NRGBA, pngBytes []byte) {
		a.recordHistory(pngBytes, out.Bounds().Dx(), out.Bounds().Dy(), tw.srcScale)
		sc := max(1.0, tw.srcScale)
		dipW := max(100, int(math.Round(float64(out.Bounds().Dx())/sc)))
		dipH := max(80, int(math.Round(float64(out.Bounds().Dy())/sc)))
		at := pinPlacementNearCursorOnScreen(dipW, dipH)
		a.ShowPin(out, pngBytes, at, dipW, dipH)
		tw.setStatusBadge(locales.TemplatePinned())
		if tw.win != nil && !tw.win.IsDestroyed() {
			tw.win.Invalidate()
		}
	})
}

func (a *app) paintTemplateView(c *ui.Context, tw *templateWindow) {
	c.Root().Background(ui.Transparent)
	withAppTheme(c, func() {
		if handlePanelWindowShortcuts(c, func() { a.closeTemplateWindow() }) {
			return
		}

		typing := c.FocusTakesText()
		cmdC := c.Shortcut(ui.Cmd, ui.KeyC)
		cmdShiftS := c.Shortcut(ui.Cmd|ui.Shift, ui.KeyS)
		cmdS := c.Shortcut(ui.Cmd, ui.KeyS)
		cmdT := c.Shortcut(ui.Cmd, ui.KeyT)
		cmdEnter := c.Shortcut(ui.Cmd, ui.KeyEnter)
		plainEnter := !typing && c.Shortcut(0, ui.KeyEnter)
		plainT := !typing && c.Shortcut(0, ui.KeyT)

		if (!typing && cmdC) || cmdEnter || plainEnter {
			a.copyTemplateResult(tw)
		} else if cmdShiftS {
			a.saveTemplateResultWithMode(tw, true)
		} else if cmdS {
			a.saveTemplateResult(tw)
		} else if cmdT || plainT {
			a.pinTemplateResult(tw)
		}

		if !tw.renderedValid || tw.opts != tw.renderedOpts {
			tw.refreshPreview()
			a.persistTemplatePrefs(tw.opts)
		}

		winW, winH := templateWinW, templateWinH
		if tw.win != nil && !tw.win.IsDestroyed() {
			b := tw.win.Bounds()
			if b.Width > 0 && b.Height > 0 {
				winW, winH = b.Width, b.Height
			}
		}

		p := tahoe.CurrentPalette(c)
		root := tahoe.PanelEnter(c, tahoe.ContentPanel(c, tw.win), tw.enter)

		root.Children(func() {
			// 1. 顶部无框拖拽标题栏（右侧轻量状态徽标）
			tahoe.PanelHeader(c, iconTemplate, locales.TemplateWindowTitle(), func() {
				badge := tw.badge.Text(tw.statusBadge)
				if tw.exporting {
					badge = locales.TemplateExporting()
				}
				tahoe.StatusBadge(c, badge, true)
			})

			// 2. 主体左右分栏：左侧独立圆角透明预览画布 + 右侧参数侧边栏
			mainRow := ui.Row(c).Grow(1).Padding(0, 18, 0, 18).Gap(14).AlignItems(ui.Stretch)
			mainRow.Children(func() {
				const sideW = 312
				stageW := max(260, winW-sideW-68)
				stageH := max(220, winH-48-54-36)

				stage := ui.Box(c).
					Grow(1).
					FillHeight().
					Radius(tahoe.ConcentricRadius(tahoe.WindowRadius(tw.win, panelCornerRadius), 16, 6)).
					Clip().
					Background(stageBackground(c, p.Dark)).
					Border(1, p.CardBorder).
					InsetShadow(0, 1, 0, 0, p.CardTopRim).
					Padding(16, 16).
					AlignItems(ui.Center).
					Justify(ui.Center)
				stage.Children(func() {
					ui.Box(c).Absolute().Left(0).Top(0).Fill().IgnoreInput(true).Draw(paintStudioDotBackdrop)

					if tw.previewBmp != nil && tw.previewImg != nil {
						pb := tw.previewImg.Bounds()
						fitW, fitH := fitBox(pb.Dx(), pb.Dy(), float32(stageW), float32(stageH))
						ui.Image(c, tw.previewBmp).
							Size(fitW, fitH).
							Fit(ui.Contain).
							Radius(6).
							Shadow(0, 14, 34, 0, ui.RGBA(0, 0, 0, 0.55)).
							Shadow(0, 3, 8, 0, ui.RGBA(0, 0, 0, 0.32))
					}

				})

				// 右侧：参数侧边栏（带上下渐进滚动边缘模糊）
				sideWrap := ui.Box(c).Width(sideW).FillHeight().Clip()
				sideWrap.Children(func() {
					sidebar := ui.Scroll(c).Fill().Padding(2, 2, 8, 2).ScrollbarInsets(2, 0, 6)
					sidebar.Children(func() {
						col := ui.Column(c).Gap(6)
						col.Children(func() {
							// A. 模板网格（2列×3行，全部 6 套模板一屏直达）
							sectionTitle(c, locales.TemplateStyle())
							metas := beautify.TemplatesIn(c.Locale())
							tplGroup := behaviors.RadioGroup(c.Key("tpl-kind-group"), behaviors.RadioGroupOptions{
								Label:       locales.TemplateStyle(),
								Orientation: ui.Vertical,
							})
							tplGroup.Root.Gap(4).Children(func() {
								for r := 0; r < len(metas); r += 2 {
									r := r
									row := ui.Row(c.Key(4000 + r)).Gap(5)
									row.Children(func() {
										a.paintTemplateChoiceCard(c.Key(4100+r), tplGroup, tw, metas[r])
										if r+1 < len(metas) {
											a.paintTemplateChoiceCard(c.Key(4100+r+1), tplGroup, tw, metas[r+1])
										} else {
											ui.Box(c).Grow(1)
										}
									})
								}
							})

							// B. 纸张 / 风格配色
							themes := beautify.TemplateThemesIn(tw.opts.Kind, c.Locale())
							if len(themes) > 0 {
								curIdx := ((tw.opts.Theme % len(themes)) + len(themes)) % len(themes)
								themeRow := ui.Row(c).AlignItems(ui.Center).Gap(8)
								themeRow.Children(func() {
									sectionTitle(c, locales.PaperStyle())
									ui.Spacer(c)
									ui.Text(c, themes[curIdx].Name).FontSize(tahoe.TextSize(c, 11)).FontWeight(500).TextColor(p.ActiveText)
								})
								themeGroup := behaviors.RadioGroup(c.Key("tpl-theme-group"), behaviors.RadioGroupOptions{
									Label: locales.PaperStyle(),
								})
								themeGroup.Root.Gap(8).AlignItems(ui.Center).Children(func() {
									for i, th := range themes {
										i, th := i, th
										active := i == curIdx
										btn := themeGroup.Item(c.Key(4300+i), th.Name, active, behaviors.RadioItemOptions{
											Tooltip: th.Name,
										}).
											Size(28, 20).
											Radius(10).
											Padding(2, 2).
											AlignItems(ui.Center).
											Justify(ui.Center).
											Background(ui.RGB(th.Preview.R, th.Preview.G, th.Preview.B)).
											Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.24)).
											Cursor(ui.CursorPointer)
										targetScale := float32(1.0)
										if btn.Pressed() {
											targetScale = 0.94
										} else if active || btn.Hovered() {
											targetScale = 1.07
										}
										if sc := btn.AnimateTo("tpl-sw-sc", targetScale, tahoe.SpringPop()); sc != 1.0 && !c.Preferences().ReduceMotion {
											btn.Scale(sc, sc)
										}
										bdTarget := p.SubtleBorder
										if active {
											bdTarget = p.Accent
										} else if btn.Hovered() {
											bdTarget = p.ActiveBorder
										}
										btn.Border(2, btn.AnimateColor("tpl-sw-bd", bdTarget, tahoe.ColorMorph()))
										if active {
											btn.InsetShadow(0, 0, 0, 1.5, ui.RGB(255, 255, 255))
										}
										btn.Children(func() {
											ui.Box(c).Size(6.5, 6.5).Radius(3.25).Background(ui.RGB(th.Accent.R, th.Accent.G, th.Accent.B))
										})
										if btn.Clicked() {
											tw.opts.Theme = i
										}
									}
								})
							}

							// C. 文案编辑（标题 / 配文）
							meta := beautify.TemplateMetaByKindIn(tw.opts.Kind, c.Locale())
							sectionTitle(c, locales.CardText())
							txtCard := tahoe.Card(c, ui.Column(c).Padding(8, 11).Gap(5))
							txtCard.Children(func() {
								ui.Column(c).Gap(2).Children(func() {
									ui.Text(c, locales.Title()).FontSize(tahoe.TextSize(c, 10.5)).FontWeight(500).TextColor(p.TextMuted)
									tahoe.TextInput(c.Key("tpl-title"), &tw.opts.Title).
										Label(locales.CardTitle()).
										Height(27).
										Padding(0, 10).
										FontSize(12).
										Placeholder(meta.TitlePlaceholder)
								})

								ui.Column(c).Gap(2).Children(func() {
									ui.Text(c, locales.Caption()).FontSize(tahoe.TextSize(c, 10.5)).FontWeight(500).TextColor(p.TextMuted)
									tahoe.TextInput(c.Key("tpl-caption"), &tw.opts.Caption).
										Label(locales.CardCaption()).
										Height(27).
										Padding(0, 10).
										FontSize(12).
										Placeholder(meta.CaptionPlaceholder)
								})

								if strings.TrimSpace(tw.opts.Title) != "" || strings.TrimSpace(tw.opts.Caption) != "" {
									clearRow := ui.Row(c).Justify(ui.End)
									clearRow.Children(func() {
										if miniPillBtn(c, nil, locales.ClearText(), false) {
											tw.opts.Title = ""
											tw.opts.Caption = ""
										}
									})
								}
							})

							// D. 版式与日期选项
							sectionTitle(c, locales.LayoutOptions())
							optCard := tahoe.Card(c, ui.Column(c).Padding(8, 11).Gap(7))
							optCard.Children(func() {
								tahoe.Switch(c, "tpl-date", &tw.opts.ShowDate, locales.ShowDateWatermark())
								padSel := 1
								switch tw.opts.Padding {
								case beautify.PadCompact:
									padSel = 0
								case beautify.PadWide:
									padSel = 2
								}
								padVals := []beautify.TemplatePadding{beautify.PadCompact, beautify.PadNormal, beautify.PadWide}
								ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
									ui.Text(c, locales.Padding()).FontSize(tahoe.TextSize(c, 12)).TextColor(p.TextSecondary)
									ui.Spacer(c)
									if picked := tahoe.Segmented(c, "tpl-pad", padSel, []string{locales.Compact(), locales.Standard(), locales.Wide()}); picked >= 0 {
										tw.opts.Padding = padVals[picked]
									}
								})
							})
						})
					})
				})
			})

			// 3. 底部浮动导出动作栏（支持直接拖出 PNG）
			footer := ui.Row(c).Height(54).Padding(0, 18).Gap(8).AlignItems(ui.Center).ZIndex(2)
			footer.Children(func() {
				dragBtn := ui.Row(c).
					Label(locales.DragPNG()).
					Tooltip(locales.DragTemplateHint()).
					Height(28).
					Padding(0, 11).
					Gap(5).
					AlignItems(ui.Center).
					Cursor(ui.CursorGrab)
				dragChip := tahoe.SecondaryChrome(c, dragBtn, dragBtn.Hovered(), 14)
				dragChip.DragDataFrom(func() transfer.Data {
					pngBytes := tw.ensureFullExport()
					return tempPNGDragData(pngBytes, "SnipGo-Template")
				})
				dragChip.Children(func() {
					ui.Icon(c, iconDragFile).FontSize(13.5).TextColor(p.Text)
					ui.Text(c, locales.DragPNGVisible()).FontSize(tahoe.TextSize(c, 11.5)).FontWeight(500).NoWrap().TextColor(p.Text)
				})

				meta := beautify.TemplateMetaByKindIn(tw.opts.Kind, c.Locale())
				themes := beautify.TemplateThemesIn(tw.opts.Kind, c.Locale())
				themeName := ""
				if len(themes) > 0 {
					themeName = themes[tw.opts.Theme%len(themes)].Name
				}
				estInfo := meta.Name
				if themeName != "" {
					estInfo = locales.FormatSeparator(estInfo, themeName)
				}
				if tw.srcImg != nil && tw.previewImg != nil && tw.previewSrc != nil && tw.previewSrc.Bounds().Dx() > 0 {
					ratio := float64(tw.srcImg.Bounds().Dx()) / float64(tw.previewSrc.Bounds().Dx())
					estW := int(math.Round(float64(tw.previewImg.Bounds().Dx()) * ratio))
					estH := int(math.Round(float64(tw.previewImg.Bounds().Dy()) * ratio))
					estInfo = locales.TemplatePreviewDimensions(estInfo, estW, estH)
				}
				ui.Text(c, estInfo).FontSize(tahoe.TextSize(c, 11)).TextColor(p.TextSecondary).SingleLine()
				ui.Spacer(c)

				if actionPillBtn(c, iconSave, locales.SavePNG(), locales.SaveTemplateTip(), false, true) {
					a.saveTemplateResult(tw)
				}
				if actionPillBtn(c, iconPin, locales.Pin(), locales.PinTemplateTip(), false, true) {
					a.pinTemplateResult(tw)
				}
				if actionPillBtn(c, iconCheck, locales.CopyRenderedImage(), locales.CopyTemplateTip(), true, false) {
					a.copyTemplateResult(tw)
				}
			})
		})
	})
}

func (a *app) paintTemplateChoiceCard(c *ui.Context, group behaviors.RadioGroupParts, tw *templateWindow, meta beautify.TemplateMeta) {
	p := tahoe.CurrentPalette(c)
	active := tw.opts.Kind == meta.Kind
	btn := group.Item(c, meta.Name, active, behaviors.RadioItemOptions{
		Tooltip: meta.ShortDesc,
	}).
		Grow(1).
		Height(33).
		AlignItems(ui.Center).
		Radius(11).
		Cursor(ui.CursorPointer)
	targetScale := float32(1.0)
	if btn.Pressed() {
		targetScale = 0.965
	}
	if sc := btn.AnimateTo("tpl-card-sc", targetScale, tahoe.SpringPop()); sc != 1.0 && !c.Preferences().ReduceMotion {
		btn.Scale(sc, sc)
	}
	if !active {
		bgTarget := p.CardBg
		if btn.Hovered() {
			bgTarget = p.CardBgHover
		}
		btn.Background(btn.AnimateColor("tpl-card-bg", bgTarget, tahoe.ColorMorph())).
			Border(1, p.CardBorder).
			InsetShadow(0, 1, 0, 0, p.CardTopRim)
	}
	btn.Children(func() {
		if active {
			ui.Box(c.Key(fmt.Sprintf("tpl-act-%d", meta.Kind))).
				Absolute().Fill().
				Radius(12).
				Background(p.ActiveBg).
				Border(1, p.ActiveBorder).
				InsetShadow(0, 1, 0, 0, p.CardTopRim).
				ZIndex(0).
				IgnoreInput(true).
				Transition(ui.ElementTransition{
					Match:     tplChoiceMatch{},
					Animation: &springSnappy,
				})
		}
		ic := templateIconFor(meta.Kind)
		icCol := p.TextSecondary
		titleCol := p.Text
		if active {
			icCol = p.ActiveText
			titleCol = p.ActiveText
		}
		ui.Row(c).FillWidth().Padding(0, 9).Gap(6).AlignItems(ui.Center).ZIndex(1).Children(func() {
			ui.Icon(c, ic).FontSize(14).Shrink(0).TextColor(icCol)
			ui.Text(c, meta.Name).FontSize(tahoe.TextSize(c, 11.5)).FontWeight(600).NoWrap().MaxLines(1).Ellipsis("…").Grow(1).TextColor(titleCol)
		})
	})
	if btn.Clicked() {
		tw.opts.Kind = meta.Kind
		tw.opts.Theme = 0
	}
}

func templateIconFor(k beautify.TemplateKind) *ui.SVG {
	switch k {
	case beautify.TemplateWindow:
		return iconBrowser
	case beautify.TemplateEditorial:
		return iconEditorial
	case beautify.TemplateTerminal:
		return iconTerminal
	case beautify.TemplateReview:
		return iconReview
	case beautify.TemplateSpotlight:
		return iconSlide
	default:
		return iconPolaroid
	}
}

func downscaleForPreview(src *image.NRGBA, maxSide int) (*image.NRGBA, float64) {
	if src == nil || src.Bounds().Empty() || maxSide <= 0 {
		return src, 1.0
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	longSide := max(sw, sh)
	if longSide <= maxSide {
		return src, 1.0
	}
	factor := float64(maxSide) / float64(longSide)
	dw := max(32, int(math.Round(float64(sw)*factor)))
	dh := max(32, int(math.Round(float64(sh)*factor)))
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		sy := b.Min.Y + min(sh-1, int((float64(y)+0.5)/factor))
		for x := range dw {
			sx := b.Min.X + min(sw-1, int((float64(x)+0.5)/factor))
			dst.SetNRGBA(x, y, src.NRGBAAt(sx, sy))
		}
	}
	return dst, factor
}

func fitBox(w, h int, maxW, maxH float32) (float32, float32) {
	if w <= 0 || h <= 0 || maxW <= 0 || maxH <= 0 {
		return maxW, maxH
	}
	rw := maxW / float32(w)
	rh := maxH / float32(h)
	r := min(rw, rh)
	return max(16, float32(w)*r), max(16, float32(h)*r)
}
