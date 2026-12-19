package main

import (
	"errors"
	"fmt"
	"image"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/cliplog"
	"snipgo/internal/store"
	"snipgo/locales"
)

func (a *app) changeClips(hw *historyWindow, id string, remove bool) {
	h := &a.clips
	if h.store == nil {
		return
	}
	if remove {
		h.generation.Add(1)
	}
	if id == "" {
		if a.cfg.RecordClipboard {
			h.last = boardChange()
		}
		h.err = h.store.Clear()
	} else {
		h.err = h.store.Edit(id, remove)
	}
	hw.setStatusBadge("")
	a.refreshClips()
}

func (a *app) copyClip(hw *historyWindow, e cliplog.Entry, paste bool) {
	var err error
	switch e.Type {
	case "screenshot", "image":
		var raw []byte
		raw, err = os.ReadFile(e.Path)
		if err == nil {
			err = mygo.Clipboard.WriteImage(raw)
		}
	case "file":
		err = mygo.Clipboard.WriteFiles(e.Files...)
	default:
		err = mygo.Clipboard.Write(transfer.TextData(e.Text))
	}
	if err != nil {
		hw.setStatusBadge(locales.CopyFailedDetail(err.Error()))
		return
	}
	change := boardChange()
	a.clips.last = change
	if !paste {
		hw.setStatusBadge(locales.CopiedToClipboard())
		return
	}
	pid := hw.targetPID
	if !activatePasteTarget(pid) {
		hw.setStatusBadge(locales.ClipPasteHint())
		return
	}
	a.closeHistoryWindow()
	time.AfterFunc(160*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if frontPID() == pid && boardChange() == change {
				sendPaste(pid)
			}
		})
	})
}

func clipLabels() []string {
	return []string{locales.ClipAll(), locales.ClipText(), locales.ClipLink(), locales.ClipImage(), locales.ClipFile(), locales.ClipScreens(), locales.ClipFavorites()}
}

const clipPageSize = 20

var clipTypes = []string{"", "text", "url", "image", "file", "screenshot", ""}

func (a *app) paintTimeline(hw *historyWindow) {
	search, source := ui.NewSignal(""), ui.NewSignal("")
	kind, since, page := ui.NewSignal(0), ui.NewSignal(0), ui.NewSignal(0)
	confirm := ui.NewSignal(false)
	preview := ui.NewSignal("")
	reset := func() { page.Set(0); preview.Set(""); confirm.Set(false) }
	tahoe.PanelEnter(tahoe.ContentPanel(hw.win)).Children(func() {
		tahoe.PanelHeader(iconHistory, locales.ClipTimeline(), func() {
			miniPillBtn(nil, locales.ClipScreens(), false).OnClick(func() { hw.timeline.Set(false) })
			ui.DynamicOn(func() bool { hw.entriesChanged.Get(); return a.cfg.RecordClipboard }, func(on bool) {
				label := locales.ClipStart()
				if on {
					label = locales.ClipPause()
				}
				miniPillBtn(nil, label, !on).OnClick(func() {
					next := a.cfg
					next.RecordClipboard = !on
					a.applyAndSaveSettings(next)
				})
			})
		})
		ui.Column().Style(s.Padding(0, 16, 8), s.Gap(7), s.Shrink(0)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				tahoe.TextInput(search).Placeholder(locales.ClipSearch()).OnChange(reset).OnSubmit(func() {
					items := a.filteredClips(search.Peek(), source.Peek(), kind.Peek(), since.Peek())
					if first := page.Peek() * clipPageSize; first < len(items) && !confirm.Peek() {
						a.copyClip(hw, items[first], true)
					}
				}).Key("clip-search").Label(locales.ClipSearch()).AutoFocus().Style(s.MinWidth(0), s.Grow(1))
				tahoe.TextInput(source).Placeholder(locales.ClipSource()).OnChange(reset).Key("clip-source").Label(locales.ClipSource()).Style(s.Width(146))
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
				tahoe.Select(kind, tahoe.SelectOptions{Key: "clip-kind", Label: locales.ClipAll(), Options: clipLabels(), MinWidth: 110}).OnChange(reset)
				tahoe.Select(since, tahoe.SelectOptions{Key: "clip-since", Label: locales.ClipAllDates(), Options: []string{locales.ClipAllDates(), locales.ClipToday(), locales.ClipDays("7"), locales.ClipDays("30")}, MinWidth: 118}).OnChange(reset)
				ui.Box().Style(s.Grow(1))
				miniPillBtn(iconTrash, locales.ClipClear(), false).OnClick(func() { confirm.Set(true) })
			})
			ui.Show(confirm.Get, func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
					ui.Text(locales.ClipConfirm()).Style(s.FontSize(textSize(11.5)))
					miniPillBtn(nil, locales.Cancel(), false).OnClick(reset)
					miniPillBtn(nil, locales.ClipDelete(), true).OnClick(func() { a.changeClips(hw, "", true); reset() })
				})
			})
			ui.DynamicOn(func() string {
				hw.entriesChanged.Get()
				if errors.Is(a.clips.err, cliplog.ErrFull) {
					return locales.ClipFull()
				}
				if a.clips.err != nil {
					return locales.ClipError()
				}
				if msg := hw.badge.Text(hw.statusBadge); msg != "" {
					return msg
				}
				if !a.cfg.RecordClipboard {
					return locales.ClipOff()
				}
				return ""
			}, func(msg string) {
				if msg != "" {
					ui.Text(msg).Style(s.FontSize(textSize(11)), s.TextColor(s.Palette.TextMuted))
				}
			})
		})
		type results struct {
			revision                uint64
			search, source, preview string
			kind, since, page       int
		}
		ui.DynamicOn(func() results {
			return results{hw.entriesChanged.Get(), search.Get(), source.Get(), preview.Get(), kind.Get(), since.Get(), page.Get()}
		}, func(r results) {
			items := a.filteredClips(r.search, r.source, r.kind, r.since)

			last := max(0, (len(items)-1)/clipPageSize)
			current := min(r.page, last)
			tahoe.ScrollBody(func() {
				if len(items) == 0 {
					ui.Text(locales.ClipEmpty()).Style(s.Padding(16), s.TextColor(s.Palette.TextMuted))
				}
				for i, e := range items[current*clipPageSize : min(len(items), (current+1)*clipPageSize)] {
					a.paintClipRow(hw, e, i+1, preview)
				}
			})
			if last > 0 {
				ui.Row().Style(s.Padding(6, 16), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
					if current > 0 {
						miniPillBtn(nil, locales.ClipPrev(), false).OnClick(func() { page.Set(current - 1) })
					}
					ui.Textf("%d / %d", current+1, last+1)
					if current < last {
						miniPillBtn(nil, locales.ClipNext(), false).OnClick(func() { page.Set(current + 1) })
					}
				})
			}
		})
	})
}

func (a *app) filteredClips(search, source string, kind, since int) []cliplog.Entry {
	q := cliplog.Query{Search: search, App: source, Type: clipTypes[kind], Favorite: kind == len(clipTypes)-1, Since: []string{"", "today", "7d", "30d"}[since]}
	cutoff, _ := cliplog.Cutoff(q.Since, time.Now())
	return q.Filter(a.timeline(true), cutoff)
}

func (a *app) paintClipRow(hw *historyWindow, e cliplog.Entry, index int, preview *ui.Signal[string]) {
	label := func(action string) string { return fmt.Sprintf("%s %d", action, index) }
	expanded := preview.Peek() == e.ID
	text := e.Text
	if len(e.Files) > 0 {
		text = strings.Join(e.Files, "\n")
	}
	kind := ""
	if i := slices.Index(clipTypes, e.Type); i >= 0 {
		kind = clipLabels()[i]
	}
	if text == "" {
		text = kind
	}
	tahoe.Card(ui.Column().Key(e.ID)).Style(s.Padding(10, 12), s.Gap(6), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(5), s.Wrap(true)).Children(func() {
			ui.Text(strings.Join([]string{e.CreatedAt.Local().Format("01-02 15:04"), e.App, kind}, "  ·  ")).Style(s.FontSize(textSize(11)), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MaxLines(1))
			if e.Type != "screenshot" {
				star := locales.ClipStar()
				if e.Favorite {
					star = locales.ClipUnstar()
				}
				miniPillBtnLabeled(nil, star, label(star), e.Favorite).OnClick(func() { a.changeClips(hw, e.ID, false) })
				pinMiniIconBtn(iconTrash, label(locales.ClipDelete()), locales.ClipDelete()).OnClick(func() { a.changeClips(hw, e.ID, true) })
			}
			if e.Path != "" {
				pinMiniIconBtn(iconOCR, label(locales.ExtractText()), locales.ExtractText()).OnClick(func() {
					a.historyDecodeAsync(hw, store.Entry{FilePath: e.Path}, func(img *image.NRGBA, _ []byte) { a.RecognizeImage(img) })
				})
			}
			pinMiniIconBtn(iconCopy, label(locales.Copy()), locales.Copy()).OnClick(func() { a.copyClip(hw, e, false) })
			miniPillBtnLabeled(nil, locales.ClipPaste(), label(locales.ClipPaste()), false).OnClick(func() { a.copyClip(hw, e, true) })
		})
		ui.ButtonBase().Key("preview").Label(label(locales.ClipPreview())).Style(s.Width(s.Fill), s.Align(s.Start), s.Cursor(s.CursorPointer)).OnClick(func() {
			if expanded {
				preview.Set("")
			} else {
				preview.Set(e.ID)
			}
		}).Children(func() {
			if expanded && e.Path != "" {
				bmp := ui.NewSignal[*ui.Bitmap](nil)
				a.historyDecodeAsync(hw, store.Entry{FilePath: e.Path}, func(img *image.NRGBA, _ []byte) {
					if !hw.dead.Load() && preview.Peek() == e.ID {
						bmp.Set(ui.NewBitmap(img))
					}
				})
				ui.DynamicOn(bmp.Get, func(b *ui.Bitmap) {
					if b != nil {
						ui.Image(b).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(190))
					}
				})
			} else {
				if !expanded && len(text) > 512 {
					runes := []rune(text)
					if len(runes) > 150 {
						text = string(runes[:150]) + "…"
					}
				}
				body := ui.Text(text).Style(s.FontSize(textSize(13)), s.Width(s.Fill))
				if !expanded {
					body.Style(s.MaxLines(2), s.Ellipsis("…"))
				}
			}
		})
	})
}
