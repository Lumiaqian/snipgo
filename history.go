package main

import (
	"image"
	"sync"
	"sync/atomic"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/store"
	"snipgo/locales"
)

const (
	historyScreenshots = iota
	historyClipboard
	historyTimeline
)

const (
	historyWinW = 620
	historyWinH = 448
	browserWinW = 760
	browserWinH = 510
)

// historyThumbMaxSide 历史缩略图长边上限（卡片缩略区高 116pt，2x 屏约 232px，留有余量）。
const historyThumbMaxSide = 320

// 以下变量供测试替换：缩略图加载器与整图加载器。
var (
	historyThumbLoader = store.Thumbnail
	historyFullLoader  = store.Load
)

type historyWindow struct {
	page           ui.Signal[int]
	targetPID      int32
	win            *mygo.Window
	entries        []store.Entry
	thumbs         map[string]*ui.Bitmap // 仅主线程访问
	dead           atomic.Bool           // 窗口已关闭/被替换，后台 worker 应尽快退出
	thumbMu        sync.Mutex            // 保护以下 worker 状态
	thumbQueue     []store.Entry
	thumbSeen      map[string]bool // 已入队（含失败）的记录，避免重复加载
	thumbWorker    bool
	statusBadge    string
	badge          badgeState
	entriesChanged ui.Signal[uint64]
	thumbsChanged  ui.Signal[uint64]
	onCopyPNG      func([]byte) error
}

func (hw *historyWindow) setStatusBadge(msg string) {
	var fallback *string
	if hw.win == nil {
		fallback = &hw.statusBadge
	}
	hw.badge.Set(msg, hw.win, fallback)
}

// scale 为像素/DIP 比例，0 表示未知（贴图时回退按 2x 估算）。
func (a *app) recordHistory(pngBytes []byte, pxW, pxH int, scale float64) {
	if a.history == nil || len(pngBytes) == 0 || !a.historyEnabled() {
		return
	}
	hist := a.history
	// 写 PNG 与索引放到后台，避免阻塞主线程；store 自带互斥保证并发安全。
	go func() {
		if _, err := hist.Add(pngBytes, pxW, pxH, scale); err != nil {
			return
		}
		runOnMain(func() {
			a.refreshMenu()
			if a.histWin != nil {
				a.reloadHistoryWindow()
			}
		})
	}()
}

// Keep the existing global shortcut's default. Explicit page links work
// independently of whether new clipboard items are being recorded.
func (a *app) defaultHistoryPage() int {
	if a.cfg.RecordClipboard {
		return historyTimeline
	}
	return historyScreenshots
}

func (a *app) toggleHistoryWindow() {
	if a.histWin != nil && a.histWin.win != nil && !a.histWin.win.IsDestroyed() {
		a.closeHistoryWindow()
		return
	}
	a.openHistoryWindow(a.defaultHistoryPage())
}

func (a *app) closeHistoryWindow() {
	if a.histWin != nil {
		old := a.histWin
		old.dead.Store(true)
		a.histWin = nil
		if old.win != nil && !old.win.IsDestroyed() {
			old.win.Close()
		}
	}
}

// reloadHistoryWindow 刷新条目列表（主线程）。缩略图在后台单 worker 中按序加载，不在此处解码。
func (a *app) reloadHistoryWindow() {
	hw := a.histWin
	if hw == nil || a.history == nil {
		return
	}
	// The timeline queries its own entries. Only the grid needs thumbnails.
	switch hw.page.Peek() {
	case historyClipboard:
		return
	case historyTimeline:
		a.refreshClips()
		return
	}
	hw.entries = a.history.List()
	if hw.thumbs == nil {
		hw.thumbs = map[string]*ui.Bitmap{}
	}
	active := map[string]bool{}
	var missing []store.Entry
	for _, e := range hw.entries {
		active[e.ID] = true
		if _, ok := hw.thumbs[e.ID]; !ok {
			missing = append(missing, e)
		}
	}
	for id := range hw.thumbs {
		if !active[id] {
			delete(hw.thumbs, id)
		}
	}
	a.enqueueHistoryThumbs(hw, missing)
	hw.entriesChanged.Update(func(v uint64) uint64 { return v + 1 })
}

// enqueueHistoryThumbs 把缺失缩略图的记录加入队列，并确保只有一个后台 worker 在处理。
func (a *app) enqueueHistoryThumbs(hw *historyWindow, entries []store.Entry) {
	hw.thumbMu.Lock()
	if hw.thumbSeen == nil {
		hw.thumbSeen = map[string]bool{}
	}
	for _, e := range entries {
		if !hw.thumbSeen[e.ID] {
			hw.thumbSeen[e.ID] = true
			hw.thumbQueue = append(hw.thumbQueue, e)
		}
	}
	start := !hw.thumbWorker && len(hw.thumbQueue) > 0
	if start {
		hw.thumbWorker = true
	}
	hw.thumbMu.Unlock()
	if start {
		go a.runHistoryThumbWorker(hw)
	}
}

func (a *app) runHistoryThumbWorker(hw *historyWindow) {
	for {
		hw.thumbMu.Lock()
		if hw.dead.Load() || len(hw.thumbQueue) == 0 {
			hw.thumbWorker = false
			hw.thumbQueue = nil
			hw.thumbMu.Unlock()
			return
		}
		e := hw.thumbQueue[0]
		hw.thumbQueue = hw.thumbQueue[1:]
		hw.thumbMu.Unlock()

		thumb, err := historyThumbLoader(e, historyThumbMaxSide)
		if err != nil || thumb == nil {
			continue
		}
		runOnMain(func() {
			// 窗口已关闭/重建，或记录已被删除时丢弃结果。
			if a.histWin != hw {
				return
			}
			for _, cur := range hw.entries {
				if cur.ID == e.ID {
					hw.thumbs[e.ID] = ui.NewBitmap(thumb)
					hw.thumbsChanged.Update(func(v uint64) uint64 { return v + 1 })
					return
				}
			}
		})
	}
}

// historyDecodeAsync 在后台完整解码某条历史记录，再回到主线程交给 use（用于贴图/套模板/OCR）。
func (a *app) historyDecodeAsync(hw *historyWindow, e store.Entry, use func(img *image.NRGBA, raw []byte)) {
	go func() {
		img, raw, err := historyFullLoader(e)
		if err != nil || img == nil {
			return
		}
		runOnMain(func() { use(img, raw) })
	}()
}

// historyCopy 只读 PNG 字节复制到剪贴板，不解码。
func (hw *historyWindow) historyCopy(e store.Entry) {
	raw, err := store.ReadPNG(e)
	if err == nil {
		write := hw.onCopyPNG
		if write == nil {
			write = mygo.Clipboard.WriteImage
		}
		err = write(raw)
	}
	hw.setStatusBadge(copyResultMessage(err, locales.CopiedToClipboard()))
}

// historyPin 后台解码后转为悬浮贴图；落点在点击时（主线程）确定。
func (a *app) historyPin(hw *historyWindow, e store.Entry) {
	ew, eh := e.DipSize()
	dipW := max(80, ew)
	dipH := max(60, eh)
	at := pinPlacementNearCursorOnScreen(dipW, dipH)
	a.historyDecodeAsync(hw, e, func(img *image.NRGBA, raw []byte) {
		a.ShowPin(img, raw, at, dipW, dipH)
		hw.setStatusBadge(locales.PinnedAsFloating())
	})
}

func (a *app) historySave(hw *historyWindow, e store.Entry) {
	raw, err := store.ReadPNG(e)
	if err != nil {
		hw.setStatusBadge(locales.SaveFailedDetail(err.Error()))
		return
	}
	hw.setStatusBadge(locales.SavingPNG())
	a.savePNGWithMode(raw, !a.cfg.QuickSave, func(path string, err error) {
		if hw.dead.Load() {
			return
		}
		switch {
		case err != nil:
			hw.setStatusBadge(locales.SaveFailedDetail(err.Error()))
		case path == "":
			hw.setStatusBadge(locales.SaveCanceled())
		default:
			hw.setStatusBadge(locales.SavedPNG())
		}
	})
}

func (a *app) openHistoryWindow(page int) {
	if hw := a.histWin; hw != nil && hw.win != nil && !hw.win.IsDestroyed() {
		hw.targetPID = frontPID()
		hw.page.Set(page)
		if hw.win.IsMinimized() {
			hw.win.Restore()
		}
		mygo.App.Focus()
		hw.win.Focus()
		return
	}
	hw := &historyWindow{
		targetPID: frontPID(),
		thumbs:    map[string]*ui.Bitmap{},
	}
	hw.page.Set(page)
	a.histWin = hw
	a.reloadHistoryWindow()

	w, h := historyWinW, historyWinH
	if page != historyScreenshots {
		w, h = browserWinW, browserWinH
	}
	pos := a.placeCenteredPanel(w, h)
	hw.win = mygo.NewWindow(mygo.WindowOptions{
		Title:                locales.HistoryWindowTitle(),
		Width:                w,
		Height:               h,
		X:                    pos.X,
		Y:                    pos.Y,
		TitleBarStyle:        mygo.TitleBarHiddenInset,
		TrafficLightPosition: &mygo.Point{X: 16, Y: 16},

		Panel:       false,
		AlwaysOnTop: true,

		MinWidth:  540,
		MinHeight: 320,
		Content: ui.View(func() {
			a.paintHistoryView(hw)
		}),
	})
	hw.win.OnClosed(func() {
		hw.dead.Store(true)
		if a.histWin == hw {
			a.histWin = nil
		}
	})
	applyContentTheme(hw.win, themeStateFromConfig(a.cfg))
	if mygo.App.IsReady() {
		mygo.App.Focus()
	}
	hw.win.Focus()
}

func (a *app) placeCenteredPanel(w, h int) image.Point {
	displays := mygo.Screen.Displays()
	if len(displays) == 0 {
		return image.Pt(160, 140)
	}
	cur := mygo.Screen.CursorScreenPoint()
	pt := image.Pt(cur.X, cur.Y)
	wa := displays[0].WorkArea
	for _, d := range displays {
		r := image.Rect(d.WorkArea.X, d.WorkArea.Y, d.WorkArea.X+d.WorkArea.Width, d.WorkArea.Y+d.WorkArea.Height)
		if pt.In(r) {
			wa = d.WorkArea
			break
		}
	}
	return image.Pt(
		wa.X+max(16, (wa.Width-w)/2),
		wa.Y+max(16, (wa.Height-h)/2),
	)
}

func (a *app) paintHistoryView(hw *historyWindow) {
	c := ui.Current()
	_ = c.Locale()
	withAppTheme(func() {
		handlePanelWindowShortcuts(a.closeHistoryWindow)
		ui.Watch(hw.page.Get, func(page, previous int) {
			if page == historyScreenshots && previous != page && a.histWin == hw {
				a.reloadHistoryWindow()
			}
		})
		for page, key := range []ui.Key{ui.Key1, ui.Key2, ui.Key3} {
			ui.Shortcut(ui.Cmd, key, func() {
				if hw.page.Peek() != page {
					c.Blur()
					hw.page.Set(page)
				}
			})
		}
		panel := tahoe.ContentPanel(hw.win).Style(s.When(func() bool { return hw.page.Get() != historyScreenshots }, s.Background(clipPaper)))
		tahoe.PanelEnter(panel).Children(func() {
			header := a.paintHistoryHeader(hw)
			ui.DynamicOn(hw.page.Get, func(page int) {
				if page == historyScreenshots {
					a.paintScreenshotHistory(hw)
					return
				}
				initialFocus := "search"
				if ui.Untrack(header.FocusWithin) {
					initialFocus = ""
				}
				a.paintClipBrowser(hw, page == historyTimeline, ui.NewSignal(initialFocus))
			})
		})
	})
}

func (a *app) paintHistoryHeader(hw *historyWindow) ui.Element {
	// Keep the segmented control mounted so arrow navigation retains focus.
	confirm := ui.NewSignal(false)
	header := tahoe.PanelHeaderWith(tahoe.HeaderOptions{Title: locales.HistoryShortTitle(), Align: tahoe.HeaderLeading, Right: func() {
		ui.Show(func() bool {
			hw.entriesChanged.Get()
			return hw.page.Get() == historyScreenshots && len(hw.entries) > 0
		}, func() {
			pinMiniIconBtn(iconTrash, locales.ClearAll(), locales.ClearScreenshotsTitle()).
				Style(s.Hover(s.TextColor(s.Palette.Danger))).OnClick(func() { confirm.Set(true) })
		})
		tahoe.SegmentedControl(&hw.page, tahoe.SegmentedOptions{
			Key: "history-pages", Label: locales.HistoryTabs(), MaxWidth: 310, AccentSelection: true,
			Labels: []string{locales.ClipScreens(), locales.ClipTitle(), locales.ClipTimeline()},
		}).Style(s.AlignSelf(s.Center)).Tooltip(locales.HistoryTabsTip())
	}})
	ui.AlertDialog(confirm, locales.ClearScreenshotsTitle(), func() string {
		hw.entriesChanged.Get()
		return locales.HistoryCount(len(hw.entries)) + "\n" + locales.ClearScreenshotsHint()
	},
		ui.AlertButton{Label: locales.Cancel()},
		ui.AlertButton{Label: locales.ClearAll(), Destructive: true, OnClick: func() {
			if a.history != nil {
				a.history.Clear()
				a.reloadHistoryWindow()
				a.refreshMenu()
			}
		}})
	return header
}

func (a *app) paintScreenshotHistory(hw *historyWindow) {
	digits := [...]ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for index, key := range digits {
		ui.Shortcut(0, key, func() {
			if index < len(hw.entries) {
				hw.historyCopy(hw.entries[index])
			}
		})
	}

	count := func() int { _ = hw.entriesChanged.Get(); return len(hw.entries) }
	ui.DynamicOn(func() string { return hw.badge.Text(hw.statusBadge) }, func(msg string) {
		if msg != "" {
			ui.Row().Style(s.Padding(0, 18, 6), s.Justify(s.End)).Children(func() {
				tahoe.StatusBadge(msg, true)
			})
		}
	})
	ui.Show(func() bool { return count() == 0 }, func() {
		ui.Column().Role(ui.RoleGroup).Label(locales.HistoryCount(0)).Style(s.Grow(1), s.Padding(16, 18, 24), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
			ui.Icon(iconHistory).AccessHidden(true).Style(s.FontSize(26), s.TextColor(s.Palette.TextMuted))
			ui.Text(locales.HistoryEmpty()).Style(s.FontSize(textSize(13.5)))
			ui.Text(locales.HistoryEmptyHint()).Style(s.FontSize(textSize(11.5)), s.TextColor(s.Palette.TextMuted))
		})
	}, func() {
		ui.Text(locales.HistoryInstructions()).Style(s.Padding(0, 18, 8), s.Shrink(0),
			s.FontSize(textSize(11)), s.TextColor(s.Palette.TextMuted))
		tahoe.ScrollBody(func() {
			ui.Box().Style(s.Width(s.Fill), s.Columns(s.Tracks(s.Fr(1), s.Fr(1))), s.Gap(10)).Children(func() {
				ui.DynamicOn(hw.entriesChanged.Get, func(uint64) {
					for i, entry := range hw.entries {
						a.paintHistoryCard(hw, i+1, entry)
					}
				})
			})
		}).Label(func() string { return locales.HistoryCount(count()) })
	})
}

func (a *app) paintHistoryCard(hw *historyWindow, idx int, e store.Entry) {
	c := ui.Current()
	tahoe.Card(ui.Column().Key(e.ID)).Style(s.MinWidth(0), s.Padding(8), s.Gap(6),
		s.Hover(s.BorderColor(s.Palette.Accent))).Children(func() {
		thumb := ui.ButtonBase().Key("thumbnail").Label(locales.HistoryEntry(idx)).Tooltip(locales.HistoryThumbnailTip()).
			Style(s.Width(s.Fill), s.Height(116), s.Radius(10), s.Overflow(s.Clip), s.Background(s.Palette.Surface),
				s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
			OnClick(func() { hw.historyCopy(e) }).
			OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerRelease && ev.Button == 0 && ev.Clicks == 2 {
					a.historyPin(hw, e)
				}
			})
		if e.FilePath != "" {
			thumb.DragDataFrom(func() transfer.Data {
				data, _ := transfer.FileData(e.FilePath)
				return data
			})
		}
		thumb.Children(func() {
			ui.DynamicOn(func() *ui.Bitmap {
				_ = hw.thumbsChanged.Get()
				return hw.thumbs[e.ID]
			}, func(bmp *ui.Bitmap) {
				if bmp != nil {
					ui.Image(bmp).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill)).AccessHidden(true).IgnoreInput(true)
				}
			})
		})

		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Textf("%d×%d", e.Width, e.Height).Style(s.FontSize(textSize(11)), s.FontFeatures("tnum"))
			ui.Text(func() string {
				return locales.In(c.Region().Get().FormatLocale(c.Locale())).HistoryTime(e.CreatedAt)
			}).
				Style(s.FontSize(textSize(10.5)), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted))
		})
		ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(3), s.Wrap(true)).Children(func() {
			pinMiniIconBtn(iconCopy, locales.CopyHistoryEntry(idx), locales.CopyToClipboard()).OnClick(func() { hw.historyCopy(e) })
			pinMiniIconBtn(iconPin, locales.PinHistoryEntry(idx), locales.PinAsFloating()).OnClick(func() { a.historyPin(hw, e) })
			pinMiniIconBtn(iconSave, locales.SaveHistoryEntry(idx), locales.SaveAsPNG()).OnClick(func() { a.historySave(hw, e) })
			pinMiniIconBtn(iconTemplate, locales.TemplateHistoryEntry(idx), locales.ApplyTemplateTip()).OnClick(func() {
				a.historyDecodeAsync(hw, e, func(img *image.NRGBA, _ []byte) {
					a.openTemplateWindow(img, image.Rectangle{})
				})
			})
			pinMiniIconBtn(iconOCR, locales.OcrHistoryEntry(idx), locales.ExtractText()).OnClick(func() {
				a.historyDecodeAsync(hw, e, func(img *image.NRGBA, _ []byte) { a.RecognizeImage(img) })
			})
			pinMiniIconBtn(iconTrash, locales.DeleteHistoryEntryNumber(idx), locales.DeleteHistoryEntry()).
				Style(s.Hover(s.TextColor(s.Palette.Danger))).OnClick(func() {
				if a.history != nil {
					a.history.Delete(e.ID)
					a.reloadHistoryWindow()
					a.refreshMenu()
				}
			})
		})
	})
}

func copyResultMessage(err error, success string) string {
	if err != nil {
		return locales.CopyFailedDetail(err.Error())
	}
	return success
}
