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
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/beautify"
	"snipgo/internal/uitext"
	"snipgo/internal/vision"
	"snipgo/locales"
)

const (
	ocrWinW = 500
	ocrWinH = 430
	ocrMinW = 400
	ocrMinH = 340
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
	ready        ui.Signal[bool]
	selectedMode *ui.Signal[int]
	raw          *ui.Signal[int]
	editor       *ui.Signal[string]
	textFocused  ui.Signal[bool]
	linksVisible *ui.Signal[bool]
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

		MinWidth:  ocrMinW,
		MinHeight: ocrMinH,
		Content: ui.View(func() {
			a.paintOCRView(ow)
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
			if ow.editor != nil {
				ow.editor.Set(ow.text)
			}
			ow.ready.Set(true)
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

func (a *app) paintOCRView(ow *ocrWindow) {
	c := ui.Current()
	_ = c.Locale()
	if ow.selectedMode == nil {
		ow.selectedMode = ui.NewSignal(int(ow.mode))
		raw := 0
		if ow.showRaw {
			raw = 1
		}
		ow.raw = ui.NewSignal(raw)
		ow.editor = ui.NewSignal(ow.text)
		ow.linksVisible = ui.NewSignal(ow.showAllLinks)
	}
	loaded := func() bool { return ow.ready.Get() || !ow.loading }
	hasText := func() bool { return loaded() && strings.TrimSpace(ow.editor.Get()) != "" }
	changeMode := func(mode ocrViewMode, copyMode bool) {
		ow.switchMode(mode)
		ow.selectedMode.Set(int(mode))
		ow.editor.Set(ow.text)
		_, _, note := ocrPrimaryActionCopy(ow)
		if copyMode {
			ow.copyText(ow.text)
		} else {
			note = []string{locales.OcrViewText(), locales.OcrViewMarkdown(), locales.OcrViewTSV()}[mode]
		}
		ow.setCopiedBadge(note)
	}
	copyResult := func() {
		if strings.TrimSpace(ow.text) != "" && !ow.loading && ow.err == nil {
			ow.copyText(ow.text)
			_, _, note := ocrPrimaryActionCopy(ow)
			ow.setCopiedBadge(note)
		}
	}
	withAppTheme(func() {
		handlePanelWindowShortcuts(a.closeOCRWindow)
		ui.Shortcut(ui.Cmd, ui.KeyC, copyResult)
		tahoe.PanelEnter(tahoe.ContentPanel(ow.win)).Children(func() {
			tahoe.PanelHeader(iconOCR, locales.OcrResults(), func() {
				ui.Show(loaded, func() {
					ui.DynamicOn(func() string { return ow.badge.Text(ow.copiedBadge) }, func(msg string) {
						tahoe.StatusBadge(msg, true)
					})
				}, func() { tahoe.StatusBadge(locales.OcrRecognizing(), false) })
			})
			ui.Show(func() bool { return loaded() && ow.hasTable }, func() {
				ui.Show(func() bool { return !ow.textFocused.Get() }, func() {
					ui.Shortcut(0, ui.KeyTab, func() { changeMode((ow.mode+1)%3, false) })
				})
				ui.Column().Style(s.Padding(0, 18, 8), s.Gap(5), s.Shrink(0)).Children(func() {
					tahoe.SegmentedControl(ow.selectedMode, tahoe.SegmentedOptions{
						Key: "ocr-format", Label: locales.OcrResults(), FillWidth: true,
						Labels: []string{locales.PlainText(), "Markdown", locales.TableTSV()},
					}).OnChange(func() { changeMode(ocrViewMode(ow.selectedMode.Peek()), true) })
					ui.Show(func() bool { return ow.selectedMode.Get() != int(ocrModePlain) }, func() {
						ui.Row().Style(s.Justify(s.End)).Children(func() {
							tahoe.SegmentedControl(ow.raw, tahoe.SegmentedOptions{
								Key: "ocr-view", Label: locales.OcrText(), Compact: true,
								Labels: []string{locales.Table(), locales.SourceText()},
							}).OnChange(func() {
								nextRaw := ow.raw.Peek() == 1
								if ow.showRaw && !nextRaw {
									if tbl, ok := parseEditedTable(ow.mode, ow.text); ok {
										ow.table = tbl
									}
								}
								ow.showRaw = nextRaw
							})
						})
					})
				})
			})

			// The format switch changes the viewport when recognition finishes.
			// Mount a fresh body so its first frame never uses the loading height.
			ui.DynamicOn(loaded, func(ready bool) { paintOCRBody(ow, ready) })

			ui.Row().Style(s.Padding(8, 18), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8), s.Shrink(0)).Children(func() {
				compact := func() bool { return c.Size().Get().Width < textSize(360)() }
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.DynamicOn(compact, func(compact bool) {
						retry := locales.OcrRetry()
						pin := locales.PinNote()
						if compact {
							retry, pin = "", ""
						}
						tahoe.PillButtonLabeled(iconOCR, retry, locales.OcrRetry(), locales.OcrRetryTip(), 28, 8, 14, 12, false, true).
							OnClick(func() {
								a.closeOCRWindow()
								if a.session != nil {
									a.session.StartLiveOCR()
								}
							})
						ui.Show(hasText, func() {
							tahoe.PillButtonLabeled(iconPin, pin, locales.PinNote(), locales.PinNoteTip(), 28, 8, 14, 12, false, true).
								OnClick(func() { a.pinExtractedText(ow.text) })
						})
					})
				})
				ui.Show(hasText, func() {
					ui.DynamicOn(ow.selectedMode.Get, func(int) {
						label, tip, _ := ocrPrimaryActionCopy(ow)
						actionPillBtn(iconCopy, label, tip, true, false).OnClick(copyResult)
					})
				})
			})
		})
	})
}

func paintOCRBody(ow *ocrWindow, ready bool) {
	hasLinks := ready && len(ow.links) > 0
	body := ui.Column().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill))
	body.Children(func() {
		tahoe.ScrollBody(func() {
			content := tahoe.Card(ui.Column().Style(s.Width(s.Fill), s.Height(func() float32 {
				reserve := float32(16)
				if hasLinks {
					// Two links at most, then the expand button. The outer
					// scroll view handles extra rows after expansion.
					rows := float32(min(len(ow.links), 3))
					reserve += 12 + 16 + rows*textSize(26)() + (rows-1)*5
				}
				return max(152, body.Size().Get().Height-reserve)
			}), s.Overflow(s.Clip)))
			content.Children(func() {
				type viewMode struct{ mode, raw int }
				ui.DynamicOn(func() viewMode {
					return viewMode{ow.selectedMode.Get(), ow.raw.Get()}
				}, func(state viewMode) {
					switch {
					case !ready:
						paintOCREmptyState(iconOCR, s.Palette.Accent, locales.OcrWorking(), locales.OcrLocalHint(), false)
					case ow.err != nil:
						paintOCREmptyState(iconClose, s.Palette.Danger, locales.OcrFailed(), uitext.Error(ow.err), true)
					case ow.text == "":
						paintOCREmptyState(iconOCR, s.Palette.TextMuted, locales.OcrEmpty(), locales.OcrEmptyHint(), false)
					case ow.hasTable && state.mode != int(ocrModePlain) && state.raw == 0 && len(ow.table.Rows) > 0:
						paintOCRTableView(ow)
					default:
						paintOCRTextView(ow)
					}
				})
			})
			if hasLinks {
				paintOCRLinks(ow)
			}
		})
	})
}

func paintOCRLinks(ow *ocrWindow) {
	tahoe.Card(ui.Column()).Style(s.Padding(7, 9), s.Gap(5)).Children(func() {
		ui.DynamicOn(ow.linksVisible.Get, func(all bool) {
			limit := len(ow.links)
			if !all {
				limit = min(limit, 2)
			}
			for i, link := range ow.links[:limit] {
				ui.Row().Key(i).Style(s.Gap(5), s.Align(s.Center), s.MinHeight(textSize(26))).Children(func() {
					isURL := strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://")
					tag := locales.QrCode()
					if isURL {
						tag = locales.Link()
					}
					tahoe.StatusBadge(tag, false)
					ui.Text(link).Tooltip(link).Style(s.FontSize(textSize(11.5)), s.MinWidth(0), s.Grow(1),
						s.SingleLine(true), s.Ellipsis("…"))
					if isURL {
						name := locales.Open()
						if len(ow.links) > 1 {
							name = locales.OcrOpenLinkNumber(i + 1)
						}
						miniPillBtnLabeled(iconExternal, locales.Open(), name, false).OnClick(func() {
							go func() { _ = mygo.Shell.OpenExternal(link) }()
						})
					}
					name := locales.CopyLink()
					if len(ow.links) > 1 {
						name = locales.OcrCopyLinkNumber(i + 1)
					}
					miniPillBtnLabeled(iconCopy, locales.Copy(), name, false).OnClick(func() {
						ow.copyText(link)
						ow.setCopiedBadge(locales.CopiedLink())
					})
				})
			}
			if len(ow.links) > 2 {
				text, name := locales.ShowLinksCount(len(ow.links)), locales.ShowAllLinks()
				if all {
					text, name = locales.CollapseLinks(), locales.HideExtraLinks()
				}
				miniPillBtnLabeled(nil, text, name, false).Style(s.AlignSelf(s.Start)).
					OnClick(func() { ow.showAllLinks = !all; ow.linksVisible.Set(!all) })
			}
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

func paintOCREmptyState(ic *ui.SVG, accent s.Color, title, subtitle string, isErr bool) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(10, 14),
		s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
		ui.Icon(ic).AccessHidden(true).Style(s.FontSize(textSize(20)), s.TextColor(accent))
		ui.Text(title).Style(s.FontSize(textSize(13)), s.FontWeight(600), s.TextColor(accent))
		ui.Text(subtitle).Style(s.FontSize(textSize(11.5)), s.TextColor(s.Palette.TextMuted))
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

func paintOCRTableCell(key string, rowIdx, colIdx int, cell string, weight float32, isHeader bool, ow *ocrWindow) {
	cellLabel := locales.OcrCell(rowIdx+1, colIdx+1)
	if strings.TrimSpace(cell) != "" {
		cellLabel = locales.OcrCellValue(rowIdx+1, colIdx+1, cell)
	}
	box := ui.ButtonBase().Key(key).
		Label(cellLabel).
		Style(s.Grow(weight), s.Basis(0), s.MinWidth(44), s.Padding(9, 12), s.Cursor(s.CursorPointer)).
		Tooltip(locales.CopyCellTip())
	box.Style(s.Hover(s.Background(s.Palette.Accent.Alpha(.14)))).Children(func() {
		size := float32(12.5)
		weight := s.Weight(400)
		if isHeader {
			weight = s.Weight(600)
		}
		ui.Text(cell).Style(s.FontSize(textSize(size)), s.FontWeight(weight), s.LineHeight(1.4), s.FontFeatures("tnum"))
	})
	box.OnClick(func() {
		ow.copyText(cell)
		ow.setCopiedBadge(locales.CopiedCell())
	})
}

func paintOCRTableView(ow *ocrWindow) {
	weights := ocrTableColWeights(ow.table)
	if len(weights) == 0 || len(ow.table.Rows) == 0 {
		paintOCRTextView(ow)
		return
	}

	headerBg := s.LightDark(s.RGBA(0, 0, 0, .035), s.RGBA(255, 255, 255, .065))
	zebraBg := s.LightDark(s.RGBA(0, 0, 0, .02), s.RGBA(255, 255, 255, .025))
	rowDivider := s.Palette.Border

	// 表头行
	hdrRow := ui.Row().Key("ocr-tbl-hdr").Style(s.Width(s.Fill), s.Background(headerBg))
	hdrRow.Children(func() {
		r0 := ow.table.Rows[0]
		for j, w := range weights {
			cell := ""
			if j < len(r0) {
				cell = r0[j]
			}
			paintOCRTableCell(fmt.Sprintf("ocr-cell-0-%d", j), 0, j, cell, w, true, ow)
		}
	})
	tahoe.Hairline()

	// 可滚动数据行
	scroller := ui.ScrollView().Key("ocr-tbl-scroll").Style(s.Grow(1), s.Width(s.Fill))
	scroller.Children(func() {
		bodyRows := ow.table.Rows[1:]
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			for i, row := range bodyRows {
				i, row := i, row
				tr := ui.Row().Key(fmt.Sprintf("ocr-tr-%d", i+1)).Style(s.Width(s.Fill))
				if i%2 == 1 {
					tr.Style(s.Background(zebraBg))
				}
				tr.Children(func() {
					for j, w := range weights {
						cell := ""
						if j < len(row) {
							cell = row[j]
						}
						paintOCRTableCell(fmt.Sprintf("ocr-cell-%d-%d", i+1, j), i+1, j, cell, w, false, ow)
					}
				})
				if i < len(bodyRows)-1 {
					ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(rowDivider))
				}
			}
		})
	})

	// 卡片底部状态提示条
	modeHint := locales.OcrMarkdownDimensions(len(ow.table.Rows), len(weights))
	if ow.mode == ocrModeTSV {
		modeHint = locales.OcrTSVDimensions(len(ow.table.Rows), len(weights))
	}
	paintOCRCardFooter(locales.OcrCopyCellHint(), func() string { return modeHint })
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

func paintOCRCardFooter(leftHint string, rightStat func() string) {
	tahoe.Hairline()
	ui.Row().Style(s.Padding(4, 10), s.Align(s.Center), s.Justify(s.SpaceBetween),
		s.Gap(4), s.Wrap(true), s.Shrink(0)).Children(func() {
		ui.Text(leftHint).Style(s.FontSize(textSize(10.5)), s.TextColor(s.Palette.TextMuted))
		ui.Text(rightStat).Style(s.FontSize(textSize(10.5)), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted))
	})
}

func paintOCRTextView(ow *ocrWindow) {
	if ow.editor == nil {
		ow.editor = ui.NewSignal(ow.text)
	}
	ta := ui.TextAreaBase(ow.editor).Label(locales.OcrText()).OnChange(func() { ow.text = ow.editor.Peek() })
	ta.OnFocus(ow.textFocused.Set)
	// Replacing the editor can remove it without a blur event.
	ui.OnCleanup(func() { ow.textFocused.Set(false) })
	ta.Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(34), s.Padding(10, 12),
		s.Background(s.Transparent), s.TextColor(s.Palette.Text), s.CaretColor(s.Palette.Accent),
		s.FontSize(textSize(13.5)), s.LineHeight(1.65))
	hint := locales.OcrEditTextHint()
	if ow.hasTable && ow.showRaw && ow.mode != ocrModePlain {
		ta.Style(s.Font("SF Mono, Menlo, monospace"), s.FontSize(textSize(12.5)), s.LineHeight(1.6))
		if ow.mode == ocrModeMarkdown {
			ta.Style(s.TabSize(4))
			hint = locales.OcrEditMarkdown()
		} else {
			ta.Style(s.TabSize(8))
			hint = locales.OcrEditTSV()
		}
	}
	paintOCRCardFooter(hint, func() string {
		lines, chars := ocrTextStats(ow.editor.Get())
		return locales.OcrTextCount(lines, chars)
	})
}
