package main

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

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

var clipStarTint = s.LightDark(s.RGB(174, 104, 0), s.RGB(255, 193, 65))

type clipFilter struct {
	label string
	query cliplog.Query
}

func clipFilters(timeline bool) []clipFilter {
	filters := []clipFilter{
		{locales.ClipAll(), cliplog.Query{}},
		{locales.ClipText(), cliplog.Query{Type: "text"}},
		{locales.ClipLink(), cliplog.Query{Type: "url"}},
		{locales.ClipImage(), cliplog.Query{Type: "image"}},
		{locales.ClipFile(), cliplog.Query{Type: "file"}},
		{locales.ClipFavorites(), cliplog.Query{Favorite: true}},
	}
	if timeline {
		filters = append(filters, clipFilter{locales.ClipScreens(), cliplog.Query{Type: "screenshot"}})
	}
	return filters
}

func clipKind(kind string) (*ui.SVG, string) {
	switch kind {
	case "url":
		return iconLink, locales.ClipURL()
	case "image":
		return iconPolaroid, locales.ClipPicture()
	case "file":
		return iconFolder, locales.ClipFiles()
	case "screenshot":
		return iconWindowOnly, locales.ClipScreen()
	default:
		return iconText, locales.ClipText()
	}
}

func clipSummary(e cliplog.Entry) string {
	if len(e.Files) > 0 {
		return filepath.Base(e.Files[0])
	}
	text := strings.TrimSpace(e.Text)
	if text == "" {
		_, kind := clipKind(e.Type)
		return kind
	}
	// Keep multi-line copies readable in one row. Search and preview use the full text.
	text, _, _ = strings.Cut(text, "\n")
	if len(text) > 256 {
		end := 256
		for !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end] + "…"
	}
	return strings.Join(strings.Fields(text), " ")
}

func clipSelection(entries *ui.Memo[[]cliplog.Entry], query *ui.Memo[cliplog.Query], selected *ui.Signal[string]) *ui.Memo[*cliplog.Entry] {
	// A new search starts at the first match. A refresh keeps the selected
	// ID, or selects the nearest row if the old item was deleted.
	var previousQuery cliplog.Query
	ui.WatchFunc(entries.Get, func(items, prev []cliplog.Entry) {
		currentQuery := query.Peek()
		changed := currentQuery != previousQuery
		previousQuery = currentQuery
		if len(items) == 0 {
			selected.Set("")
			return
		}
		if changed {
			selected.Set(items[0].ID)
			return
		}
		id := selected.Peek()
		match := func(e cliplog.Entry) bool { return e.ID == id }
		if slices.ContainsFunc(items, match) {
			return
		}
		index := max(0, slices.IndexFunc(prev, match))
		selected.Set(items[min(index, len(items)-1)].ID)
	}, nil)
	return ui.NewMemoFunc(func() *cliplog.Entry {
		id := selected.Get()
		items := entries.Get()
		for i := range items {
			if items[i].ID == id {
				return &items[i]
			}
		}
		return nil
	}, func(a, b *cliplog.Entry) bool {
		if a == nil || b == nil {
			return a == b
		}
		// Unrelated copies should not reset the preview scroll or selection.
		return a.ID == b.ID && a.Favorite == b.Favorite && a.CreatedAt == b.CreatedAt && a.App == b.App
	})
}

// Suggest only application names present in this view. Keep typed partial
// matches valid even when the user does not pick an option.
func clipSources(entries []cliplog.Entry) []string {
	var names []string
	seen := make(map[string]bool)
	for _, item := range entries {
		key := strings.ToLower(item.App)
		if key != "" && !seen[key] {
			seen[key] = true
			names = append(names, item.App)
		}
	}
	slices.Sort(names)
	return names
}

func (a *app) paintClipBrowser(hw *historyWindow, timeline bool, focus *ui.Signal[string]) {
	search, source := ui.NewSignal(""), ui.NewSignal("")
	kind, since := ui.NewSignal(0), ui.NewSignal(0)
	selected := ui.NewSignal("")
	filters := clipFilters(timeline)
	labels := make([]string, len(filters))
	for i, f := range filters {
		labels[i] = f.label
	}
	query := ui.NewMemo(func() cliplog.Query {
		q := filters[kind.Get()].query
		q.Search = search.Get()
		q.App = source.Get()
		q.Since = []string{"", "today", "7d", "30d"}[since.Get()]
		return q
	})
	all := ui.NewMemoFunc(func() []cliplog.Entry {
		hw.entriesChanged.Get()
		return a.timeline(timeline)
	}, nil)
	sources := ui.NewMemoFunc(func() []string { return clipSources(all.Get()) }, slices.Equal[[]string])
	entries := ui.NewMemoFunc(func() []cliplog.Entry {
		q := query.Get()
		cutoff, _ := cliplog.Cutoff(q.Since, time.Now())
		return q.Filter(all.Get(), cutoff)
	}, nil)
	current := clipSelection(entries, query, selected)
	act := func(paste bool) {
		if e := current.Peek(); e != nil {
			a.copyClip(hw, *e, paste)
		}
	}
	reset := func() {
		search.Set("")
		source.Set("")
		kind.Set(0)
		since.Set(0)
		focus.Set("search")
	}

	hasItems := func() bool { return len(all.Get()) > 0 }
	ui.Watch(hasItems, func(has, had bool) {
		if had && !has {
			reset()
		}
	})
	ui.Watch(selected.Get, func(_, last string) {
		if last != "" {
			hw.setStatusBadge("")
		}
	})
	c := ui.Current()
	short := func() bool { return c.Size().Get().Width < textSizeFor(c, 510) }
	ui.Show(hasItems, func() {
		ui.Row().Key("clip-filters").Role(ui.RoleSearch).Label(locales.ClipFilters()).Style(s.Align(s.Center), s.Gap(8), s.Padding(2, 16, 12), s.Shrink(0)).Children(func() {
			field := ui.SearchField(search).Placeholder(func() string {
				if short() {
					return locales.ClipSearchShort()
				}
				return locales.ClipSearch()
			}).OnSubmit(func() { act(true) })
			field.OnTextKey(func(k ui.TextKey) bool {
				if k.Mods != ui.Cmd || k.Key != ui.KeyC || current.Peek() == nil {
					return false
				}
				if start, end := field.TextSelection(); start != end {
					return false
				}
				act(false)
				return true
			})
			field.Key("clip-search").Label(locales.ClipSearch()).KeyShortcuts(ui.Cmd, ui.KeyF).FocusBind(focus, "search").OnShortcut(0, ui.KeyDown, func() {
				if current.Peek() != nil {
					focus.Set("list")
				}
			}).Style(s.MinWidth(0), s.Grow(1), s.Radius(9), s.FontSize(textSize(13)), s.Dynamic(func() s.Attr {
				if search.Get() == "" {
					return s.Padding(5, 8, 5, 28)
				}
				return s.Padding(5, 26, 5, 28)
			}))
			ui.Shortcut(ui.Cmd, ui.KeyF, func() {
				focus.Set("search")
				field.SetTextSelection(0, utf8.RuneCountInString(search.Peek()))
			})
			ui.Autocomplete(source, sources, ui.AutocompleteOptions{OpenOnClick: true}).Placeholder(func() string {
				if short() {
					return locales.ClipAppShort()
				}
				return locales.ClipSource()
			}).Key("clip-source").Label(locales.ClipSource()).Style(s.Width(s.Percent(20)), s.MinWidth(0), s.Padding(5, 9), s.FontSize(textSize(13)), s.Radius(9))
			selectSize := s.Dynamic(func() s.Attr {
				if short() {
					return s.Of(s.Width(textSizeFor(c, 76)), s.Padding(0, 7), s.Gap(3))
				}
				return s.Attr{}
			})
			tahoe.Select(kind, tahoe.SelectOptions{Key: "clip-kind", Label: locales.ClipAll(), Options: labels, Chevron: iconChevronDown, MinWidth: 104}).Style(selectSize, s.Shrink(0))
			tahoe.Select(since, tahoe.SelectOptions{
				Key: "clip-since", Label: locales.ClipAllDates(), Chevron: iconChevronDown, MinWidth: 106,
				Options: []string{locales.ClipAllDates(), locales.ClipToday(), locales.ClipDays(7), locales.ClipDays(30)},
			}).Style(selectSize, s.Shrink(0))
		})
	})
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() { act(true) })
	const defaultShare = 38
	listShare := ui.NewSignal[float32](defaultShare)
	// Bound work as virtual rows mount. A detail preview never waits behind
	// a screenful of thumbnails. No additional images are written to disk.
	thumbs := make(chan struct{}, 2)
	previews := make(chan struct{}, 1)
	ui.Show(func() bool { return len(entries.Get()) != 0 }, func() {
		ui.SplitPercent(listShare, func() {
			tahoe.Card(ui.Column()).Style(s.Padding(5), s.Width(s.Fill), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
				list := ui.List(entries.Get, func(e cliplog.Entry) string { return e.ID }, func(e cliplog.Entry, row ui.ListRow) {
					paintClipSummary(e, row, thumbs)
				}).
					Select(selected).RowLabel(clipRowLabel).
					RowStyle(s.Of(s.Padding(9, 10), s.Radius(12), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover)))).
					OnActivate(func(e cliplog.Entry) { a.copyClip(hw, e, false) })
				list.Key("clip-list").Label(locales.ClipList()).KeyShortcuts(ui.Cmd, ui.KeyC).
					FocusBind(focus, "list").FocusRingOffset(1).
					Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Radius(13)).
					OnShortcut(ui.Cmd, ui.KeyC, func() { act(false) })
				ui.Watch(query.Get, func(next, previous cliplog.Query) {
					list.ScrollTo(0, s.Start)
					if next != previous {
						hw.setStatusBadge("")
					}
				})
			})
		}, func() {
			ui.DynamicOn(current.Get, func(e *cliplog.Entry) {
				if e != nil {
					a.paintClipDetail(hw, *e, previews)
				}
			})
		}).Label(locales.ClipDivider()).Gap(10).Reset(defaultShare).
			LimitsFunc(func(room float32) ui.SplitLimits {
				return ui.SplitLimits{FirstMin: 172, FirstMax: room * .62, SecondMin: 280}
			}).Key("clip-browser").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(0, 16))
	}, func() {
		a.paintClipEmpty(hw, query, reset)
	})
	a.paintClipFooter(hw, all, entries, query, reset)
}

func (a *app) paintClipEmpty(hw *historyWindow, query *ui.Memo[cliplog.Query], reset func()) {
	ui.Column().Key("clip-empty").Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 22), s.Gap(6), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.DynamicOn(func() bool { return query.Get() != (cliplog.Query{}) }, func(filtered bool) {
			if filtered {
				ui.Icon(iconLoupe).AccessHidden(true).Style(s.FontSize(28), s.TextColor(s.Palette.TextMuted))
				ui.Text(locales.ClipEmpty()).Style(s.FontSize(textSize(14)), s.FontWeight(600))
				miniPillBtn(nil, locales.ClipReset(), false).OnClick(reset)
				return
			}
			ui.Box().AccessHidden(true).Style(s.Width(54), s.Height(54), s.Radius(16), s.Margin(0, 0, 8), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Palette.Accent.Alpha(.10))).Children(func() {
				ui.Icon(iconClipboard).Style(s.FontSize(30), s.TextColor(s.Palette.Accent))
			})
			ui.Text(locales.ClipNoHistory()).Style(s.FontSize(textSize(14)), s.FontWeight(600))
			ui.Text(func() string {
				hw.entriesChanged.Get()
				if a.cfg.RecordClipboard {
					return locales.ClipWait()
				}
				return locales.ClipOff()
			}).Style(s.FontSize(textSize(12)), s.MaxWidth(470), s.TextAlign(s.Center), s.TextColor(s.Palette.TextMuted))
			ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Margin(9, 0, 0)).Children(func() { a.paintClipRecording(hw) })
		})
	})
}

func clipRowLabel(e cliplog.Entry) string {
	_, label := clipKind(e.Type)
	return locales.ClipListItem(label, clipSummary(e), e.App, e.CreatedAt.Local().Format("01-02 15:04:05"))
}

func paintClipSummary(e cliplog.Entry, row ui.ListRow, thumbs chan struct{}) {
	stamp := e.CreatedAt.Local()
	format := "01-02 15:04"
	if now := time.Now(); now.Year() == stamp.Year() && now.YearDay() == stamp.YearDay() {
		format = "15:04"
	}
	icon, _ := clipKind(e.Type)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
		paintClipMarker(e, icon, row, thumbs)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(clipSummary(e)).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontSize(textSize(13)), s.FontWeight(500))
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(5)).Children(func() {
				if e.Favorite {
					ui.Icon(iconStarFilled).Style(s.FontSize(11), s.When(func() bool { return !row.Focused() }, s.TextColor(clipStarTint))).Label(locales.ClipFavorites())
				}
				ui.Text(e.App).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(textSize(11)), s.Opacity(.78))
				ui.Text(stamp.Format(format)).Style(s.Shrink(0), s.SingleLine(true), s.FontSize(textSize(10.5)), s.FontFeatures("tnum"), s.Opacity(.78))
			})
		})
	})
}

func (a *app) paintClipDetail(hw *historyWindow, e cliplog.Entry, previews chan struct{}) {
	icon, kind := clipKind(e.Type)
	meta := e.CreatedAt.Local().Format("2006-01-02 15:04:05")
	if e.App != "" {
		meta = e.App + " · " + meta
	}
	c := ui.Current()
	compact := func() bool { return c.Size().Get().Height < textSizeFor(c, 302) }
	copyItem := func() { a.copyClip(hw, e, false) }
	pasteItem := func() { a.copyClip(hw, e, true) }
	tahoe.Card(ui.Column().Key(e.ID)).Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Dynamic(func() s.Attr {
		if compact() {
			return s.Of(s.Padding(6, 10, 9), s.Gap(5))
		}
		return s.Of(s.Padding(14), s.Gap(10))
	})).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Shrink(0)).Children(func() {
			ui.Show(func() bool { return !compact() }, func() {
				ui.Icon(icon).AccessHidden(true).Style(s.TextColor(s.Palette.Accent), s.FontSize(textSize(14)))
			})
			ui.Text(kind).Description(meta).Tooltip(meta).Style(s.FontWeight(600), s.FontSize(textSize(13)), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Basis(0)).Children(func() {
				ui.Show(func() bool { return !compact() }, func() {
					// The heading describes the source and time at every size.
					ui.Text(meta).AccessHidden(true).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontSize(textSize(11)), s.TextColor(s.Palette.TextMuted)).Tooltip(meta)
				})
			})
			ui.Show(compact, func() {
				pinMiniIconBtn(iconCopy, locales.Copy(), locales.ClipCopyTip()).OnClick(copyItem)
				pinMiniIconBtn(iconClipboard, locales.ClipPaste(), locales.ClipPasteTip()).KeyShortcuts(ui.Cmd, ui.KeyEnter).OnClick(pasteItem)
			})
			if e.Path != "" {
				pinMiniIconBtn(iconOCR, locales.ExtractText(), locales.ExtractText()).OnClick(func() {
					a.historyDecodeAsync(hw, store.Entry{FilePath: e.Path}, func(img *image.NRGBA, _ []byte) { a.RecognizeImage(img) })
				})
			}
			if e.Type != "screenshot" {
				label, star := locales.ClipStar(), iconStar
				if e.Favorite {
					label, star = locales.ClipUnstar(), iconStarFilled
				}
				pinMiniIconBtn(star, label, label).Role(ui.RoleToggleButton).Checked(e.Favorite).
					Style(s.Checked(s.TextColor(clipStarTint))).OnClick(func() { a.changeClips(hw, e.ID, false) })
				pinMiniIconBtn(iconTrash, locales.ClipDelete(), locales.ClipDelete()).Style(s.Hover(s.TextColor(s.Palette.Danger))).OnClick(func() { a.changeClips(hw, e.ID, true) })
			}
		})
		if e.Path != "" {
			paintClipImage(e.Path, previews)
		} else {
			body := e.Text
			if len(e.Files) != 0 {
				body = strings.Join(e.Files, "\n")
			}
			ui.ScrollView().Key("content").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Text(body).Selectable().Style(s.Width(s.Fill), s.FontSize(textSize(14)), s.Padding(0, 4, 4, 0))
			})
		}
		ui.Show(func() bool { return !compact() }, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Justify(s.End), s.Shrink(0)).Children(func() {
				miniPillBtnLabeled(iconClipboard, locales.ClipPaste()+"  ⌘↵", locales.ClipPaste(), false).
					KeyShortcuts(ui.Cmd, ui.KeyEnter).Tooltip(locales.ClipPasteTip()).OnClick(pasteItem)
				miniPillBtnLabeled(iconCopy, locales.Copy()+"  ⌘C", locales.Copy(), true).
					Tooltip(locales.ClipCopyTip()).OnClick(copyItem)
			})
		})
	})
}

func loadClipBitmap(path string, maxSide int, slots chan struct{}) *ui.Async[ui.ImageSource] {
	return ui.NewAsync(nil, func(ctx context.Context, _ struct{}) (ui.ImageSource, error) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return ui.DecodeBitmapScaled(raw, maxSide)
	})
}

func paintClipMarker(e cliplog.Entry, icon *ui.SVG, row ui.ListRow, slots chan struct{}) {
	ui.Box().AccessHidden(true).Style(s.Width(30), s.Height(30), s.Shrink(0), s.Radius(8), s.Overflow(s.Clip),
		s.Align(s.Center), s.Justify(s.Center), s.Background(s.Palette.Accent.Alpha(.09)),
		s.When(row.Focused, s.Background(s.RGBA(255, 255, 255, .2)))).Children(func() {
		symbol := func() {
			ui.Icon(icon).Style(s.FontSize(16), s.When(func() bool { return !row.Focused() }, s.TextColor(s.Palette.Accent)))
		}
		if e.Path == "" {
			symbol()
			return
		}
		thumb := loadClipBitmap(e.Path, 96, slots)
		ui.Errored(func(error, func()) { symbol() }, func() {
			ui.Loading(symbol, func() {
				ui.Image(thumb.Get).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
			})
		})
	})
}

func paintClipImage(path string, slots chan struct{}) {
	preview := loadClipBitmap(path, 1440, slots)
	ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Errored(func(error, func()) { ui.Text(locales.ClipUnavailable()) }, func() {
			ui.Loading(func() { ui.Text(locales.ClipLoading()) }, func() {
				ui.Image(preview.Get).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
			})
		})
	})
}

func (a *app) paintClipRecording(hw *historyWindow) {
	ui.DynamicOn(func() bool { hw.entriesChanged.Get(); return a.cfg.RecordClipboard }, func(on bool) {
		action, status := locales.ClipResume(), locales.ClipPaused()
		icon, dot := iconPlay, s.Palette.TextMuted
		if on {
			action, status = locales.ClipPause(), locales.ClipOn()
			icon, dot = iconPause, s.LightDark(s.RGB(30, 148, 85), s.RGB(60, 206, 128))
		} else if a.clips.store == nil {
			action, status = locales.ClipStart(), locales.ClipDisabled()
		}
		ui.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
			ui.Box().AccessHidden(true).Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(dot))
			ui.Text(status).Style(s.FontSize(textSize(11.5)), s.TextColor(s.Palette.TextMuted))
		})
		miniPillBtn(icon, action, !on).OnClick(func() {
			next := a.cfg
			next.RecordClipboard = !on
			a.applyAndSaveSettings(next)
		})
	})
}

func (a *app) paintClipFooter(hw *historyWindow, all, entries *ui.Memo[[]cliplog.Entry], query *ui.Memo[cliplog.Query], reset func()) {
	c := ui.Current()
	compact := func() bool { return c.Size().Get().Width < textSizeFor(c, 550) }
	confirm := ui.NewSignal(false)
	message := ui.NewMemo(func() string {
		hw.entriesChanged.Get()
		if errors.Is(a.clips.err, cliplog.ErrFull) {
			return locales.ClipFull()
		}
		if a.clips.err != nil {
			return locales.ClipError()
		}
		return hw.badge.Text(hw.statusBadge)
	})
	ui.Column().Key("clip-footer").Style(s.Padding(9, 16, 12), s.Shrink(0), s.Gap(6)).Children(func() {
		ui.DynamicOn(message.Get, func(msg string) {
			if msg != "" && msg != locales.CopiedToClipboard() {
				ui.Text(msg).Role(ui.RoleStatus).Style(s.FontSize(textSize(11.5)), s.TextColor(s.Palette.TextMuted))
			}
		})
		ui.Show(func() bool { return len(all.Get()) != 0 }, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(9)).Children(func() {
				a.paintClipRecording(hw)
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return len(entries.Get()) > 0 && query.Get() != (cliplog.Query{}) }, func() {
					ui.Show(compact, func() {
						pinMiniIconBtn(iconUndo, locales.ClipReset(), locales.ClipReset()).OnClick(reset)
					}, func() {
						miniPillBtn(iconClose, locales.ClipReset(), false).OnClick(reset)
					})
				})
				ui.Show(func() bool { return message.Get() == locales.CopiedToClipboard() }, func() {
					ui.Row().Role(ui.RoleStatus).Label(locales.CopiedToClipboard()).Style(s.Align(s.Center), s.Gap(4), s.TextColor(s.Palette.Accent)).Children(func() {
						ui.Icon(iconCheck).AccessHidden(true).Style(s.FontSize(textSize(13)))
						ui.Text(locales.ClipCopied()).Style(s.FontSize(textSize(11.5)), s.FontWeight(600))
					})
				}, func() {
					ui.Text(func() string { return locales.ClipCount(len(entries.Get())) }).Style(s.FontSize(textSize(11.5)), s.TextColor(s.Palette.TextMuted))
				})
				disabled := func() bool {
					return !slices.ContainsFunc(all.Get(), func(e cliplog.Entry) bool { return e.Type != "screenshot" })
				}
				clearAll := func() { confirm.Set(true) }
				ui.Show(compact, func() {
					miniPillBtnLabeled(iconTrash, locales.ClearAll(), locales.ClipClear(), false).
						Tooltip(locales.ClipClear()).Disabled(disabled).OnClick(clearAll)
				}, func() {
					miniPillBtn(iconTrash, locales.ClipClear(), false).Disabled(disabled).OnClick(clearAll)
				})
			})
		})
	})
	ui.AlertDialog(confirm, locales.ClipClearTitle(), locales.ClipConfirm(),
		ui.AlertButton{Label: locales.Cancel()},
		ui.AlertButton{Label: locales.ClipConfirmDelete(), Destructive: true, OnClick: func() {
			a.changeClips(hw, "", true)
			if a.clips.err == nil {
				reset()
			}
		}})
}
