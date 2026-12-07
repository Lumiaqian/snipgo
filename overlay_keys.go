package main

import (
	"image/color"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/annotate"
	"snipgo/internal/beautify"
	"snipgo/internal/session"
	"snipgo/locales"
)

func (a *app) sampleColorToPaletteWithFeedback() {
	var noticeWin *mygo.Window
	for _, ov := range a.overlays {
		if a.ownsCursorDisplay(ov) {
			noticeWin = ov.win
			break
		}
	}
	if noticeWin == nil && len(a.overlays) > 0 {
		noticeWin = a.overlays[0].win
	}
	if a.session.SampleColorToPaletteEx(func(col color.NRGBA, added bool) {
		if !added {
			a.paletteBarNotice.Set(locales.InPalette(beautify.FormatColor(col, a.session.ColorFormat())), noticeWin, &a.paletteNoticeText)
		} else {
			a.paletteBarNotice.Set("", noticeWin, &a.paletteNoticeText)
		}
		a.invalidateAll()
	}) {
		a.invalidateAll()
	}
}

var annotToolShortcuts = [...]struct {
	key  ui.Key
	tool annotate.Tool
}{
	{ui.Key1, annotate.ToolRect},
	{ui.Key2, annotate.ToolEllipse},
	{ui.Key3, annotate.ToolArrow},
	{ui.Key4, annotate.ToolPen},
	{ui.Key5, annotate.ToolStep},
	{ui.Key6, annotate.ToolMosaic},
	{ui.Key7, annotate.ToolText},
	{ui.Key8, annotate.ToolSpotlight},
	{ui.Key9, annotate.ToolErase},
	{ui.Key0, annotate.ToolLoupe},
}

func (a *app) bindSelectionKeys(o *overlay) {
	type shortcut struct {
		mods ui.Modifiers
		key  ui.Key
	}
	bind := func(key shortcut) {
		ui.Shortcut(key.mods, key.key, func() { a.handleSelectionKey(key.mods, key.key) })
	}
	for _, key := range []shortcut{
		{0, ui.KeyEscape}, {ui.Cmd, ui.KeyQ}, {ui.Cmd, ui.KeyW}, {0, ui.KeySpace}, {0, ui.KeyEnter},
		{ui.Cmd, ui.KeyC}, {ui.Cmd, ui.KeyZ}, {ui.Cmd | ui.Shift, ui.KeyZ}, {0, ui.KeyT}, {ui.Cmd, ui.KeyT},
		{ui.Cmd | ui.Shift, ui.KeyS}, {ui.Cmd, ui.KeyS}, {0, ui.KeyO}, {0, ui.KeyW}, {0, ui.KeyB},
		{0, ui.KeyR}, {0, ui.KeyL}, {0, ui.KeyX}, {0, ui.KeyK}, {0, ui.KeyP}, {ui.Shift, ui.KeyP},
		{0, ui.KeyC}, {ui.Shift, ui.KeyC}, {0, ui.KeyBackspace}, {0, ui.KeyDelete},
	} {
		bind(key)
	}
	for _, tool := range annotToolShortcuts {
		bind(shortcut{0, tool.key})
	}
	for _, key := range selectionNudges {
		bind(shortcut{key.mods, key.key})
	}
	ui.Show(func() bool { _ = o.changed.Get(); return !a.session.HasStartupFrame() }, func() {
		bind(shortcut{0, ui.KeyTab})
	})
}

type nudgeKey struct {
	mods   ui.Modifiers
	key    ui.Key
	dx, dy int
	resize bool
}

var selectionNudges = [...]nudgeKey{
	{0, ui.KeyLeft, -1, 0, false},
	{0, ui.KeyRight, 1, 0, false},
	{0, ui.KeyUp, 0, -1, false},
	{0, ui.KeyDown, 0, 1, false},
	{ui.Shift, ui.KeyLeft, -10, 0, false},
	{ui.Shift, ui.KeyRight, 10, 0, false},
	{ui.Shift, ui.KeyUp, 0, -10, false},
	{ui.Shift, ui.KeyDown, 0, 10, false},
	{ui.Alt, ui.KeyLeft, -1, 0, true},
	{ui.Alt, ui.KeyRight, 1, 0, true},
	{ui.Alt, ui.KeyUp, 0, -1, true},
	{ui.Alt, ui.KeyDown, 0, 1, true},
	{ui.Shift | ui.Alt, ui.KeyLeft, -10, 0, true},
	{ui.Shift | ui.Alt, ui.KeyRight, 10, 0, true},
	{ui.Shift | ui.Alt, ui.KeyUp, 0, -10, true},
	{ui.Shift | ui.Alt, ui.KeyDown, 0, 10, true},
}

func (a *app) handleSelectionKey(mods ui.Modifiers, key ui.Key) {
	pressed := func(wantMods ui.Modifiers, wantKey ui.Key) bool { return mods == wantMods && key == wantKey }
	esc := pressed(0, ui.KeyEscape)
	if a.textEditing {
		if esc {
			a.editOverlay(nil)
			a.textEditIdx = -1
			a.textEditBuf = ""
			a.invalidateAll()
		}
		return
	}
	cmdQ := pressed(ui.Cmd, ui.KeyQ)
	cmdW := pressed(ui.Cmd, ui.KeyW)
	space := pressed(0, ui.KeySpace)
	enter := pressed(0, ui.KeyEnter)
	cmdC := pressed(ui.Cmd, ui.KeyC)
	cmdZ := pressed(ui.Cmd, ui.KeyZ)
	cmdShiftZ := pressed(ui.Cmd|ui.Shift, ui.KeyZ)
	keyT := pressed(0, ui.KeyT)
	cmdT := pressed(ui.Cmd, ui.KeyT)
	cmdShiftS := pressed(ui.Cmd|ui.Shift, ui.KeyS)
	cmdS := pressed(ui.Cmd, ui.KeyS)
	keyO := pressed(0, ui.KeyO)
	keyW := pressed(0, ui.KeyW)
	keyB := pressed(0, ui.KeyB)
	keyR := pressed(0, ui.KeyR)
	keyL := pressed(0, ui.KeyL)
	keyX := pressed(0, ui.KeyX)
	keyK := pressed(0, ui.KeyK)
	keyP := pressed(0, ui.KeyP)
	shiftP := pressed(ui.Shift, ui.KeyP)
	// 有画面来源控件时，Tab 用于焦点导航。
	tabKey := !a.session.HasStartupFrame() && pressed(0, ui.KeyTab)
	keyC := pressed(0, ui.KeyC)
	shiftC := pressed(ui.Shift, ui.KeyC)
	delKey := pressed(0, ui.KeyBackspace) || pressed(0, ui.KeyDelete)

	var pickedTool annotate.Tool = -1
	for _, tool := range annotToolShortcuts {
		if pressed(0, tool.key) {
			pickedTool = tool.tool
			break
		}
	}
	var firedNudge *nudgeKey
	for _, nudge := range selectionNudges {
		if pressed(nudge.mods, nudge.key) {
			firedNudge = &nudge
			break
		}
	}

	switch {
	case cmdQ:
		a.deferUI(func() { mygo.App.Quit() })
		return
	case esc || cmdW:
		a.deferUI(a.session.Cancel)
		return
	case cmdShiftZ:
		if a.session.Annotations().Redo() {
			a.invalidateAll()
		}
		return
	case cmdZ:
		if a.session.Annotations().Undo() {
			a.invalidateAll()
		}
		return
	case delKey:
		if a.session.Annotations().DeleteSelected() || a.session.PopPickedColor() {
			a.invalidateAll()
		}
		return
	case pickedTool >= 0 && a.session.Phase() == session.PhaseAdjusting:
		ac := a.session.Annotations()
		ac.ClearSelection()
		if ac.Tool == pickedTool {
			ac.Tool = annotate.ToolNone
		} else {
			ac.Tool = pickedTool
		}
		a.invalidateAll()
		return
	case keyX && a.session.Phase() == session.PhaseAdjusting:
		a.autoRedactSelection()
		return
	case keyK:
		a.commitOrCloseTextEdit()
		a.deferUI(a.session.Cutout)
		return
	case tabKey:
		if a.session.IsLive() && a.session.Phase() == session.PhaseSelecting {
			a.deferUI(func() { a.session.SwitchLiveToFrozenForColor() })
			return
		}
		a.session.CycleColorFormat()
		a.invalidateAll()
		return
	case shiftP:
		if len(a.session.PickedColors()) > 0 {
			a.deferUI(func() { a.session.PinPickedPalette() })
			return
		}
		return
	case keyP:
		a.sampleColorToPaletteWithFeedback()
		return
	case keyL && a.session.Phase() == session.PhaseAdjusting:
		if sel, locked, ok := a.session.ActiveRect(); ok && locked {
			a.deferUI(func() { a.startScrollCapture(sel) })
			return
		}
		return
	case space:
		if a.session.ToggleWindowSnap() {
			a.invalidateAll()
		}
		return
	case enter || cmdC:
		a.deferUI(a.session.Copy)
		return
	case keyT || cmdT:
		a.deferUI(a.session.Pin)
		return
	case cmdShiftS:
		a.deferUI(a.session.SaveAs)
		return
	case cmdS:
		a.deferUI(a.session.Save)
		return
	case keyO:
		a.deferUI(a.session.OCR)
		return
	case keyW:
		if a.session.ToggleWindowOnly() {
			a.invalidateAll()
		}
		return
	case keyB:
		a.commitOrCloseTextEdit()
		a.deferUI(a.session.Template)
		return
	case keyR:
		if sel, locked, ok := a.session.ActiveRect(); a.session.Phase() == session.PhaseAdjusting && ok && locked {
			a.deferUI(func() { a.startRecording(sel) })
			return
		}
		if a.session.IsLive() && a.session.Phase() == session.PhaseSelecting {
			a.deferUI(func() { a.session.SwitchLiveToFrozenForMeasure() })
			return
		}
		if a.session.ToggleMeasure() {
			a.invalidateAll()
		}
		return
	case keyC:
		a.deferUI(func() { a.session.CopyColor(false) })
		return
	case shiftC:
		a.deferUI(func() { a.session.CopyColor(true) })
		return
	case firedNudge != nil:
		if a.session.Nudge(firedNudge.dx, firedNudge.dy, firedNudge.resize) {
			a.invalidateAll()
		}
	}
	return
}

func cursorForHandle(h session.Handle) s.CursorShape {
	switch h {
	case session.HandleMove:
		return s.CursorMove
	case session.HandleNW, session.HandleSE:
		return s.CursorResizeNWSE
	case session.HandleNE, session.HandleSW:
		return s.CursorResizeNESW
	case session.HandleN, session.HandleS:
		return s.CursorResizeNS
	case session.HandleE, session.HandleW:
		return s.CursorResizeEW
	default:
		return s.CursorCrosshair
	}
}
