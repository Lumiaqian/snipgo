package capturediag

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func awaitRows(t *testing.T, path, last string) []byte {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		b, _ := os.ReadFile(path)
		if strings.Contains(string(b), last) {
			return b
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("did not record %s", last)
	return nil
}

func TestOptInAndAnonymousWindows(t *testing.T) {
	path := filepath.Join(t.TempDir(), Filename)
	var r Recorder
	r.SetEnabled(path, false)
	r.Begin().Record(Event{Step: "disabled"})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("disabled diagnostics created a file")
	}
	r.SetEnabled(path, true)
	t.Cleanup(func() { r.SetEnabled(path, false) })
	trace := r.Begin()
	rect := image.Rect(3, 5, 17, 29)
	trace.Windows("before", rect, []Window{{ID: 49991, Layer: 102, Visible: true, Own: true}, {ID: 49992, Layer: 3, Visible: true}})
	trace.Windows("after", rect, []Window{{ID: 49992, Layer: 3, Visible: true}})
	b := awaitRows(t, path, `"step":"after"`)
	if strings.Contains(string(b), "49991") || strings.Contains(string(b), "49992") {
		t.Fatal("native IDs were recorded")
	}
	var last Event
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		t.Fatal(err)
	}
	if len(last.Windows) != 2 || last.Windows[0].ID != 2 || last.Windows[1].ID != 1 || last.Windows[1].Visible {
		t.Fatalf("unexpected aliases or visibility: %+v", last.Windows)
	}
	r.SetEnabled(path, false)
	trace.Record(Event{Step: "after_disabled"})
	r.SetEnabled(path, true)
	trace.Record(Event{Step: "stale_trace"})
	r.Begin().Record(Event{Step: "new_trace"})
	text := string(awaitRows(t, path, "new_trace"))
	if strings.Contains(text, "after_disabled") || strings.Contains(text, "stale_trace") {
		t.Fatal("old trace wrote after diagnostics were turned off")
	}
}

func TestRotateBoundedLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), Filename)
	if err := os.WriteFile(path, make([]byte, maxBytes), 0600); err != nil {
		t.Fatal(err)
	}
	previous := path + ".1"
	if err := os.WriteFile(previous, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	row := []byte("a new record\n")
	appendRow(path, row)
	for name, want := range map[string]int64{path: int64(len(row)), previous: maxBytes} {
		info, err := os.Stat(name)
		if err != nil || info.Size() != want || info.Mode().Perm() != 0600 {
			t.Fatalf("bad log size or mode for %s: %v %v", name, info, err)
		}
	}
}
