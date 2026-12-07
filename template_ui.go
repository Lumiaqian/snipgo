package main

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"strings"

	"github.com/Lumiaqian/mygo-ui-sdk/behaviors"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/beautify"
	"snipgo/internal/config"
	"snipgo/locales"
)

const (
	templateWinW = 940
	templateWinH = 664
	templateMinW = 800
	templateMinH = 540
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
	options       *ui.Signal[beautify.TemplateOptions]
	preview       ui.Signal[*ui.Bitmap]
	busy          ui.Signal[bool]
}

func (tw *templateWindow) setStatusBadge(msg string) {
	var fallback *string
	if tw.win == nil {
		fallback = &tw.statusBadge
	}
	tw.badge.Set(msg, tw.win, fallback)
}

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

		MinWidth:  templateMinW,
		MinHeight: templateMinH,
		Content: ui.View(func() {
			a.paintTemplateView(tw)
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
	tw.preview.Set(tw.previewBmp)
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
	tw.busy.Set(true)
	src, scale, opts := tw.srcImg, tw.srcScale, tw.opts
	runBackground(func() {
		out, pngBytes := renderTemplateExport(src, scale, opts)
		runOnMain(func() {
			tw.exporting = false
			tw.busy.Set(false)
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
	})
}

func (a *app) paintTemplateView(tw *templateWindow) {
	c := ui.Current()
	lang := c.Locale()
	if tw.options == nil {
		tw.options = ui.NewSignal(tw.opts)
	}
	if !tw.renderedValid || tw.renderedOpts != tw.opts {
		tw.refreshPreview()
	}

	withAppTheme(func() {
		handlePanelWindowShortcuts(a.closeTemplateWindow)
		copyImage := func() { a.copyTemplateResult(tw) }
		save := func() { a.saveTemplateResult(tw) }
		pin := func() { a.pinTemplateResult(tw) }
		ui.Shortcut(ui.Cmd, ui.KeyC, copyImage)
		ui.Shortcut(ui.Cmd, ui.KeyEnter, copyImage)
		ui.Shortcut(0, ui.KeyEnter, copyImage)
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyS, func() { a.saveTemplateResultWithMode(tw, true) })
		ui.Shortcut(ui.Cmd, ui.KeyS, save)
		ui.Shortcut(ui.Cmd, ui.KeyT, pin)
		ui.Shortcut(0, ui.KeyT, pin)
		tahoe.PanelEnter(tahoe.ContentPanel(tw.win)).Children(func() {
			tahoe.PanelHeader(iconTemplate, locales.TemplateWindowTitle(), func() {
				ui.DynamicOn(func() string {
					if tw.busy.Get() {
						return locales.TemplateExporting()
					}
					return tw.badge.Text(tw.statusBadge)
				}, func(msg string) { tahoe.StatusBadge(msg, true) })
			})
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(0, 18), s.Gap(12), s.Align(s.Stretch)).Children(func() {
				tahoe.Card(ui.Box()).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Overflow(s.Clip), s.Padding(12),
					s.Background(s.LightDark(s.RGB(236, 240, 247), s.RGB(19, 22, 29)))).Children(func() {
					ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0)).IgnoreInput(true).Draw(paintStudioDotBackdrop)
					ui.DynamicOn(tw.preview.Get, func(bitmap *ui.Bitmap) {
						if bitmap != nil {
							ui.Image(bitmap).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill)).IgnoreInput(true)
						}
					})
				})
				ui.ScrollView().Style(s.Width(s.Percent(44)), s.MinWidth(310), s.MaxWidth(406),
					s.MinHeight(0), s.Shrink(0)).ScrollbarInsets(s.Pad(2, 1, 8, 0)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Padding(0, 11, 12, 0), s.Gap(7)).Children(func() {
						a.templateControls(tw, lang)
					})
				})
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(8, 18), s.Shrink(0)).Children(func() {
				actionPillBtn(iconDragFile, locales.DragPNGVisible(), locales.DragTemplateHint(), false, true).
					Label(locales.DragPNG()).Disabled(&tw.busy).
					Style(s.Cursor(s.CursorGrab)).DragDataFrom(func() transfer.Data {
					return tempPNGDragData(tw.ensureFullExport(), "SnipGo-Template")
				})
				ui.Text(func() string {
					opts := tw.options.Get()
					label := beautify.TemplateMetaByKindIn(opts.Kind, lang).Name
					if themes := beautify.TemplateThemesIn(opts.Kind, lang); len(themes) > 0 {
						label = locales.FormatSeparator(label, themes[opts.Theme%len(themes)].Name)
					}
					if tw.srcImg != nil && tw.previewImg != nil && tw.previewSrc != nil && tw.previewSrc.Bounds().Dx() > 0 {
						ratio := float64(tw.srcImg.Bounds().Dx()) / float64(tw.previewSrc.Bounds().Dx())
						return locales.TemplatePreviewDimensions(label,
							int(math.Round(float64(tw.previewImg.Bounds().Dx())*ratio)),
							int(math.Round(float64(tw.previewImg.Bounds().Dy())*ratio)))
					}
					return label
				}).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"),
					s.FontSize(textSize(11)), s.TextColor(s.Palette.TextMuted)).TooltipTruncated()
				actionPillBtn(iconSave, locales.SavePNG(), locales.SaveTemplateTip(), false, true).Disabled(&tw.busy).OnClick(save)
				actionPillBtn(iconPin, locales.Pin(), locales.PinTemplateTip(), false, true).Disabled(&tw.busy).OnClick(pin)
				actionPillBtn(iconCheck, locales.CopyRenderedImage(), locales.CopyTemplateTip(), true, false).Disabled(&tw.busy).OnClick(copyImage)
			})
		})
	})
}

func (a *app) templateControls(tw *templateWindow, lang string) {
	update := func() {
		tw.refreshPreview()
		tw.options.Set(tw.opts)
		a.persistTemplatePrefs(tw.opts)
	}
	sectionTitle := func(label string) {
		ui.Text(label).Role(ui.RoleHeading).Style(s.FontSize(textSize(11.5)), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
	}
	sectionTitle(locales.TemplateStyle())
	group := behaviors.RadioGroup(behaviors.RadioGroupOptions{Label: locales.TemplateStyle(), Orientation: ui.Vertical})
	group.Root.Style(s.Columns(s.Tracks(s.Fr(1), s.Fr(1))), s.Gap(5)).Children(func() {
		for _, meta := range beautify.TemplatesIn(lang) {
			active := func() bool { return tw.options.Get().Kind == meta.Kind }
			group.Item(meta.Name, active, behaviors.RadioItemOptions{Tooltip: meta.ShortDesc}).Key(beautify.TemplateKindKey(meta.Kind)).
				Style(s.MinWidth(0), s.MinHeight(textSize(33)), s.Padding(4, 7), s.Gap(5), s.Align(s.Center), s.Radius(10),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Cursor(s.CursorPointer),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Checked(s.Background(s.Palette.Selection), s.BorderColor(s.Palette.Accent))).
				OnClick(func() { tw.opts.Kind = meta.Kind; tw.opts.Theme = 0; update() }).
				Children(func() {
					ui.Icon(templateIconFor(meta.Kind)).AccessHidden(true).Style(s.FontSize(textSize(13)), s.Shrink(0))
					ui.Text(meta.Name).Style(s.FontSize(textSize(11.5)), s.FontWeight(600), s.MinWidth(0), s.Grow(1))
				})
		}
	})
	ui.DynamicOn(func() beautify.TemplateKind { return tw.options.Get().Kind }, func(kind beautify.TemplateKind) {
		themes := beautify.TemplateThemesIn(kind, lang)
		if len(themes) == 0 {
			return
		}
		sectionTitle(locales.PaperStyle())
		choices := behaviors.RadioGroup(behaviors.RadioGroupOptions{Label: locales.PaperStyle()})
		choices.Root.Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
			for i, theme := range themes {
				choices.Item(theme.Name, func() bool { return tw.options.Get().Theme%len(themes) == i },
					behaviors.RadioItemOptions{Tooltip: theme.Name}).Key(i).Style(
					s.Width(28), s.Height(20), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
					s.Background(s.RGB(theme.Preview.R, theme.Preview.G, theme.Preview.B)), s.BorderWidth(1),
					s.BorderColor(s.Palette.Border), s.Checked(s.BorderWidth(2), s.BorderColor(s.Palette.Accent))).
					OnClick(func() { tw.opts.Theme = i; update() }).Children(func() {
					ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(s.RGB(theme.Accent.R, theme.Accent.G, theme.Accent.B)))
				})
			}
		})
	})

	title, caption := ui.NewSignal(tw.opts.Title), ui.NewSignal(tw.opts.Caption)
	tahoe.SettingsSection(locales.CardText(), func() {
		ui.Column().Style(s.Padding(4, 0), s.Gap(4)).Children(func() {
			ui.Text(locales.Title()).Style(s.FontSize(textSize(11.5)), s.TextColor(s.Palette.TextMuted))
			tahoe.TextInput(title).Placeholder(func() string {
				return beautify.TemplateMetaByKindIn(tw.options.Get().Kind, lang).TitlePlaceholder
			}).OnChange(func() { tw.opts.Title = title.Peek(); update() }).
				Style(s.Width(s.Fill), s.MinHeight(textSize(27))).Label(locales.CardTitle())
		})
	}, func() {
		ui.Column().Style(s.Padding(4, 0), s.Gap(4)).Children(func() {
			ui.Text(locales.Caption()).Style(s.FontSize(textSize(11.5)), s.TextColor(s.Palette.TextMuted))
			tahoe.TextInput(caption).Placeholder(func() string {
				return beautify.TemplateMetaByKindIn(tw.options.Get().Kind, lang).CaptionPlaceholder
			}).OnChange(func() { tw.opts.Caption = caption.Peek(); update() }).
				Style(s.Width(s.Fill), s.MinHeight(textSize(27))).Label(locales.CardCaption())
			ui.Show(func() bool { return strings.TrimSpace(title.Get()) != "" || strings.TrimSpace(caption.Get()) != "" }, func() {
				miniPillBtn(nil, locales.ClearText(), false).Style(s.AlignSelf(s.End)).OnClick(func() {
					title.Set("")
					caption.Set("")
					tw.opts.Title, tw.opts.Caption = "", ""
					update()
				})
			})
		})
	})
	tahoe.SettingsSection(locales.LayoutOptions(), func() {
		date := ui.NewSignal(tw.opts.ShowDate)
		tahoe.Switch("show-date", date, locales.ShowDateWatermark()).Style(s.Padding(5, 0)).
			OnChange(func() { tw.opts.ShowDate = date.Peek(); update() })
	}, func() {
		values := []beautify.TemplatePadding{beautify.PadCompact, beautify.PadNormal, beautify.PadWide}
		selected := settingSelection(func() beautify.TemplatePadding { return tw.options.Get().Padding }, values, 1)
		segmentedSettingsRow("template-padding", locales.Padding(), selected,
			[]string{locales.Compact(), locales.Standard(), locales.Wide()}, func() {
				tw.opts.Padding = values[selected.Peek()]
				update()
			})
	})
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
