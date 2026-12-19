package cliplog

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrivateAndSensitive(t *testing.T) {
	for _, v := range []string{" 123456 ", "验证码为 123456", "Bearer abc123", "https://a?token=abcd", "-----BEGIN PRIVATE KEY-----", "ghp_abcdefghijklmnop", "API_KEY=abc", "password: abc"} {
		if !Sensitive(v) {
			t.Errorf("missed %q", v)
		}
	}
	if Sensitive("select * from order_items") || !PrivateType("org.nspasteboard.ConcealedType") || !PrivateType("org.nspasteboard.TransientType") || !Excluded("Safari", "com.apple.Safari", "Chrome, com.apple.safari") || !Excluded("1Password", "", "") || Excluded("Safari", "", "Chrome") {
		t.Fatal("privacy filtering")
	}
}

func TestLifecycle(t *testing.T) {
	base := t.TempDir()
	open := func() *Store {
		s, err := Open(base, 7)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	now := time.Now()
	active := func() bool { return true }
	add := func(v Sample) Entry {
		t.Helper()
		ok, err := s.Add(v, now, active)
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		return s.List()[0]
	}
	if ok, err := s.Add(Sample{Text: "ignored"}, now, func() bool { return false }); ok || err != nil {
		t.Fatal("late write")
	}
	for _, v := range []Sample{{Text: "123456"}, {Text: "https://name:pass@site"}, {Text: strings.Repeat("t", MaxText+1)}, {Image: []byte("not PNG")}} {
		if ok, err := s.Add(v, now, active); ok || err != nil {
			t.Fatal("invalid accepted")
		}
	}
	link := add(Sample{Text: "https://example.org"})
	if link.Type != "url" || s.Edit(link.ID, false) != nil {
		t.Fatal("favorite URL")
	}
	now = now.Add(time.Minute)
	if !add(Sample{Text: link.Text, App: "Safari"}).Favorite || len(s.List()) != 1 {
		t.Fatal("dedup lost favorite")
	}
	file := filepath.Join(base, "original")
	if err := os.WriteFile(file, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	add(Sample{Files: []string{file}})
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	img := add(Sample{Image: buf.Bytes()})
	s = open()
	if len(s.List()) != 3 || s.Edit(img.ID, true) != nil {
		t.Fatal("reload/delete")
	}
	if _, err := os.Stat(img.Path); !os.IsNotExist(err) {
		t.Fatal("image not removed")
	}
	if err := s.Prune(7, now.AddDate(0, 0, 8)); err != nil || len(s.List()) != 1 || s.List()[0].App != "Safari" {
		t.Fatal("retention")
	}
	add(Sample{Image: buf.Bytes()})
	if err := s.Clear(); err != nil || len(open().List()) > 0 {
		t.Fatal("clear")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("removed original")
	}
	if _, err := os.Stat(img.Path); !os.IsNotExist(err) {
		t.Fatal("orphan image")
	}
}

func TestFavoriteCapacity(t *testing.T) {
	s, err := Open(t.TempDir(), 7)
	if err != nil {
		t.Fatal(err)
	}
	s.entries = []Entry{{ID: "a", Size: maxTextTotal, Favorite: true}}
	if _, err = s.Add(Sample{Text: "new"}, time.Now(), func() bool { return true }); !errors.Is(err, ErrFull) || !s.List()[0].Favorite {
		t.Fatal("favorite evicted")
	}
}
