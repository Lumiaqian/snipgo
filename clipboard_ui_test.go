package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Lumiaqian/mygo-ui-sdk/uitest"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/cliplog"
	"snipgo/internal/config"
	"snipgo/internal/session"
	"snipgo/internal/store"
	"snipgo/locales"
)

func newClipApp(t *testing.T, samples ...cliplog.Sample) *app {
	t.Helper()
	dir := t.TempDir()
	clips, err := cliplog.Open(dir, 7)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: config.Default(dir), session: &session.Session{}, histWin: &historyWindow{}}
	a.clips.store = clips
	for i, sample := range samples {
		if ok, err := clips.Add(sample, time.Now().Add(time.Duration(i-len(samples))*time.Minute), func() bool { return true }); !ok || err != nil {
			t.Fatalf("add fixture %d: ok=%t err=%v", i, ok, err)
		}
	}
	return a
}

func clickHistory(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func TestClipboardTimeline(t *testing.T) {
	a := newClipApp(t, cliplog.Sample{Text: "SELECT id FROM tasks", App: "DataGrip"}, cliplog.Sample{Text: "https://example.org/notes", App: "Safari"})
	hw := a.histWin
	var err error
	a.history, err = store.Open(t.TempDir(), 20)
	if err != nil {
		t.Fatal(err)
	}
	shot, err := a.history.Add(testHistoryPNG(36, 24), 36, 24, 1)
	if err != nil {
		t.Fatal(err)
	}
	hw.page.Set(historyClipboard)
	a.reloadHistoryWindow()
	if len(hw.entries) != 0 {
		t.Fatal("opening clipboard scheduled unrelated screenshot thumbnails")
	}
	hw.page.Set(historyScreenshots)
	hw.thumbs = map[string]*ui.Bitmap{shot.ID: ui.NewBitmap(makeTestSampleImage(36, 24))}
	a.reloadHistoryWindow()
	tt := ui.NewTester(func() { a.paintHistoryView(hw) }, browserWinW, browserWinH)
	tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 76})
	tt.Advance(time.Second)
	clickHistory(t, tt, locales.ClipTitle())
	if _, ok := tt.AccessNamed(locales.ClipCount(2)); !ok || a.cfg.RecordClipboard || a.cfg.AllowAgentClipboard {
		t.Fatal("paused clipboard should show only its own saved items without changing consent")
	}
	tt.Key(ui.Cmd, ui.Key3)
	tt.Frame()
	if _, ok := tt.AccessNamed(locales.ClipCount(3)); !ok {
		t.Fatal("timeline did not include screenshot")
	}
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	opts := uitest.AuditOptions{RequireFocusable: true, RequiredLabels: []string{locales.ClipResume(), locales.ClipSearch(), locales.ClipClear(), locales.ClipScreens(), locales.ClipTitle(), locales.ClipTimeline(), locales.ClipList(), locales.Copy(), locales.ClipPaste()}}
	uitest.AssertAgentReady(t, tt, opts)
	uitest.AssertThemeParity(t, tt, opts)
	uitest.AssertDirectionParity(t, tt, opts)
	if err := uitest.SaveThemeSnapshots(tt, os.Getenv("SNIPGO_PREVIEW_DIR"), "clipboard", false); err != nil {
		t.Fatal(err)
	}
	tt.Type("SELECT")
	tt.Frame()
	if _, ok := tt.AccessNamed(locales.ClipCount(1)); !ok {
		t.Fatal("search did not filter")
	}
	clickHistory(t, tt, locales.ClipStar())
	if !a.clips.store.List()[1].Favorite {
		t.Fatal("favorite applied to wrong result")
	}
	clickHistory(t, tt, locales.ClipClear())
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if _, ok := tt.AccessNamed(locales.ClipConfirmDelete()); ok || len(a.clips.store.List()) != 2 {
		t.Fatal("Enter must cancel the destructive action")
	}
	clickHistory(t, tt, locales.ClipClear())
	clickHistory(t, tt, locales.Cancel())
	if len(a.clips.store.List()) != 2 {
		t.Fatal("cancel cleared history")
	}
	clickHistory(t, tt, locales.ClipClear())
	clickHistory(t, tt, locales.ClipConfirmDelete())
	if len(a.clips.store.List()) != 0 {
		t.Fatal("clear should include favorites")
	}
	if a.history.Count() != 1 {
		t.Fatal("clearing clipboard deleted screenshot")
	}
	if _, err := os.Stat(shot.FilePath); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if _, ok := tt.AccessNamed(locales.HistoryEntry(1)); !ok {
		t.Fatal("screenshot view no longer available")
	}
	if ok, err := a.clips.store.Add(cliplog.Sample{Text: "Keep this copy"}, time.Now(), func() bool { return true }); !ok || err != nil {
		t.Fatal(err)
	}
	clickHistory(t, tt, locales.ClearAll())
	if _, ok := tt.AccessNamed(locales.ClearScreenshotsTitle()); !ok {
		t.Fatal("missing screenshot-specific confirmation")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.history.Count() != 1 {
		t.Fatal("Escape cleared saved screenshots")
	}
	clickHistory(t, tt, locales.ClearAll())
	clickHistory(t, tt, locales.ClearAll())
	if a.history.Count() != 0 || len(a.clips.store.List()) != 1 {
		t.Fatal("clearing screenshot history must leave clipboard items intact")
	}
}

func TestClipboardDiscovery(t *testing.T) {
	set := useTestLocale(t, "zh-Hans")
	a := newClipApp(t)
	for _, lang := range []string{"zh-Hans", "en"} {
		set(lang)
		for _, on := range []bool{false, true} {
			a.cfg.RecordClipboard = on
			history := locales.RecentHistory()
			if on {
				history = locales.ClipCombinedHistory()
			}
			want := map[string]string{locales.ClipHistory(): "", locales.PinFromClipboard(): a.cfg.PinShortcut, history: a.cfg.HistoryShortcut}
			for _, item := range a.trayMenuItems() {
				if shortcut, ok := want[item.Label]; ok && item.Click != nil && !item.Disabled && item.Accelerator == shortcut {
					delete(want, item.Label)
				}
			}
			if len(want) > 0 {
				t.Errorf("missing tray items with recording=%t: %v", on, want)
			}
		}
	}
}

func TestClipboardSelectionAcrossRefresh(t *testing.T) {
	var samples []cliplog.Sample
	for i := 1; i <= 25; i++ {
		samples = append(samples, cliplog.Sample{Text: fmt.Sprintf("Note %02d\nFull preview", i), App: "Notes"})
	}
	a := newClipApp(t, samples...)
	hw := a.histWin
	hw.page.Set(historyClipboard)
	tt := ui.NewTester(func() { a.paintHistoryView(hw) }, browserWinW, browserWinH)
	tt.Frame()
	key := func(mods ui.Modifiers, key ui.Key) { tt.Key(mods, key); tt.Frame() }
	checkPreview := func(want string) {
		t.Helper()
		if _, ok := tt.AccessNamed(want); !ok {
			t.Fatalf("expected preview of %q, visible %v", want, uitest.Snapshot(tt))
		}
	}
	checkPreview(samples[24].Text)
	key(0, ui.KeyDown)
	key(0, ui.KeyDown)
	checkPreview(samples[23].Text)
	if ok, err := a.clips.store.Add(cliplog.Sample{Text: "A newer note", App: "Safari"}, time.Now(), func() bool { return true }); err != nil || !ok {
		t.Fatal(err)
	}
	a.refreshClips()
	tt.Frame()
	checkPreview(samples[23].Text)
	clickHistory(t, tt, locales.ClipDelete())
	checkPreview(samples[22].Text)
	if err := tt.Focus(locales.ClipList()); err != nil {
		t.Fatal(err)
	}
	key(0, ui.KeyEnd)
	checkPreview(samples[0].Text)
	key(ui.Cmd, ui.KeyF)
	tt.Type("missing record")
	tt.Frame()
	if _, ok := tt.AccessNamed(locales.ClipEmpty()); !ok {
		t.Fatal("missing no-match explanation")
	}
	clickHistory(t, tt, locales.ClipReset())
	checkPreview("A newer note")
}

func TestClipboardSourceAndType(t *testing.T) {
	a := newClipApp(t, cliplog.Sample{Files: []string{"/tmp/Design A.pdf", "/tmp/Design B.pdf"}, App: "Finder"}, cliplog.Sample{Text: "https://example.org/notes", App: "Safari"})
	hw := a.histWin
	hw.page.Set(historyClipboard)
	tt := ui.NewTester(func() { a.paintHistoryView(hw) }, 540, 320)
	tt.Frame()
	clickHistory(t, tt, locales.ClipSource())
	tt.Type("find")
	tt.Frame()
	if heading, ok := tt.AccessNamed(locales.ClipFiles()); !ok || !strings.Contains(heading.Description, "Finder") {
		t.Fatal("selected source should be available with the preview heading")
	}
	if _, ok := tt.AccessNamed("/tmp/Design A.pdf\n/tmp/Design B.pdf"); !ok {
		t.Fatal("file path preview missing")
	}
	clickHistory(t, tt, locales.ClipAll())
	if _, ok := tt.AccessByRole(ui.RoleOption, locales.ClipScreens()); ok {
		t.Fatal("screenshot in clipboard-only filters")
	}
	clickHistory(t, tt, locales.ClipLink())
	if _, ok := tt.AccessNamed(locales.ClipEmpty()); !ok {
		t.Fatal("type and source should combine")
	}
	clickHistory(t, tt, locales.ClipReset())
	if _, ok := tt.AccessNamed(locales.ClipCount(2)); !ok {
		t.Fatal("filters did not reset")
	}
}

func TestClipboardMissingImage(t *testing.T) {
	a := newClipApp(t, cliplog.Sample{Image: testHistoryPNG(20, 10), App: "Preview"})
	if err := os.Remove(a.clips.store.List()[0].Path); err != nil {
		t.Fatal(err)
	}
	hw := a.histWin
	hw.page.Set(historyClipboard)
	tt := ui.NewTester(func() { a.paintHistoryView(hw) }, browserWinW, browserWinH)
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		tt.Frame()
		if _, ok := tt.AccessNamed(locales.ClipUnavailable()); ok {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("missing image left a blank preview")
}

func TestClipboardPreviewScrollsClearOfActions(t *testing.T) {
	body := strings.Repeat("Content to scroll\n", 32) + "End of note"
	a := newClipApp(t, cliplog.Sample{Text: body, App: "Notes"})
	a.histWin.page.Set(historyClipboard)
	tt := ui.NewTester(func() { a.paintHistoryView(a.histWin) }, browserWinW, browserWinH)
	tt.Advance(time.Second)

	checkEnd := func() {
		t.Helper()
		before, ok := tt.AccessNamed(body)
		if !ok || before.Bounds.H >= before.UnclippedBounds.H {
			t.Fatal("long preview is missing or not scrollable")
		}
		tt.Scroll(before.Bounds.Center(), 0, before.UnclippedBounds.H)
		tt.Advance(time.Second)
		after, ok := tt.AccessNamed(body)
		if !ok || after.Offscreen {
			t.Fatal("lost preview while scrolling")
		}
		end := after.UnclippedBounds.Y + after.UnclippedBounds.H
		if end > after.Bounds.Y+after.Bounds.H+1 {
			t.Fatal("last line is unreachable")
		}
		for _, label := range []string{locales.Copy(), locales.ClipPaste()} {
			action, found := tt.AccessNamed(label)
			if !found || action.Offscreen || action.Bounds.Y < end {
				t.Fatalf("action %q missing or covering the last line", label)
			}
		}
	}
	checkEnd()
	tt.SetPreferences(ui.Preferences{TextScale: 1.5, ReduceTransparency: true, HighContrast: true})
	tt.Resize(540, 480)
	tt.Advance(time.Second)
	checkEnd()
}

func TestClipboardListDivider(t *testing.T) {
	a := newClipApp(t, cliplog.Sample{Text: "Title\nPreview", App: "Notes"})
	hw := a.histWin
	hw.page.Set(historyClipboard)
	tt := ui.NewTester(func() { a.paintHistoryView(hw) }, browserWinW, browserWinH)
	tt.Advance(time.Second)
	divider := func() ui.Point {
		t.Helper()
		info, ok := tt.AccessByRole(ui.RoleSplitter, locales.ClipDivider())
		if !ok || !info.Focusable || info.Offscreen {
			t.Fatal("history divider is not available to keyboard users")
		}
		return info.Bounds.Center()
	}
	start := divider()
	end := ui.Point{X: start.X + 70, Y: start.Y}
	tt.Press(start, 0)
	tt.MoveTo(end)
	tt.Release(end)
	dragged := divider()
	if dragged.X < start.X+60 {
		t.Fatal("drag did not expand the history list")
	}
	tt.Key(0, ui.KeyLeft)
	next := divider()
	if next.X >= dragged.X {
		t.Fatal("keyboard adjustment did not expand the preview")
	}
	tt.ClickCount(next, 2)
	if got := divider().X; got != start.X {
		t.Fatalf("double-click left divider at %v, want %v", got, start.X)
	}
	if _, ok := tt.AccessNamed("Title\nPreview"); !ok {
		t.Fatal("lost selected content while resizing")
	}
}

func TestHistoryTabKeys(t *testing.T) {
	a := newClipApp(t)
	hw := a.histWin
	tt := ui.NewTester(func() { a.paintHistoryView(hw) }, browserWinW, browserWinH)
	tt.Advance(time.Second)
	if err := tt.Focus(locales.ClipScreens()); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{locales.ClipTitle(), locales.ClipTimeline()} {
		tt.Key(0, ui.KeyRight)
		tt.Advance(time.Second)
		if !tt.Checked(label) || !tt.Focused(label) {
			t.Fatalf("keyboard navigation lost focus or selection for %q", label)
		}
	}
}

func TestClipboardFirstUse(t *testing.T) {
	a := newClipApp(t)
	a.clips.store = nil
	hw := a.histWin
	hw.page.Set(historyClipboard)
	tt := ui.NewTester(func() { a.paintHistoryView(hw) }, browserWinW, browserWinH)
	tt.Frame()
	for _, label := range []string{locales.ClipNoHistory(), locales.ClipDisabled(), locales.ClipOff(), locales.ClipStart()} {
		if _, ok := tt.AccessNamed(label); !ok {
			t.Errorf("missing first-use guidance %q", label)
		}
	}
	if a.cfg.RecordClipboard || a.cfg.AllowAgentClipboard || a.clips.store != nil {
		t.Fatal("viewing the empty page changed consent or initialized the clipboard store")
	}
	clickHistory(t, tt, locales.ClipStart())
	if _, ok := tt.AccessNamed(locales.ClipWait()); !ok || !a.cfg.RecordClipboard || a.cfg.AllowAgentClipboard {
		t.Fatal("recording should wait for a new copy and leave agent access off")
	}
}

func TestClipboardDateAndFavorites(t *testing.T) {
	a := newClipApp(t)
	now := time.Now()
	for _, entry := range []struct {
		text string
		days int
	}{{"Saved favorite", -8}, {"Today", 0}} {
		if ok, err := a.clips.store.Add(cliplog.Sample{Text: entry.text}, now.AddDate(0, 0, entry.days), func() bool { return true }); !ok || err != nil {
			t.Fatal(err)
		}
	}
	if err := a.clips.store.Edit(a.clips.store.List()[1].ID, false); err != nil {
		t.Fatal(err)
	}
	hw := a.histWin
	hw.page.Set(historyClipboard)
	tt := ui.NewTester(func() { a.paintHistoryView(hw) }, browserWinW, browserWinH)
	tt.Frame()
	clickHistory(t, tt, locales.ClipAll())
	clickHistory(t, tt, locales.ClipFavorites())
	if _, ok := tt.AccessNamed("Saved favorite"); !ok {
		t.Fatal("missing saved favorite")
	}
	clickHistory(t, tt, locales.ClipAllDates())
	clickHistory(t, tt, locales.ClipDays(7))
	if _, ok := tt.AccessNamed(locales.ClipEmpty()); !ok {
		t.Fatal("older favorite should not match recent copies")
	}
	clickHistory(t, tt, locales.ClipReset())
	if _, ok := tt.AccessNamed(locales.ClipCount(2)); !ok {
		t.Fatal("reset should include both saved copies")
	}
}

func TestClipboardQuickSearch(t *testing.T) {
	a := newClipApp(t,
		cliplog.Sample{Text: "Shipping plan", App: "Notes"},
		cliplog.Sample{Text: "https://example.org", App: "Safari"},
		cliplog.Sample{Text: "Meeting room", App: "Calendar"},
		cliplog.Sample{Text: "Draft", App: "Notes"},
	)
	hw := a.histWin
	hw.page.Set(historyClipboard)
	tt := ui.NewTesterWith(func() { a.paintHistoryView(hw) }, 540, 320, ui.TesterOptions{Preferences: ui.Preferences{TextScale: 1.5}})
	tt.Advance(time.Second)
	if search, ok := tt.AccessNamed(locales.ClipSearch()); !ok || !search.Search || !search.Focused {
		t.Fatal("clipboard should open ready for search")
	}
	tt.Type("Meeting")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("plan")
	tt.Frame()
	if _, ok := tt.AccessNamed("Shipping plan"); !ok {
		t.Fatal("Cmd+F should allow replacing an existing query")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if _, ok := tt.AccessNamed(locales.ClipCount(4)); !ok || a.histWin != hw {
		t.Fatal("Escape should first clear a search, keeping the browser open")
	}
	clickHistory(t, tt, locales.ClipSource())
	clickHistory(t, tt, "Notes")
	if _, ok := tt.AccessNamed(locales.ClipCount(2)); !ok {
		t.Fatal("selecting a suggested source should show only its copies")
	}
	preview, ok := tt.AccessNamed("Draft")
	if !ok {
		t.Fatal("expected selected preview")
	}
	hw.setStatusBadge(locales.CopiedToClipboard())
	tt.Frame()
	if status, ok := tt.AccessByRole(ui.RoleStatus, locales.CopiedToClipboard()); !ok || status.Offscreen {
		t.Fatal("missing copy feedback")
	}
	if after, ok := tt.AccessNamed("Draft"); !ok || after.Bounds != preview.Bounds {
		t.Fatal("copy feedback shifted the preview")
	}
	clickHistory(t, tt, locales.ClipReset())
	if _, ok := tt.AccessNamed(locales.ClipCount(4)); !ok || !tt.Focused(locales.ClipSearch()) {
		t.Fatal("reset should clear the source and return focus to search")
	}
}
