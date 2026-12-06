package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"log"
	"strings"
	"unicode/utf8"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/beautify"
	"snipgo/internal/uitext"
	"snipgo/internal/vision"
	"snipgo/locales"
)

const (
	ocrWinW = 500
	ocrWinH = 380
)

type ocrViewMode int

const (
	ocrModePlain ocrViewMode = iota
	ocrModeMarkdown
	ocrModeTSV
)

type ocrWindow struct {
	win          *mygo.Window
	thumb        *ui.Bitmap
	srcImg       *image.NRGBA
	loading      bool
	err          error
	text         string
	plainText    string
	mdText       string
	mdReady      bool
	tsvText      string
	tsvReady     bool
	table        vision.Table
	hasTable     bool
	mode         ocrViewMode
	showRaw      bool
	links        []string
	showAllLinks bool
	copiedBadge  string
	badge        badgeState
	enter        *tahoe.PanelEnterState
	onCopyText   func(string)
}

func (ow *ocrWindow) setCopiedBadge(msg string) {
	var fallback *string
	if ow.win == nil {
		fallback = &ow.copiedBadge
	}
	ow.badge.Set(msg, ow.win, fallback)
}

func (ow *ocrWindow) ensureModeBuffers() {
	if !ow.mdReady {
		if ow.mode == ocrModeMarkdown && ow.text != "" {
			ow.mdText = ow.text
		} else if ow.hasTable {
			ow.mdText = ow.table.Markdown()
		}
		ow.mdReady = true
	}
	if !ow.tsvReady {
		if ow.mode == ocrModeTSV && ow.text != "" {
			ow.tsvText = ow.text
		} else if ow.hasTable {
			ow.tsvText = ow.table.TSV()
		}
		ow.tsvReady = true
	}
}

func (ow *ocrWindow) switchMode(next ocrViewMode) {
	ow.ensureModeBuffers()
	switch ow.mode {
	case ocrModePlain:
		ow.plainText = ow.text
	case ocrModeMarkdown:
		ow.mdText = ow.text
	case ocrModeTSV:
		ow.tsvText = ow.text
	}
	ow.mode = next
	switch next {
	case ocrModeMarkdown:
		ow.text = ow.mdText
	case ocrModeTSV:
		ow.text = ow.tsvText
	default:
		ow.text = ow.plainText
	}
}

func isMarkdownSeparatorRow(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	hasDash := false
	for _, cell := range cells {
		c := strings.TrimSpace(cell)
		if c == "" {
			continue
		}
		c = strings.TrimPrefix(c, ":")
		c = strings.TrimSuffix(c, ":")
		if len(c) < 2 || strings.Trim(c, "-") != "" {
			return false
		}
		hasDash = true
	}
	return hasDash
}

func parseEditedTable(mode ocrViewMode, raw string) (vision.Table, bool) {
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	var rows [][]string
	maxCols := 0
	for _, ln := range lines {
		var cells []string
		switch mode {
		case ocrModeMarkdown:
			trimmed := strings.TrimSpace(ln)
			if trimmed == "" || !strings.Contains(trimmed, "|") {
				continue
			}
			trimmed = strings.TrimPrefix(trimmed, "|")
			trimmed = strings.TrimSuffix(trimmed, "|")
			parts := strings.Split(trimmed, "|")
			for _, part := range parts {
				cells = append(cells, strings.TrimSpace(part))
			}
			if isMarkdownSeparatorRow(cells) {
				continue
			}
		case ocrModeTSV:
			if strings.TrimSpace(ln) == "" || !strings.Contains(ln, "\t") {
				continue
			}
			for _, part := range strings.Split(ln, "\t") {
				cells = append(cells, strings.TrimSpace(part))
			}
		default:
			return vision.Table{}, false
		}
		if len(cells) > maxCols {
			maxCols = len(cells)
		}
		rows = append(rows, cells)
	}
	if len(rows) == 0 || maxCols < 2 {
		return vision.Table{}, false
	}
	for i := range rows {
		for len(rows[i]) < maxCols {
			rows[i] = append(rows[i], "")
		}
	}
	return vision.Table{Rows: rows, Cols: maxCols}, true
}

func (ow *ocrWindow) copyText(s string) {
	if ow.onCopyText != nil {
		ow.onCopyText(s)
		return
	}
	mygo.Clipboard.WriteText(s)
}

// RecognizeImage 执行离线 Vision 识字与二维码识别，并立即弹出可视化「识图结果面板」。
func (a *app) RecognizeImage(img *image.NRGBA) {
	var anchor image.Rectangle
	if a.session != nil {
		anchor = a.session.LastOCRRect()
	}
	a.RecognizeImageAt(img, anchor)
}

// RecognizeImageAt 在指定屏幕区域旁弹出悬浮识图结果面板，自动复制识别内容并支持编辑、局部复制、打开链接或转为便签贴图。
func (a *app) RecognizeImageAt(img *image.NRGBA, anchor image.Rectangle) {
	if img == nil || img.Bounds().Empty() {
		return
	}
	mygo.RunOnMain(func() {
		a.openOCRWindow(img, anchor)
	})
}

func (a *app) closeOCRWindow() {
	if a.ocr != nil {
		old := a.ocr
		a.ocr = nil
		if old.win != nil && !old.win.IsDestroyed() {
			old.win.Close()
		}
	}
}

func (a *app) openOCRWindow(img *image.NRGBA, anchor image.Rectangle) {
	a.closeOCRWindow()

	pos := a.placeOCRWindow(anchor)
	ow := &ocrWindow{
		thumb:   ui.NewBitmap(img),
		srcImg:  img,
		loading: true,
		enter:   &tahoe.PanelEnterState{},
	}
	a.ocr = ow

	ow.win = mygo.NewWindow(mygo.WindowOptions{
		Title:                locales.OcrWindowTitle(),
		Width:                ocrWinW,
		Height:               ocrWinH,
		X:                    pos.X,
		Y:                    pos.Y,
		TitleBarStyle:        mygo.TitleBarHiddenInset,
		TrafficLightPosition: &mygo.Point{X: 16, Y: 16},

		Panel:       false,
		AlwaysOnTop: true,

		MinWidth:  400,
		MinHeight: 280,
		Content: ui.View(func(c *ui.Context) {
			a.paintOCRView(c, ow)
		}),
	})
	ow.win.OnClosed(func() {
		if a.ocr == ow {
			a.ocr = nil
		}
	})
	applyContentTheme(ow.win, themeStateFromConfig(a.cfg))
	if mygo.App.IsReady() {
		mygo.App.Focus()
	}
	ow.win.Focus()

	go func() {
		res, err := vision.Recognize(img)
		if err != nil {
			log.Printf("Vision OCR error: %v", err)
		}
		links := vision.ExtractLinks(res)
		tbl, hasTbl := vision.ExtractTable(res.Boxes)
		txt := strings.TrimSpace(res.Text)
		if txt == "" && len(res.Barcodes) > 0 {
			txt = strings.Join(res.Barcodes, "\n")
		}
		mygo.RunOnMain(func() {
			if a.ocr != ow {
				return
			}
			ow.loading = false
			if err != nil {
				ow.err = err
			} else {
				ow.plainText = txt
				ow.text = txt
				ow.table = tbl
				ow.hasTable = hasTbl
				if hasTbl {
					ow.mdText = tbl.Markdown()
					ow.mdReady = true
					ow.tsvText = tbl.TSV()
					ow.tsvReady = true
				}
				ow.mode = ocrModePlain
				ow.links = links
				if txt != "" {
					ow.copyText(txt)
					nChars := utf8.RuneCountInString(txt)
					ow.setCopiedBadge(locales.OcrCopiedChars(nChars))
					a.sessionStatus(func() string { return locales.OcrCopiedStatus(nChars) })
				}
			}
			if ow.win != nil && !ow.win.IsDestroyed() {
				ow.win.Invalidate()
			}
		})
	}()
}

func (a *app) placeOCRWindow(anchor image.Rectangle) image.Point {
	displays := mygo.Screen.Displays()
	if len(displays) == 0 {
		return image.Pt(120, 120)
	}
	cur := mygo.Screen.CursorScreenPoint()
	refPt := image.Pt(cur.X, cur.Y)
	if !anchor.Empty() {
		refPt = image.Pt((anchor.Min.X+anchor.Max.X)/2, (anchor.Min.Y+anchor.Max.Y)/2)
	}
	screen := image.Rect(
		displays[0].WorkArea.X,
		displays[0].WorkArea.Y,
		displays[0].WorkArea.X+displays[0].WorkArea.Width,
		displays[0].WorkArea.Y+displays[0].WorkArea.Height,
	)
	for _, d := range displays {
		wa := image.Rect(d.WorkArea.X, d.WorkArea.Y, d.WorkArea.X+d.WorkArea.Width, d.WorkArea.Y+d.WorkArea.Height)
		if refPt.In(wa) {
			screen = wa
			break
		}
	}
	x := screen.Min.X + (screen.Dx()-ocrWinW)/2
	y := screen.Min.Y + (screen.Dy()-ocrWinH)/2
	if !anchor.Empty() {
		// 优先放在选区右侧；右侧放不下放左侧；都放不下则居中对齐在选区下方/内部。
		switch {
		case anchor.Max.X+14+ocrWinW <= screen.Max.X:
			x = anchor.Max.X + 14
			y = anchor.Min.Y
		case anchor.Min.X-14-ocrWinW >= screen.Min.X:
			x = anchor.Min.X - 14 - ocrWinW
			y = anchor.Min.Y
		default:
			x = anchor.Min.X + (anchor.Dx()-ocrWinW)/2
			y = anchor.Max.Y + 12
		}
	}
	x = max(screen.Min.X+12, min(x, screen.Max.X-ocrWinW-12))
	y = max(screen.Min.Y+12, min(y, screen.Max.Y-ocrWinH-12))
	return image.Pt(x, y)
}

func (a *app) paintOCRView(c *ui.Context, ow *ocrWindow) {
	c.Root().Background(ui.Transparent)
	withAppTheme(c, func() {
		if handlePanelWindowShortcuts(c, func() { a.closeOCRWindow() }) {
			return
		}
		typing := c.FocusTakesText()
		hasReadyText := !ow.loading && ow.err == nil && strings.TrimSpace(ow.text) != ""
		if !typing && hasReadyText && c.Shortcut(ui.Cmd, ui.KeyC) {
			ow.copyText(ow.text)
			_, _, copiedMsg := ocrPrimaryActionCopy(ow)
			ow.setCopiedBadge(copiedMsg)
		}
		if !typing && !ow.loading && ow.hasTable && c.Shortcut(0, ui.KeyTab) {
			nextMode := (ow.mode + 1) % 3
			ow.switchMode(nextMode)
			switch nextMode {
			case ocrModeMarkdown:
				ow.setCopiedBadge(locales.OcrViewMarkdown())
			case ocrModeTSV:
				ow.setCopiedBadge(locales.OcrViewTSV())
			default:
				ow.setCopiedBadge(locales.OcrViewText())
			}
		}

		p := tahoe.CurrentPalette(c)
		card := tahoe.PanelEnter(c, tahoe.ContentPanel(c, ow.win), ow.enter)

		card.Children(func() {
			// 1. 顶部无框拖拽标题栏（右侧自动消隐状态胶囊）
			tahoe.PanelHeader(c, iconOCR, locales.OcrResults(), func() {
				if ow.loading {
					tahoe.StatusBadge(c, locales.OcrRecognizing(), false)
				} else {
					tahoe.StatusBadge(c, ow.badge.Text(ow.copiedBadge), true)
				}
			})

			// 2. 浮动格式切换栏（检测到 2×2 及以上表格时出现）
			if !ow.loading && ow.hasTable {
				modeRow := ui.Row(c).Wrap().
					Padding(0, 18, 10, 18).
					Gap(8).
					AlignItems(ui.Center)
				modeRow.Children(func() {
					tabs := [...]struct {
						mode  ocrViewMode
						label string
						badge string
					}{
						{ocrModePlain, locales.PlainText(), locales.CopiedPlainText()},
						{ocrModeMarkdown, "Markdown", locales.CopiedMarkdown()},
						{ocrModeTSV, locales.TableTSV(), locales.CopiedTSV()},
					}
					if picked := tahoe.Segmented(c, "ocr-mode", int(ow.mode), []string{tabs[0].label, tabs[1].label, tabs[2].label}); picked >= 0 && tabs[picked].mode != ow.mode {
						tab := tabs[picked]
						ow.switchMode(tab.mode)
						ow.copyText(ow.text)
						ow.setCopiedBadge(tab.badge)
					}
					ui.Spacer(c)
					if ow.mode == ocrModeMarkdown || ow.mode == ocrModeTSV {
						sel := 0
						if ow.showRaw {
							sel = 1
						}
						if picked := tahoe.CompactSegmented(c, "ocr-view-toggle", sel, []string{locales.Table(), locales.SourceText()}); picked >= 0 {
							nextRaw := picked == 1
							if ow.showRaw && !nextRaw {
								if tbl, ok := parseEditedTable(ow.mode, ow.text); ok {
									ow.table = tbl
								}
							}
							ow.showRaw = nextRaw
						}
					}
				})
			}

			// 3. 二维码与链接浮动卡片（检测到二维码或网址时展示）
			if !ow.loading && len(ow.links) > 0 {
				ui.Box(c).Padding(0, 18, 10, 18).Children(func() {
					linkCard := ui.Column(c).
						Radius(12).
						Padding(7, 10).
						Gap(6).
						Background(p.BadgeInfoBg).
						Border(1, p.BadgeInfoBd)
					linkCard.Children(func() {
						limit := len(ow.links)
						if !ow.showAllLinks && limit > 2 {
							limit = 2
						}
						for i, lk := range ow.links[:limit] {
							lk := lk
							isURL := strings.HasPrefix(lk, "http://") || strings.HasPrefix(lk, "https://")
							row := ui.Row(c.Key(500 + i)).Height(24).Gap(6).AlignItems(ui.Center)
							row.Children(func() {
								tag := locales.QrCode()
								if isURL {
									tag = locales.Link()
								}
								ui.Row(c).Height(18).Padding(0, 7).AlignItems(ui.Center).Radius(9).
									Background(p.BadgeInfoBg).
									Border(1, p.BadgeInfoBd).
									Shrink(0).
									Children(func() {
										ui.Text(c, tag).FontSize(tahoe.TextSize(c, 10.5)).FontWeight(500).NoWrap().TextColor(p.BadgeInfoFg)
									})
								ui.Text(c, lk).FontSize(tahoe.TextSize(c, 12)).MaxLines(1).Ellipsis("…").Grow(1).
									TextColor(p.Text)
								if isURL {
									openLabel := locales.Open()
									if len(ow.links) > 1 {
										openLabel = locales.OcrOpenLinkNumber(i + 1)
									}
									if miniPillBtnLabeled(c.Key("ocr-open"), iconExternal, locales.Open(), openLabel, true) {
										go func() { _ = mygo.Shell.OpenExternal(lk) }()
									}
								}
								copyLabel := locales.CopyLink()
								if len(ow.links) > 1 {
									copyLabel = locales.OcrCopyLinkNumber(i + 1)
								}
								if miniPillBtnLabeled(c.Key("ocr-copy"), iconCopy, locales.Copy(), copyLabel, false) {
									ow.copyText(lk)
									ow.setCopiedBadge(locales.CopiedLink())
								}
							})
						}
						if len(ow.links) > 2 {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
								btnText := locales.ShowLinksCount(len(ow.links))
								btnLabel := locales.ShowAllLinks()
								if ow.showAllLinks {
									btnText = locales.CollapseLinks()
									btnLabel = locales.HideExtraLinks()
								}
								if miniPillBtnLabeled(c.Key("ocr-links-toggle"), nil, btnText, btnLabel, false) {
									ow.showAllLinks = !ow.showAllLinks
								}
							})
						}
					})
				})
			}

			// 4. 统一透亮正文玻璃卡片（表格可视化视图 / 源码与纯文本无框编辑区）
			bodyWrap := ui.Column(c).Grow(1).Padding(0, 18, 0, 18)
			bodyWrap.Children(func() {
				contentCard := tahoe.Card(c, ui.Column(c).Fill().Clip())
				contentCard.Children(func() {
					switch {
					case ow.loading:
						paintOCREmptyState(c, iconOCR, p.Accent,
							locales.OcrWorking(),
							locales.OcrLocalHint(),
							false)
					case ow.err != nil:
						paintOCREmptyState(c, iconClose, ui.RGB(235, 68, 60),
							locales.OcrFailed(),
							uitext.Error(ow.err),
							true)
					case strings.TrimSpace(ow.text) == "":
						paintOCREmptyState(c, iconOCR, p.TextMuted,
							locales.OcrEmpty(),
							locales.OcrEmptyHint(),
							false)
					case ow.hasTable && (ow.mode == ocrModeMarkdown || ow.mode == ocrModeTSV) && !ow.showRaw && len(ow.table.Rows) > 0:
						paintOCRTableView(c, ow)
					default:
						paintOCRTextView(c, ow)
					}
				})
			})

			// 5. 底部操作栏
			footer := ui.Row(c).
				Height(54).
				Padding(0, 18).
				Gap(8).
				AlignItems(ui.Center)
			footer.Children(func() {
				hasText := !ow.loading && strings.TrimSpace(ow.text) != ""
				tahoe.GlassGroup(c, 13, 8, func(add func(ui.Element) ui.Element) {
					if glassGroupBtn(c, add, iconOCR, locales.OcrRetry(), locales.OcrRetryTip()) {
						go mygo.RunOnMain(func() {
							a.closeOCRWindow()
							if a.session != nil {
								a.session.StartLiveOCR()
							}
						})
					}
					if hasText {
						if glassGroupBtn(c, add, iconPin, locales.PinNote(), locales.PinNoteTip()) {
							txtCopy := ow.text
							go mygo.RunOnMain(func() {
								a.pinExtractedText(txtCopy)
							})
						}
					}
				})
				ui.Spacer(c)
				if hasText {
					ctaLabel, ctaTip, copiedMsg := ocrPrimaryActionCopy(ow)
					if actionPillBtn(c, iconCopy, ctaLabel, ctaTip, true, false) {
						ow.copyText(ow.text)
						ow.setCopiedBadge(copiedMsg)
					}
				}
			})
		})
	})
}

func (a *app) pinExtractedText(txt string) {
	txt = strings.TrimSpace(txt)
	if txt == "" {
		return
	}
	card := beautify.RenderTextPin(txt, 2.0)
	if card == nil || card.Bounds().Empty() {
		return
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, card); err != nil {
		return
	}
	dipW := max(120, card.Bounds().Dx()/2)
	dipH := max(60, card.Bounds().Dy()/2)
	at := pinPlacementNearCursorOnScreen(dipW, dipH)
	a.ShowPin(card, buf.Bytes(), at, dipW, dipH)
}

func ocrPrimaryActionCopy(ow *ocrWindow) (label, tip, copied string) {
	if ow.hasTable {
		switch ow.mode {
		case ocrModeMarkdown:
			return locales.CopyMarkdown(), locales.CopyMarkdownTable(), locales.CopiedMarkdown()
		case ocrModeTSV:
			return locales.CopyTSV(), locales.CopyTSVTip(), locales.CopiedTSV()
		}
	}
	nChars := utf8.RuneCountInString(strings.TrimSpace(ow.text))
	return locales.CopyAllText(), locales.CopyAllTextTip(), locales.OcrCopiedChars(nChars)
}

func paintOCREmptyState(c *ui.Context, ic *ui.SVG, accent ui.Color, title, subtitle string, isErr bool) {
	p := tahoe.CurrentPalette(c)
	badgeBg := accent.Alpha(0.14)
	if isErr {
		titleCol := accent
		ui.Column(c).Fill().Padding(20, 24).AlignItems(ui.Center).Justify(ui.Center).Gap(8).Children(func() {
			ui.Box(c).Size(38, 38).Radius(19).Background(badgeBg).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(c, ic).FontSize(17).TextColor(accent)
			})
			ui.Text(c, title).FontSize(tahoe.TextSize(c, 13.5)).FontWeight(600).TextColor(titleCol)
			ui.Text(c, subtitle).FontSize(tahoe.TextSize(c, 12)).TextColor(p.TextSecondary)
		})
		return
	}
	ui.Column(c).Fill().Padding(20, 24).AlignItems(ui.Center).Justify(ui.Center).Gap(8).Children(func() {
		ui.Box(c).Size(38, 38).Radius(19).Background(badgeBg).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(c, ic).FontSize(17).TextColor(accent)
		})
		ui.Text(c, title).FontSize(tahoe.TextSize(c, 13)).FontWeight(500).TextColor(p.TextSecondary)
		ui.Text(c, subtitle).FontSize(tahoe.TextSize(c, 11.5)).TextColor(p.TextMuted)
	})
}

func ocrTableColWeights(tbl vision.Table) []float32 {
	cols := tbl.Cols
	if cols <= 0 && len(tbl.Rows) > 0 {
		cols = len(tbl.Rows[0])
	}
	if cols <= 0 {
		return nil
	}
	weights := make([]float32, cols)
	for j := range cols {
		maxW := 5
		for _, row := range tbl.Rows {
			if j >= len(row) {
				continue
			}
			w := 0
			for _, r := range row[j] {
				if r > 0x7f {
					w += 2
				} else {
					w++
				}
			}
			if w > maxW {
				maxW = w
			}
		}
		if maxW > 26 {
			maxW = 26
		}
		weights[j] = float32(maxW)
	}
	return weights
}

func paintOCRTableCell(c *ui.Context, key string, rowIdx, colIdx int, cell string, weight float32, isHeader bool, ow *ocrWindow) {
	p := tahoe.CurrentPalette(c)
	hovBg := p.Accent.Alpha(0.10)
	if p.Dark {
		hovBg = p.Accent.Alpha(0.14)
	}
	cellLabel := locales.OcrCell(rowIdx+1, colIdx+1)
	if strings.TrimSpace(cell) != "" {
		cellLabel = locales.OcrCellValue(rowIdx+1, colIdx+1, cell)
	}
	box := ui.ButtonBase(c.Key(key)).
		Label(cellLabel).
		Grow(weight).
		Basis(0).
		MinWidth(44).
		Padding(9, 12).
		Cursor(ui.CursorPointer).
		Tooltip(locales.CopyCellTip())
	if box.Hovered() {
		box.Background(hovBg)
	}
	box.Children(func() {
		fs := float32(12.5)
		fw := 400
		col := p.Text
		if isHeader {
			fs = 12
			fw = 600
			col = p.TextSecondary
		}
		ui.Text(c, cell).FontSize(fs).FontWeight(fw).LineHeight(1.4).FontFeatures("tnum").TextColor(col)
	})
	if box.Clicked() {
		ow.copyText(cell)
		ow.setCopiedBadge(locales.CopiedCell())
	}
}

func paintOCRTableView(c *ui.Context, ow *ocrWindow) {
	p := tahoe.CurrentPalette(c)
	weights := ocrTableColWeights(ow.table)
	if len(weights) == 0 || len(ow.table.Rows) == 0 {
		paintOCRTextView(c, ow)
		return
	}

	headerBg := ui.RGBA(0, 0, 0, 0.035)
	zebraBg := ui.RGBA(0, 0, 0, 0.02)
	rowDivider := ui.RGBA(0, 0, 0, 0.045)
	if p.Dark {
		headerBg = ui.RGBA(255, 255, 255, 0.065)
		zebraBg = ui.RGBA(255, 255, 255, 0.025)
		rowDivider = ui.RGBA(255, 255, 255, 0.05)
	}

	// 表头行
	hdrRow := ui.Row(c.Key("ocr-tbl-hdr")).FillWidth().Background(headerBg)
	hdrRow.Children(func() {
		r0 := ow.table.Rows[0]
		for j, w := range weights {
			cell := ""
			if j < len(r0) {
				cell = r0[j]
			}
			paintOCRTableCell(c, fmt.Sprintf("ocr-cell-0-%d", j), 0, j, cell, w, true, ow)
		}
	})
	tahoe.Hairline(c)

	// 可滚动数据行
	scroller := ui.Scroll(c.Key("ocr-tbl-scroll")).Grow(1).FillWidth()
	scroller.Children(func() {
		bodyRows := ow.table.Rows[1:]
		ui.Column(c).FillWidth().Children(func() {
			for i, row := range bodyRows {
				i, row := i, row
				tr := ui.Row(c.Key(fmt.Sprintf("ocr-tr-%d", i+1))).FillWidth()
				if i%2 == 1 {
					tr.Background(zebraBg)
				}
				tr.Children(func() {
					for j, w := range weights {
						cell := ""
						if j < len(row) {
							cell = row[j]
						}
						paintOCRTableCell(c, fmt.Sprintf("ocr-cell-%d-%d", i+1, j), i+1, j, cell, w, false, ow)
					}
				})
				if i < len(bodyRows)-1 {
					ui.Box(c).Height(1).FillWidth().Background(rowDivider)
				}
			}
		})
	})

	// 卡片底部状态提示条
	modeHint := locales.OcrMarkdownDimensions(len(ow.table.Rows), len(weights))
	if ow.mode == ocrModeTSV {
		modeHint = locales.OcrTSVDimensions(len(ow.table.Rows), len(weights))
	}
	paintOCRCardFooter(c, locales.OcrCopyCellHint(), modeHint)
}

func ocrTextStats(s string) (lines, chars int) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return 0, 0
	}
	lines = strings.Count(trimmed, "\n") + 1
	chars = utf8.RuneCountInString(trimmed)
	return lines, chars
}

func paintOCRCardFooter(c *ui.Context, leftHint, rightStat string) {
	p := tahoe.CurrentPalette(c)
	tahoe.Hairline(c)
	ui.Row(c).Height(28).Padding(0, 14).AlignItems(ui.Center).Children(func() {
		ui.Text(c, leftHint).FontSize(tahoe.TextSize(c, 10.5)).NoWrap().TextColor(p.TextMuted)
		ui.Spacer(c)
		ui.Text(c, rightStat).FontSize(tahoe.TextSize(c, 10.5)).FontFeatures("tnum").NoWrap().TextColor(p.TextMuted)
	})
}

func paintOCRTextView(c *ui.Context, ow *ocrWindow) {
	p := tahoe.CurrentPalette(c)
	taKey := fmt.Sprintf("ocr-ta-%d-%v", ow.mode, ow.showRaw)
	ta := ui.TextAreaBase(c.Key(taKey), &ow.text).
		Label(locales.OcrText()).
		Grow(1).
		FillWidth().
		Padding(14, 16).
		Background(ui.Transparent).
		TextColor(p.Text).
		CaretColor(p.Accent)

	hint := locales.OcrEditTextHint()
	if ow.hasTable && ow.showRaw && ow.mode != ocrModePlain {
		ta.Font("SF Mono, Menlo, monospace").FontSize(12.5).LineHeight(1.6)
		if ow.mode == ocrModeMarkdown {
			ta.TabSize(4)
			hint = locales.OcrEditMarkdown()
		} else {
			ta.TabSize(8)
			hint = locales.OcrEditTSV()
		}
	} else {
		ta.FontSize(13.5).LineHeight(1.65)
	}

	lines, chars := ocrTextStats(ow.text)
	paintOCRCardFooter(c, hint, locales.OcrTextCount(lines, chars))
}
