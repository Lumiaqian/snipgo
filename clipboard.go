package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"snipgo/internal/cliplog"
	"snipgo/internal/config"
)

type clipboardHistory struct {
	store      *cliplog.Store
	cancel     context.CancelFunc
	generation atomic.Uint64
	last       int
	err        error
}

func (h *clipboardHistory) stop() {
	h.generation.Add(1)
	if h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
}

func (a *app) syncClipboard() {
	h := &a.clips
	h.stop()
	defer a.refreshClips()
	if a.userDataDir == "" {
		return
	}
	cfg := a.cfg
	if h.store == nil {
		if _, err := os.Stat(filepath.Join(a.userDataDir, "clipboard")); !cfg.RecordClipboard && errors.Is(err, os.ErrNotExist) {
			return
		}
		h.store, h.err = cliplog.Open(a.userDataDir, cfg.ClipboardDays)
		if h.err != nil {
			return
		}
	} else {
		h.err = h.store.Prune(cfg.ClipboardDays, time.Now())
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	if cfg.RecordClipboard {
		h.last = boardChange() // Do not replay copies from before consent or while paused.
	}
	go a.watchClipboard(ctx, cfg)
}

func (a *app) watchClipboard(ctx context.Context, cfg config.Settings) {
	h := &a.clips
	prune := time.NewTicker(time.Hour)
	defer prune.Stop()
	var changes <-chan time.Time
	if cfg.RecordClipboard {
		tick := time.NewTicker(400 * time.Millisecond)
		defer tick.Stop()
		changes = tick.C
	}
	for {
		var err error
		select {
		case <-ctx.Done():
			return
		case <-prune.C:
			err = h.store.Prune(cfg.ClipboardDays, time.Now())
		case <-changes:
			var sample cliplog.Sample
			gen := h.generation.Load()
			active := func() bool { return ctx.Err() == nil && gen == h.generation.Load() }
			mygo.RunOnMain(func() {
				if active() {
					sample = h.poll(boardChange, readBoard, cfg.ClipboardExclusions)
				}
			})
			if sample.Text == "" && len(sample.Files) == 0 && len(sample.Image) == 0 {
				continue
			}
			var changed bool
			changed, err = h.store.Add(sample, time.Now(), active)
			if !changed && err == nil {
				continue
			}
		}
		mygo.RunOnMain(func() {
			if ctx.Err() == nil {
				h.err = err
				a.refreshClips()
			}
		})
	}
}

func (h *clipboardHistory) poll(change func() int, read func(string) cliplog.Sample, excluded string) cliplog.Sample {
	current := change()
	if current == h.last {
		return cliplog.Sample{}
	}
	h.last = current
	sample := read(excluded)
	if change() != current {
		return cliplog.Sample{}
	}
	return sample
}

func (a *app) refreshClips() {
	if hw := a.histWin; hw != nil && hw.page.Peek() != historyScreenshots {
		hw.entriesChanged.Update(func(v uint64) uint64 { return v + 1 })
	}
}

func (a *app) timeline(screenshots bool) []cliplog.Entry {
	var entries []cliplog.Entry
	if a.clips.store != nil {
		entries = a.clips.store.List()
	}
	if screenshots && a.history != nil {
		for _, e := range a.history.List() {
			entries = append(entries, cliplog.Entry{ID: e.ID, Type: "screenshot", Path: e.FilePath, App: "SnipGo", CreatedAt: e.CreatedAt})
		}
	}
	return entries
}
