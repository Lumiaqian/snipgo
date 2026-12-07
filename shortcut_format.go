package main

import (
	"fmt"
	"strings"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/config"
	"snipgo/locales"
)

func (a *app) findShortcutConflict(cfg config.Settings, selfID, candidate string) textMessage {
	want := canonicalShortcutKey(candidate)
	if want == "" {
		return nil
	}
	for _, def := range shortcutDefs {
		if def.id == selfID {
			continue
		}
		if canonicalShortcutKey(*def.ptr(&cfg)) == want {
			return def.label
		}
	}
	if canonicalShortcutKey(restoreShortcut) == want {
		return locales.RestoreClosedPin
	}
	if canonicalShortcutKey(unghostShortcut) == want {
		return locales.RestorePinInteraction
	}
	return nil
}

func formatRecordedShortcut(mods ui.Modifiers, key, physical ui.Key) (string, bool) {
	tok := shortcutKeyToken(physical)
	if tok == "" {
		tok = shortcutKeyToken(key)
	}
	if tok == "" {
		return "", false
	}
	isFnKey := isFunctionKeyToken(tok)
	if !isFnKey && mods&(ui.Cmd|ui.Ctrl|ui.Alt) == 0 {
		return "", false
	}
	var parts []string
	if mods&ui.Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	if mods&ui.Cmd != 0 {
		parts = append(parts, "Cmd")
	}
	parts = append(parts, tok)
	return strings.Join(parts, "+"), true
}

func isFunctionKeyToken(tok string) bool {
	if len(tok) < 2 || tok[0] != 'F' {
		return false
	}
	var n int
	_, err := fmt.Sscanf(tok[1:], "%d", &n)
	return err == nil && n >= 1 && n <= 12 && fmt.Sprintf("F%d", n) == tok
}

func shortcutKeyToken(k ui.Key) string {
	if k >= ui.KeyA && k <= ui.KeyZ {
		return string('A' + byte(k-ui.KeyA))
	}
	if k >= ui.Key0 && k <= ui.Key9 {
		return string('0' + byte(k-ui.Key0))
	}
	if k >= ui.KeyF1 && k <= ui.KeyF12 {
		return fmt.Sprintf("F%d", int(k-ui.KeyF1)+1)
	}
	switch k {
	case ui.KeyEnter:
		return "Enter"
	case ui.KeyTab:
		return "Tab"
	case ui.KeySpace:
		return "Space"
	case ui.KeyBackspace:
		return "Backspace"
	case ui.KeyDelete:
		return "Delete"
	case ui.KeyInsert:
		return "Insert"
	case ui.KeyHome:
		return "Home"
	case ui.KeyEnd:
		return "End"
	case ui.KeyPageUp:
		return "PageUp"
	case ui.KeyPageDown:
		return "PageDown"
	case ui.KeyLeft:
		return "Left"
	case ui.KeyRight:
		return "Right"
	case ui.KeyUp:
		return "Up"
	case ui.KeyDown:
		return "Down"
	case ui.KeyMinus:
		return "-"
	case ui.KeyEqual:
		return "="
	case ui.KeyComma:
		return ","
	case ui.KeyPeriod:
		return "."
	case ui.KeySlash:
		return "/"
	case ui.KeySemicolon:
		return ";"
	case ui.KeyQuote:
		return "'"
	case ui.KeyBracketLeft:
		return "["
	case ui.KeyBracketRight:
		return "]"
	case ui.KeyBackslash:
		return "\\"
	case ui.KeyBackquote:
		return "`"
	default:
		return ""
	}
}

func splitAcceleratorParts(acc string) ([]string, string) {
	s := strings.TrimSpace(acc)
	if s == "" {
		return nil, ""
	}
	var parts []string
	if strings.HasSuffix(s, "++") {
		raw := strings.Split(s[:len(s)-2], "+")
		parts = append(raw, "+")
	} else {
		parts = strings.Split(s, "+")
	}
	if len(parts) == 0 {
		return nil, ""
	}
	mods := make([]string, 0, len(parts)-1)
	for _, p := range parts[:len(parts)-1] {
		mods = append(mods, strings.TrimSpace(p))
	}
	return mods, strings.TrimSpace(parts[len(parts)-1])
}

func parseModFlags(mods []string) (ctrl, alt, shift, cmd bool) {
	for _, m := range mods {
		switch strings.ToLower(m) {
		case "ctrl", "control":
			ctrl = true
		case "alt", "option", "altgr":
			alt = true
		case "shift":
			shift = true
		case "cmd", "command", "super", "meta", "win", "cmdorctrl", "commandorcontrol":
			cmd = true
		}
	}
	return
}

func canonicalShortcutKey(acc string) string {
	mods, key := splitAcceleratorParts(acc)
	if key == "" {
		return ""
	}
	ctrl, alt, shift, cmd := parseModFlags(mods)
	mask := 0
	if ctrl {
		mask |= 1
	}
	if alt {
		mask |= 2
	}
	if shift {
		mask |= 4
	}
	if cmd {
		mask |= 8
	}
	return fmt.Sprintf("%d:%s", mask, strings.ToUpper(key))
}

func formatModSymbols(mods ui.Modifiers) []string {
	var out []string
	if mods&ui.Ctrl != 0 {
		out = append(out, "⌃")
	}
	if mods&ui.Alt != 0 {
		out = append(out, "⌥")
	}
	if mods&ui.Shift != 0 {
		out = append(out, "⇧")
	}
	if mods&ui.Cmd != 0 {
		out = append(out, "⌘")
	}
	return out
}

func formatMacShortcutSymbols(acc string) []string {
	mods, key := splitAcceleratorParts(acc)
	if key == "" {
		return nil
	}
	ctrl, alt, shift, cmd := parseModFlags(mods)
	var out []string
	if ctrl {
		out = append(out, "⌃")
	}
	if alt {
		out = append(out, "⌥")
	}
	if shift {
		out = append(out, "⇧")
	}
	if cmd {
		out = append(out, "⌘")
	}
	switch strings.ToLower(key) {
	case "enter", "return":
		out = append(out, "↩")
	case "tab":
		out = append(out, "⇥")
	case "backspace":
		out = append(out, "⌫")
	case "delete", "del":
		out = append(out, "⌦")
	case "escape", "esc":
		out = append(out, "⎋")
	case "space":
		out = append(out, "Space")
	case "up":
		out = append(out, "↑")
	case "down":
		out = append(out, "↓")
	case "left":
		out = append(out, "←")
	case "right":
		out = append(out, "→")
	default:
		out = append(out, strings.ToUpper(key))
	}
	return out
}

func (sw *settingsWindow) setShortcutError(msg textMessage) {
	sw.recordingErr = msg
	sw.recorderError.Set(msg.Text())
}

func (a *app) shortcutRecorderRow(sw *settingsWindow, def shortcutItemDef, defaults config.Settings) {
	defaultValue := *def.ptr(&defaults)
	current := func() string {
		cfg := sw.settings.Get()
		return *def.ptr(&cfg)
	}
	tahoe.FormRow(tahoe.FormRowOptions{Label: def.label(), Control: func() {
		ui.Row().Style(s.Gap(5), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Show(func() bool { return sw.recorder.Get() == def.id }, func() {
				cancel := func() {
					sw.setShortcutError(nil)
					a.stopShortcutRecording(sw, true)
				}
				btn := shortcutButton(locales.RecordShortcutLabel(def.label()), locales.ShortcutRecordingTip()).
					Key("recording").AutoFocus().OnClick(cancel).
					Style(s.Background(s.Palette.Selection), s.BorderColor(s.Palette.Accent)).
					OnKeyUp(func(event ui.KeyEvent) bool {
						sw.heldMods.Set(event.Mods)
						return true
					}).OnKey(func(event ui.KeyEvent) bool {
					sw.heldMods.Set(event.Mods)
					if event.Mods == 0 && (event.Key == ui.KeyEscape || event.Physical == ui.KeyEscape) {
						cancel()
						return true
					}
					a.recordShortcutKey(sw, def, event)
					return true
				})
				btn.Children(func() {
					ui.DynamicOn(sw.heldMods.Get, func(mods ui.Modifiers) {
						if mods == 0 {
							ui.Text(locales.PressShortcut()).Style(s.FontSize(textSize(11)), s.NoWrap(true))
							return
						}
						for _, sym := range formatModSymbols(mods) {
							paintKeycap(sym)
						}
						ui.Text("…").Style(s.FontSize(textSize(12)), s.FontWeight(600))
					})
				})
			}, func() {
				ui.Show(func() bool { return current() != defaultValue }, func() {
					pinMiniIconBtn(iconUndo, locales.ResetShortcutLabel(def.label()),
						locales.ShortcutDefaultTip(strings.Join(formatMacShortcutSymbols(defaultValue), " "))).
						OnClick(func() {
							*def.ptr(&sw.draft) = defaultValue
							sw.setShortcutError(nil)
							a.commitSettings(sw, locales.ShortcutResetDone())
						})
				})
				occupied := func() bool {
					_ = sw.settings.Get()
					return a.shortcutError(def.id) != nil
				}
				ui.Show(occupied, func() {
					ui.Text(locales.ShortcutOccupied()).Style(s.FontSize(textSize(10.5)), s.FontWeight(600), s.TextColor(s.Palette.Danger))
				})
				shortcutButton(locales.RecordShortcutIdle(def.label()), locales.ShortcutIdleTip()).
					Key(def.id).
					Style(s.When(occupied, s.Background(s.RGBA(235, 68, 60, .14)), s.BorderColor(s.Palette.Danger))).
					OnClick(func() { a.startShortcutRecording(sw, def.id) }).
					Children(func() {
						ui.DynamicOn(current, func(shortcut string) {
							for _, sym := range formatMacShortcutSymbols(shortcut) {
								paintKeycap(sym)
							}
						})
					})
			})
		})
	}})
}

func (a *app) recordShortcutKey(sw *settingsWindow, def shortcutItemDef, event ui.KeyEvent) {
	if shortcutKeyToken(event.Physical) == "" && shortcutKeyToken(event.Key) == "" {
		return
	}
	candidate, ok := formatRecordedShortcut(event.Mods, event.Key, event.Physical)
	if !ok {
		sw.setShortcutError(locales.ShortcutModifierRequired)
		sw.setSavedBadge("")
		return
	}
	if conflict := a.findShortcutConflict(sw.draft, def.id, candidate); conflict != nil {
		sw.setShortcutError(func() string { return locales.ShortcutDuplicate(conflict()) })
		sw.setSavedBadge("")
		return
	}
	*def.ptr(&sw.draft) = candidate
	sw.setShortcutError(nil)
	a.stopShortcutRecording(sw, false)
	a.applyAndSaveSettings(sw.draft)
	sw.draftChanged()
	if err := a.shortcutError(def.id); err != nil {
		symbols := strings.Join(formatMacShortcutSymbols(candidate), "")
		sw.setShortcutError(func() string { return locales.ShortcutPossiblyInUse(symbols) })
		sw.setSavedBadge(locales.ShortcutConflict())
	} else {
		sw.setSavedBadge(locales.ShortcutActive())
	}
}

func shortcutButton(label, tip string) ui.Element {
	return tahoe.SecondaryChrome(ui.ButtonBase().Label(label).Tooltip(tip), 11).
		Style(s.MinHeight(textSize(28)), s.Padding(2, 7), s.Gap(3), s.Align(s.Center),
			s.Cursor(s.CursorPointer), s.Wrap(true), s.MinWidth(0))
}

func paintKeycap(label string) {
	ui.Row().Style(s.MinWidth(textSize(19)), s.MinHeight(textSize(20)), s.Padding(0, 3), s.Align(s.Center),
		s.Justify(s.Center), s.Radius(6), s.Background(s.Palette.Surface), s.BorderWidth(1),
		s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Text(label).Style(s.FontSize(textSize(11)), s.FontWeight(600), s.NoWrap(true))
	})
}
