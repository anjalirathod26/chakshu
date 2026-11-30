// Package watcher tails agent transcripts and feeds new tool calls to the store.
package watcher

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"chakshu/internal/adapter"
	"chakshu/internal/event"
	"chakshu/internal/store"
)

// Run polls the adapter's roots until ctx is cancelled. Polling is deliberately
// simple for the MVP; swap in fsnotify later if latency matters.
func Run(ctx context.Context, st *store.Store, ad adapter.Adapter, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		scan(st, ad)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ScanAll runs a single scan across all adapter roots.
func ScanAll(st *store.Store) {
	for _, ad := range adapter.All() {
		scan(st, ad)
	}
}

func scan(st *store.Store, ad adapter.Adapter) {
	for _, root := range ad.Roots() {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !ad.Match(path) {
				return nil
			}
			if err := ingest(st, ad, path); err != nil {
				log.Printf("chakshu: %s: %v", path, err)
			}
			return nil
		})
	}
}

func ingest(st *store.Store, ad adapter.Adapter, path string) error {
	off, err := st.Offset(path)
	if err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if fi.Size() < off { // file was truncated or replaced
		off = 0
	}
	if fi.Size() == off {
		return nil
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return err
	}

	var calls []event.ToolCall
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			break // EOF: a trailing partial line is left for the next pass
		}
		off += int64(len(line))
		for _, c := range ad.Parse(bytes.TrimSpace(line)) {
			c.Source = path
			if c.SessionID == "" {
				if idSource, ok := ad.(interface{ SessionID(string) string }); ok {
					c.SessionID = idSource.SessionID(path)
				}
			}
			if ad.Name() == "gemini" && c.SessionID != "" && !strings.Contains(c.ID, c.SessionID) {
				c.ID = c.SessionID + "-" + c.ID
			}
			calls = append(calls, c)
		}
	}
	return st.Commit(path, calls, off)
}
