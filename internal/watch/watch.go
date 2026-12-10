// Package watch keeps the task index in sync with edits made outside the server.
package watch

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"

	"tasktracker/internal/store"
)

const (
	debounceInterval = 150 * time.Millisecond
	// The root, status folders and task folders are watched; nothing deeper
	// affects the index.
	maxWatchDepth = 2
)

// Store is the part of the task store the watcher drives.
type Store interface {
	Reload() error
}

// Watcher rereads the store after a debounced burst of filesystem events.
type Watcher struct {
	root     string
	store    Store
	debounce time.Duration
	ready    chan struct{}
}

// New returns a watcher for root.
func New(root string, tasks Store) *Watcher {
	return &Watcher{root: root, store: tasks, debounce: debounceInterval, ready: make(chan struct{})}
}

// Run watches the task tree until ctx is cancelled. It must be called once.
func (w *Watcher) Run(ctx context.Context) error {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("create filesystem watcher: %w", err)
	}
	defer func() {
		if closeErr := watcher.Close(); closeErr != nil {
			slog.Warn("close filesystem watcher", "error", closeErr)
		}
	}()

	if err := w.subscribe(watcher); err != nil {
		return err
	}
	close(w.ready)

	var timer *time.Timer
	var timerC <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return nil
		case event, ok := <-watcher.Events:
			if !ok {
				return nil
			}
			if ignored(event) {
				continue
			}
			if timer == nil {
				timer = time.NewTimer(w.debounce)
			} else {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(w.debounce)
			}
			timerC = timer.C
		case err, ok := <-watcher.Errors:
			if !ok {
				return nil
			}
			slog.Warn("task tree watch error", "error", err)
		case <-timerC:
			timerC = nil
			// Subscribe first: the reread below then sees a tree that is already
			// covered by watches, including folders created in this burst.
			if err := w.subscribe(watcher); err != nil {
				slog.Warn("watch task tree", "error", err)
			}
			if err := w.store.Reload(); err != nil {
				slog.Error("reload task tree", "error", err)
			}
		}
	}
}

func ignored(event fsnotify.Event) bool {
	if event.Op == fsnotify.Chmod {
		return true
	}
	return store.IsTransient(filepath.Base(event.Name))
}

func (w *Watcher) subscribe(watcher *fsnotify.Watcher) error {
	return filepath.WalkDir(w.root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("walk %q: %w", path, walkErr)
		}
		if !entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(w.root, path)
		if err != nil {
			return fmt.Errorf("resolve %q: %w", path, err)
		}
		if relative != "." && strings.Count(relative, string(filepath.Separator)) >= maxWatchDepth {
			return filepath.SkipDir
		}
		if err := watcher.Add(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("watch %q: %w", path, err)
		}
		return nil
	})
}
