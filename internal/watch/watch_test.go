package watch

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

const (
	testDebounce = 20 * time.Millisecond
	testRoot     = "todo"
	testTask     = "TASK-0001"
)

type countingStore struct {
	mu      sync.Mutex
	reloads int
}

func (s *countingStore) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloads++
	return nil
}

func (s *countingStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reloads
}

func (s *countingStore) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloads = 0
}

func startWatcher(t *testing.T, root string) *countingStore {
	t.Helper()
	tasks := &countingStore{}
	watcher := New(root, tasks)
	watcher.debounce = testDebounce

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- watcher.Run(ctx) }()

	select {
	case <-watcher.ready:
	case err := <-done:
		t.Fatalf("watcher stopped before it was ready: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("watcher was not ready in time")
	}

	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Run: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("watcher did not stop after cancel")
		}
	})
	return tasks
}

func waitForReload(t *testing.T, tasks *countingStore, atLeast int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if tasks.count() >= atLeast {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("reloads = %d, want at least %d", tasks.count(), atLeast)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create folder for %q: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %q: %v", path, err)
	}
}

func prepareTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, status := range []string{"backlog", "todo", "in-progress", "done", "postponed"} {
		if err := os.MkdirAll(filepath.Join(root, status), 0o755); err != nil {
			t.Fatalf("create status folder: %v", err)
		}
	}
	writeFile(t, filepath.Join(root, testRoot, testTask, "desc.md"), "---\ntitle: First\n---\n")
	return root
}

func TestWatcherReloadsOnExternalWrite(t *testing.T) {
	root := prepareTree(t)
	tasks := startWatcher(t, root)

	writeFile(t, filepath.Join(root, testRoot, testTask, "desc.md"), "---\ntitle: Edited\n---\n")
	waitForReload(t, tasks, 1)
}

func TestWatcherReloadsOnFolderMove(t *testing.T) {
	root := prepareTree(t)
	tasks := startWatcher(t, root)

	source := filepath.Join(root, testRoot, testTask)
	destination := filepath.Join(root, "done", testTask)
	if err := os.Rename(source, destination); err != nil {
		t.Fatalf("move task folder: %v", err)
	}
	waitForReload(t, tasks, 1)
}

func TestWatcherReloadsOnTaskDelete(t *testing.T) {
	root := prepareTree(t)
	tasks := startWatcher(t, root)

	if err := os.RemoveAll(filepath.Join(root, testRoot, testTask)); err != nil {
		t.Fatalf("remove task folder: %v", err)
	}
	waitForReload(t, tasks, 1)
}

func TestWatcherReloadsOnAttachmentChange(t *testing.T) {
	root := prepareTree(t)
	tasks := startWatcher(t, root)

	writeFile(t, filepath.Join(root, testRoot, testTask, "shot.png"), "png")
	waitForReload(t, tasks, 1)
}

func TestWatcherIgnoresTransientFiles(t *testing.T) {
	root := prepareTree(t)
	tasks := startWatcher(t, root)

	writeFile(t, filepath.Join(root, testRoot, testTask, "desc.md.tmp"), "half written")
	writeFile(t, filepath.Join(root, testRoot, testTask, ".desc.md.swp"), "swap")

	time.Sleep(10 * testDebounce)
	if count := tasks.count(); count != 0 {
		t.Fatalf("reloads = %d, want none for transient files", count)
	}
}

func TestWatcherWatchesNewTaskFolders(t *testing.T) {
	root := prepareTree(t)
	tasks := startWatcher(t, root)

	writeFile(t, filepath.Join(root, testRoot, "TASK-0002", "desc.md"), "---\ntitle: Second\n---\n")
	waitForReload(t, tasks, 1)

	// A second write inside the new folder proves it was subscribed after the
	// first reload.
	tasks.reset()
	writeFile(t, filepath.Join(root, testRoot, "TASK-0002", "desc.md"), "---\ntitle: Renamed\n---\n")
	waitForReload(t, tasks, 1)
}

func TestWatcherStopsOnCancel(t *testing.T) {
	root := prepareTree(t)
	ctx, cancel := context.WithCancel(context.Background())
	watcher := New(root, &countingStore{})
	done := make(chan error, 1)
	go func() { done <- watcher.Run(ctx) }()

	<-watcher.ready
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("watcher did not stop after cancel")
	}
}
