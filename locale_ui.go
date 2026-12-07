package main

import (
	"slices"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/locales"
)

// textMessage resolves status text on each frame so a language change keeps
// the underlying operation and its result available.
type textMessage func() string

func (m textMessage) Text() string {
	if m == nil {
		return ""
	}
	return m()
}

func (a *app) localeChanged() {
	a.refreshMenu()
	if a.setWin != nil {
		updateWindowTitle(a.setWin.win, locales.SettingsWindowTitle())
	}
	if a.histWin != nil {
		updateWindowTitle(a.histWin.win, locales.HistoryWindowTitle())
	}
	if a.ocr != nil {
		updateWindowTitle(a.ocr.win, locales.OcrWindowTitle())
	}
	if a.tplWin != nil {
		updateWindowTitle(a.tplWin.win, locales.TemplateWindowTitle())
	}
	if a.upd != nil {
		updateWindowTitle(a.upd.win, locales.UpdateWindowTitle())
	}
	if a.recStudio != nil {
		updateWindowTitle(a.recStudio.win, locales.RecordWindowTitle())
	}
	if a.recording != nil {
		updateWindowTitle(a.recording.ctrl, locales.RecordControlTitle())
	}
	if a.colorToast != nil {
		updateWindowTitle(a.colorToast.win, locales.ActionToastTitle())
	}
	for _, p := range a.pins {
		updateWindowTitle(p.win, locales.PinTitle())
	}
	// The hidden capture frames keep overlayTitle for window exclusion.
}

func updateWindowTitle(w *mygo.Window, title string) {
	if w != nil && !w.IsDestroyed() {
		w.SetTitle(title)
	}
}

func paintLanguageSetting(chosen string, apply func(string)) {
	_ = ui.Current().Locale()
	tags := append([]string{""}, mygo.App.Languages()...)
	option := slices.Index(tags, chosen)
	if option < 0 {
		option = max(0, slices.Index(tags, i18n.Match([]string{chosen}, tags[1:])))
	}
	labels := []string{locales.FollowSystem()}
	for _, tag := range tags[1:] {
		labels = append(labels, i18n.Autonym(tag))
	}
	selected := ui.NewSignal(option)
	tahoe.Select(selected, tahoe.SelectOptions{
		Key: "language", Label: locales.Language(), Options: labels, Chevron: iconChevronDown,
	}).Style(s.AlignSelf(s.Center)).OnChange(func() { apply(tags[selected.Peek()]) })
}

var accentNames = map[string]func() string{
	"blue": locales.AccentBlue, "purple": locales.AccentPurple, "pink": locales.AccentPink,
	"orange": locales.AccentOrange, "green": locales.AccentGreen, "teal": locales.AccentTeal,
	"graphite": locales.AccentGraphite,
}

func accentName(opt tahoe.AccentOption) string {
	if name := accentNames[opt.ID]; name != nil {
		return name()
	}
	return opt.Name
}
