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
	labels := []string{locales.FollowSystem()}
	for _, tag := range tags[1:] {
		labels = append(labels, i18n.Autonym(tag))
	}
	p := tahoe.CurrentPalette(c)
	textSize := tahoe.TextSize(c, 12)
	const popupPadding, popupGap = 4, 4
	width := float32(144)
	for _, label := range labels {
		labelWidth, _ := c.MeasureText(0, ui.Span{Text: label, Size: textSize, Weight: 500})
		width = max(width, labelWidth+textSize+44)
	}
	rowHeight := max(28, tahoe.TextSize(c, 26))
	ui.Row(c.Key("language-row")).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, locales.Language()).AccessHidden(true).Grow(1).FontSize(textSize).TextColor(p.TextSecondary)
		selectLanguage := ui.SelectBase(c.Key("language"), &option)
		trigger := selectLanguage.Trigger.Label(locales.Language()).Value(labels[option]).
			Width(width).Shrink(0).MinHeight(rowHeight).
			Padding(4, 12).Gap(8).AlignItems(ui.Center).Cursor(ui.CursorPointer)
		tahoe.SecondaryChrome(c, trigger, trigger.Hovered() || selectLanguage.Open(), rowHeight/2)
		trigger.Children(func() {
			ui.Text(c, labels[option]).AccessHidden(true).Grow(1).FontSize(textSize).FontWeight(500).TextColor(p.Text)
			ui.Icon(c, iconChevronDown).FontSize(textSize).TextColor(p.TextSecondary).AccessHidden(true).PassThrough()
		})
		selectLanguage.Popup(func(panel ui.Element) {
			tahoe.Card(c, panel).Width(width).Radius(14).Padding(popupPadding).Margin(popupGap, 0, 0, 0).
				Background(tahoe.ContentColor(p.Dark)).Shadow(0, 5, 16, 0, ui.RGBA(0, 0, 0, 0.22))
			for i, label := range labels {
				// Item already owns its input state. Rekeying it loses pointer clicks.
				item := selectLanguage.Item(i).
					FillWidth().MinHeight(rowHeight).Padding(4, 8).Gap(8).
					AlignItems(ui.Center).Radius(9).Label(label).Cursor(ui.CursorPointer)
				fg, checkColor := p.Text, p.Accent
				if item.Highlighted() {
					tahoe.ActiveChipChrome(c, item, 9)
					fg, checkColor = p.ActiveText, p.ActiveText
				}
				item.Children(func() {
					ui.Text(c, label).AccessHidden(true).Grow(1).FontSize(textSize).FontWeight(500).TextColor(fg)
					if i == option {
						ui.Icon(c, iconCheck).FontSize(textSize).TextColor(checkColor).AccessHidden(true).PassThrough()
					}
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
