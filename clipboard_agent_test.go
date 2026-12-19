//go:build darwin

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"snipgo/internal/agentipc"
	"snipgo/internal/cli"
	"snipgo/internal/cliplog"
	"snipgo/internal/config"
	"snipgo/internal/store"
)

func TestClipboardAgent(t *testing.T) {
	// Keep the Unix socket below macOS's path length limit.
	home, err := os.MkdirTemp("/tmp", "clip-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	t.Setenv("HOME", home)
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: config.Default(home), userDataDir: filepath.Join(dir, "SnipGo")}
	a.clips.store, err = cliplog.Open(a.userDataDir, 7)
	if err != nil {
		t.Fatal(err)
	}
	a.history, err = store.Open(a.userDataDir, 20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.history.Add(testHistoryPNG(4, 4), 4, 4, 1); err != nil {
		t.Fatal(err)
	}
	add := func(s string, when time.Time) {
		t.Helper()
		if ok, err := a.clips.store.Add(cliplog.Sample{Text: s, App: "Safari"}, when, func() bool { return true }); !ok || err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	add("SELECT notes", now.AddDate(0, 0, -2))
	add("https://example.org", now.Add(time.Second))
	srv, err := agentipc.Listen(filepath.Join(dir, "app.snipgo"), func(_ context.Context, r agentipc.Request) agentipc.Response {
		var p agentParams
		if err := json.Unmarshal(r.Params, &p); err != nil {
			t.Error(err)
		}
		return a.agentUIRequest(r.Method, p)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	run := func(exit int, args ...string) []cliplog.Entry {
		t.Helper()
		if err := config.Save(a.userDataDir, a.cfg); err != nil {
			t.Fatal(err)
		}
		var out, diag bytes.Buffer
		code := cli.Run(context.Background(), append(args, "--json"), "test", nil, &out, &diag)
		var body struct {
			Data struct{ Entries []cliplog.Entry }
		}
		if code != exit || json.Unmarshal(out.Bytes(), &body) != nil {
			t.Fatalf("%v: exit %d, %s", args, code, out.String())
		}
		return body.Data.Entries
	}
	if a.cfg.RecordClipboard || a.cfg.AllowAgentClipboard || a.cfg.ClipboardDays != 7 {
		t.Fatal("unexpected clipboard defaults")
	}
	run(3, "timeline")
	a.cfg.AllowAgentIPC = true
	run(3, "clipboard", "list")
	if r := a.agentUIRequest("timeline", agentParams{}); r.ErrorCode != "PERMISSION_DENIED" {
		t.Fatal("bypassed host consent")
	}
	if got := run(0, "history"); len(got) != 1 || got[0].Text != "" {
		t.Fatal("old history leaked clipboard")
	}
	a.cfg.AllowAgentClipboard = true
	if got := run(0, "timeline", "--since", "7d"); len(got) != 3 || got[0].Type != "url" || got[1].Type != "screenshot" || got[2].Type != "text" {
		t.Fatal(got)
	}
	if got := run(0, "clipboard", "list", "--since", "today", "--app", "safari", "--type", "url"); len(got) != 1 || got[0].Type != "url" {
		t.Fatal(got)
	}
	if got := run(0, "clipboard", "search", "select", "--limit", "1"); len(got) != 1 || got[0].Type != "text" {
		t.Fatal(got)
	}
	if got := run(0, "clipboard", "list", "--app", "Chrome"); len(got) != 0 {
		t.Fatal(got)
	}
	for _, args := range [][]string{{"timeline", "--limit", "101"}, {"clipboard", "search", ""}, {"clipboard", "list", "--since", "yesterday"}, {"clipboard", "list", "--type", "screenshot"}} {
		run(2, args...)
	}
	a.cfg.AllowAgentClipboard = false
	if r := a.agentUIRequest("clipboard", agentParams{}); r.OK || r.Data != nil {
		t.Fatal("revocation failed")
	}
}
