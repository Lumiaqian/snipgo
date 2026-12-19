// Package cliplog stores opt-in clipboard history separately from screenshots.
package cliplog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	_ "golang.org/x/image/tiff"
)

const (
	MaxText       = 64 << 10
	MaxImage      = 8 << 20
	maxEntries    = 500
	maxTextTotal  = 2 << 20
	maxImageTotal = 64 << 20
)

var ErrFull = errors.New("clipboard favorites occupy all space")

type Entry struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	App       string    `json:"app"`
	CreatedAt time.Time `json:"created_at"`
	Text      string    `json:"text,omitempty"`
	Files     []string  `json:"files,omitempty"`
	Path      string    `json:"path,omitempty"`
	Favorite  bool      `json:"favorite"`
	Size      int       `json:"size"`
}

type Sample struct {
	App   string
	Text  string
	Files []string
	Image []byte
}

type Store struct {
	mu      sync.Mutex
	dir     string
	entries []Entry
}

func Open(base string, days int) (*Store, error) {
	dir := filepath.Join(base, "clipboard")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	data, err := os.ReadFile(s.index())
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err == nil {
		if err = json.Unmarshal(data, &s.entries); err != nil {
			return nil, err
		}
	}
	for i, e := range s.entries {
		if _, err := hex.DecodeString(e.ID); len(e.ID) != 64 || err != nil {
			return nil, errors.New("invalid clipboard ID")
		}
		// Never use a path from the index for file operations.
		s.entries[i].Path = ""
		if e.Type == "image" {
			s.entries[i].Path = s.imagePath(e.ID)
		}
	}
	if err := s.Prune(days, time.Now()); err != nil {
		return nil, err
	}
	if err := s.cleanImages(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) index() string { return filepath.Join(s.dir, "index.json") }

func (s *Store) imagePath(id string) string { return filepath.Join(s.dir, id+".png") }

func (s *Store) List() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.entries)
}

func atomicWrite(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".clip-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

// Reconcile after an interrupted image/index update. Original file references
// are never opened or removed.
func (s *Store) cleanImages() error {
	live := map[string]bool{}
	for _, e := range s.entries {
		if e.Type == "image" {
			live[e.ID+".png"] = true
		}
	}
	files, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, f := range files {
		name := f.Name()
		if !f.IsDir() && !live[name] && (strings.HasPrefix(name, ".clip-") || len(name) == 68 && strings.HasSuffix(name, ".png")) {
			if err := os.Remove(filepath.Join(s.dir, name)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) save(next []Entry) error {
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err = atomicWrite(s.index(), data); err != nil {
		return err
	}
	s.entries = next
	return s.cleanImages()
}

func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(nil)
}

func (s *Store) Edit(id string, remove bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.Clone(s.entries)
	for i, e := range next {
		if e.ID != id {
			continue
		}
		if remove {
			next = slices.Delete(next, i, i+1)
		} else {
			next[i].Favorite = !e.Favorite
		}
		return s.save(next)
	}
	return os.ErrNotExist
}

func (s *Store) Prune(days int, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := now.AddDate(0, 0, -days)
	next := slices.DeleteFunc(slices.Clone(s.entries), func(e Entry) bool {
		if !e.Favorite && !e.CreatedAt.After(cutoff) {
			return true
		}
		if e.Type == "image" {
			_, err := os.Stat(e.Path)
			return os.IsNotExist(err)
		}
		return false
	})
	if len(next) == len(s.entries) {
		return nil
	}
	return s.save(next)
}

func (v Sample) prepare(now time.Time) (Entry, []byte) {
	e := Entry{CreatedAt: now, App: v.App}
	var data []byte
	switch {
	case len(v.Files) > 0:
		e.Type = "file"
		e.Files = v.Files
		data, _ = json.Marshal(v.Files)
		if len(data) > MaxText || len(v.Files) > 128 {
			return Entry{}, nil
		}
	case len(v.Image) > 0:
		if len(v.Image) > MaxImage {
			return Entry{}, nil
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(v.Image))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 16384 || cfg.Height > 16384 || cfg.Width*cfg.Height > 16000000 {
			return Entry{}, nil
		}
		im, _, err := image.Decode(bytes.NewReader(v.Image))
		if err != nil {
			return Entry{}, nil
		}
		var buf bytes.Buffer
		if png.Encode(&buf, im) != nil || buf.Len() > MaxImage {
			return Entry{}, nil
		}
		e.Type = "image"
		data = buf.Bytes()
	default:
		if len(v.Text) > MaxText || !utf8.ValidString(v.Text) || Sensitive(v.Text) {
			return Entry{}, nil
		}
		text := strings.TrimSpace(v.Text)
		if text == "" {
			return Entry{}, nil
		}
		e.Type = "text"
		e.Text = v.Text
		if u, err := url.Parse(text); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
			if u.User != nil {
				return Entry{}, nil
			}
			e.Type = "url"
		}
		data = []byte(v.Text)
	}
	h := sha256.New()
	h.Write([]byte(e.Type))
	h.Write(data)
	e.ID = hex.EncodeToString(h.Sum(nil))
	e.Size = len(data)
	return e, data
}

// Add normalizes a sample before taking the store lock. The watcher checks
// its generation again here so a paused/cleared recording cannot resurface.
func (s *Store) Add(v Sample, now time.Time, active func() bool) (bool, error) {
	e, data := v.prepare(now)
	if e.ID == "" {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !active() {
		return false, nil
	}
	next := []Entry{e}
	for _, old := range s.entries {
		if old.ID == e.ID {
			next[0].Favorite = old.Favorite
			continue
		}
		next = append(next, old)
	}
	// Reserve favorites first, then keep the most recent items within each budget.
	count, textBytes, imageBytes := 0, 0, 0
	fits := func(item Entry) bool {
		size, limit := &textBytes, maxTextTotal
		if item.Type == "image" {
			size, limit = &imageBytes, maxImageTotal
		}
		if count >= maxEntries || *size+item.Size > limit {
			return false
		}
		count++
		*size += item.Size
		return true
	}
	for _, item := range next {
		if item.Favorite {
			fits(item)
		}
	}
	next = slices.DeleteFunc(next, func(item Entry) bool { return !item.Favorite && !fits(item) })
	if len(next) == 0 || next[0].ID != e.ID {
		return false, ErrFull
	}
	if e.Type == "image" {
		next[0].Path = s.imagePath(e.ID)
		if err := atomicWrite(next[0].Path, data); err != nil {
			return false, err
		}
	}
	if err := s.save(next); err != nil {
		if e.Type == "image" {
			_ = s.cleanImages()
		}
		return false, err
	}
	return true, nil
}
