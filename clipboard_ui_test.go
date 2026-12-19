package main

import (
	"os"
	"testing"
	"time"

	"github.com/Lumiaqian/mygo-ui-sdk/uitest"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/cliplog"
	"snipgo/internal/config"
	"snipgo/locales"
)

func TestClipboardTimeline(t *testing.T) {
	a := &app{cfg: config.Default(t.TempDir())}
	var err error
	a.clips.store, err = cliplog.Open(t.TempDir(), 7)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"SELECT id FROM tasks", "https://example.org/notes"} {
		if ok, err := a.clips.store.Add(cliplog.Sample{Text: text, App: "Safari"}, time.Now(), func() bool { return true }); !ok || err != nil {
			t.Fatal(err)
		}
	}
	hw := &historyWindow{}
	a.histWin = hw

	tt := ui.NewTester(func() { a.paintHistoryView(hw) }, historyWinW, historyWinH)
	tt.Frame()
	tt.Frame()
	if err := tt.Click(locales.ClipTitle()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	opts := uitest.AuditOptions{RequireFocusable: true, RequiredLabels: []string{locales.ClipStart(), locales.ClipSearch(), locales.ClipClear(), locales.ClipScreens()}}
	uitest.AssertAgentReady(t, tt, opts)
	uitest.AssertThemeParity(t, tt, opts)
	uitest.AssertDirectionParity(t, tt, opts)
	if err := uitest.SaveThemeSnapshots(tt, os.Getenv("SNIPGO_PREVIEW_DIR"), "clipboard", false); err != nil {
		t.Fatal(err)
	}
	tt.Type("SELECT")
	tt.Frame()
	if _, ok := tt.AccessNamed(locales.ClipPreview() + " 2"); ok {
		t.Fatal("search did not filter")
	}
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click(locales.ClipStar() + " 1")
	if !a.clips.store.List()[1].Favorite {
		t.Fatal("favorite applied to wrong result")
	}
	click(locales.ClipClear())
	click(locales.Cancel())
	if len(a.clips.store.List()) != 2 {
		t.Fatal("cancel cleared history")
	}
	click(locales.ClipClear())
	click(locales.ClipDelete())
	if len(a.clips.store.List()) != 0 {
		t.Fatal("clear should include favorites")
	}
}
