// Package capturediag records opt-in screenshot timing without recording content.
package capturediag

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

const maxBytes = 1 << 20
const queueCapacity = 128
const maxWindowRows = 24
const Filename = "capture-diagnostics.jsonl"

type Recorder struct {
	mu      sync.Mutex
	writeMu sync.Mutex
	queue   chan []byte
	path    string
	enabled atomic.Bool
	epoch   atomic.Uint64
	next    uint64
}

func (r *Recorder) SetEnabled(path string, enabled bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	enabled = enabled && path != ""
	if r.enabled.Load() == enabled && r.path == path {
		return
	}
	r.enabled.Store(false)
	epoch := r.epoch.Add(1)
	if r.queue != nil {
		close(r.queue)
		r.queue = nil
	}
	r.path = path
	// Wait for a write already under way. Queued records from the old
	// authorization are dropped and cannot be written after disabling.
	r.writeMu.Lock()
	r.writeMu.Unlock()
	if enabled {
		r.queue = make(chan []byte, queueCapacity)
		r.enabled.Store(true)
		go r.writeLoop(path, epoch, r.queue)
	}
}

type Trace struct {
	recorder *Recorder
	epoch    uint64
	id       string
	start    time.Time
	mu       sync.Mutex
	windows  map[uint32]uint32
	previous []Window
}

type Event struct {
	Step             string           `json:"step"`
	Source           string           `json:"source,omitempty"`
	Result           string           `json:"result,omitempty"`
	Action           string           `json:"action,omitempty"`
	Rect             *image.Rectangle `json:"rect,omitempty"`
	Overlay          uint32           `json:"overlay,omitempty"`
	WindowID         uint32           `json:"window,omitempty"`
	Windows          []Window         `json:"windows,omitempty"`
	WindowsTruncated bool             `json:"windows_truncated,omitempty"`
	Size             *image.Point     `json:"size,omitempty"`
	SHA256           string           `json:"png_sha256,omitempty"`
}

type Window struct {
	ID      uint32 `json:"id"`
	Layer   int32  `json:"layer"`
	Visible bool   `json:"visible"`
	Own     bool   `json:"own"`
}

func (r *Recorder) Begin() *Trace {
	if !r.enabled.Load() {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled.Load() {
		return nil
	}
	now := time.Now()
	r.next++
	return &Trace{recorder: r, epoch: r.epoch.Load(), id: fmt.Sprintf("%x-%x", now.UnixNano(), r.next), start: now}
}

func (t *Trace) Active() bool {
	return t != nil && t.recorder.enabled.Load() && t.recorder.epoch.Load() == t.epoch
}

func (t *Trace) Record(event Event) {
	if !t.Active() {
		return
	}
	row, err := json.Marshal(struct {
		Trace string `json:"trace"`
		US    int64  `json:"us"`
		Event
	}{t.id, time.Since(t.start).Microseconds(), event})
	if err != nil {
		return
	}
	r := t.recorder
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled.Load() || t.epoch != r.epoch.Load() {
		return
	}
	select {
	case r.queue <- append(row, '\n'):
	default:
		// Diagnostics must never block the capture pipeline.
	}
}

func (r *Recorder) writeLoop(path string, epoch uint64, queue <-chan []byte) {
	for row := range queue {
		r.writeMu.Lock()
		if r.enabled.Load() && r.epoch.Load() == epoch {
			appendRow(path, row)
		}
		r.writeMu.Unlock()
	}
}

func appendRow(path string, row []byte) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return
	}
	if info, err := os.Stat(path); err == nil && info.Size()+int64(len(row)) > maxBytes {
		if err := os.Rename(path, path+".1"); err != nil {
			return
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err == nil {
		_, _ = file.Write(row)
		_ = file.Close()
	}
}

func (t *Trace) alias(id uint32) uint32 {
	if id == 0 {
		return 0
	}
	if t.windows == nil {
		t.windows = make(map[uint32]uint32)
	}
	if n := t.windows[id]; n != 0 {
		return n
	}
	n := uint32(len(t.windows) + 1)
	t.windows[id] = n
	return n
}

func (t *Trace) WindowID(id uint32) uint32 {
	if !t.Active() {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.alias(id)
}

// Windows takes every on-screen window overlapping rect in front-to-back order.
// Only the first maxWindowRows are logged as visible, with aliases scoped to this capture.
// A previously logged window is marked not visible when the full sample no
// longer lists it in the selected area.
func (t *Trace) Windows(step string, rect image.Rectangle, windows []Window) {
	if !t.Active() {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	seen := make(map[uint32]bool, len(windows))
	for _, w := range windows {
		seen[w.ID] = true
	}
	front := windows[:min(len(windows), maxWindowRows)]
	rows := make([]Window, 0, len(front)+len(t.previous))
	for _, w := range front {
		w.ID = t.alias(w.ID)
		rows = append(rows, w)
	}
	for _, w := range t.previous {
		if !seen[w.ID] {
			w.ID = t.alias(w.ID)
			w.Visible = false
			rows = append(rows, w)
		}
	}
	t.previous = append(t.previous[:0], front...)
	t.Record(Event{Step: step, Rect: &rect, Windows: rows, WindowsTruncated: len(front) < len(windows)})
}

type traceKey struct{}

func WithContext(ctx context.Context, t *Trace) context.Context {
	if !t.Active() {
		return ctx
	}
	return context.WithValue(ctx, traceKey{}, t)
}

func FromContext(ctx context.Context) *Trace {
	t, _ := ctx.Value(traceKey{}).(*Trace)
	return t
}

func Result(err error) string {
	if err == nil {
		return "ok"
	}
	return "error"
}

func (t *Trace) Encoded(png []byte, err error) {
	if !t.Active() {
		return
	}
	e := Event{Step: "encode_end", Result: Result(err)}
	if err == nil && len(png) > 0 {
		e.SHA256 = fmt.Sprintf("%x", sha256.Sum256(png))
	}
	t.Record(e)
}
