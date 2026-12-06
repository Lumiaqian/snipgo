package main

import (
	"slices"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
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

func paintLanguageSetting(c *ui.Context, chosen string, apply func(string)) {
	tags := append([]string{""}, mygo.App.Languages()...)
	option := slices.Index(tags, chosen)
	if option < 0 {
		option = slices.Index(tags, i18n.Match([]string{chosen}, tags[1:]))
	}
	p := tahoe.CurrentPalette(c)
	ui.Row(c.Key("language-row")).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, locales.Language()).AccessHidden(true).Grow(1).FontSize(tahoe.TextSize(c, 12)).TextColor(p.Text)
		selectLanguage := ui.SelectBase(c.Key("language"), &option)
		label := func(i int) string {
			if i == 0 {
				return locales.FollowSystem()
			}
			return i18n.Autonym(tags[i])
		}
		selectLanguage.Trigger.Label(locales.Language()).Value(label(option)).
			MinHeight(28).Padding(4, 10).Gap(8).AlignItems(ui.Center).
			Radius(9).Background(p.InputBg).Border(1, p.InputBorder).
			Children(func() {
				ui.Text(c, label(option)).AccessHidden(true).FontSize(tahoe.TextSize(c, 12)).TextColor(p.Text)
				ui.Text(c, "⌄").AccessHidden(true).TextColor(p.TextSecondary)
			})
		selectLanguage.Popup(func(panel ui.Element) {
			panel.Padding(4).Radius(9).Background(tahoe.ContentColor(p.Dark)).Border(1, p.InputBorder)
			for i, tag := range tags {
				item := selectLanguage.Item(i).Key("language-option-"+tag).
					MinHeight(26).Padding(4, 10).Radius(6).Label(label(i))
				if item.Highlighted() {
					item.Background(p.ActiveBg)
				}
				item.Children(func() {
					ui.Text(c, label(i)).FontSize(tahoe.TextSize(c, 12)).TextColor(p.Text)
				})
			}
		})
		if selectLanguage.Trigger.Changed() {
			apply(tags[option])
		}
	})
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
