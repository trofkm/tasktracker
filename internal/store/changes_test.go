package store

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// changeRecorder collects the batches the store hands to its listener.
type changeRecorder struct {
	mu      sync.Mutex
	batches [][]Change
}

func (r *changeRecorder) listen(changes []Change) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.batches = append(r.batches, changes)
}

func (r *changeRecorder) take() []Change {
	r.mu.Lock()
	defer r.mu.Unlock()
	var all []Change
	for _, batch := range r.batches {
		all = append(all, batch...)
	}
	r.batches = nil
	return all
}

func newRecordingStore(root string) (*Store, *changeRecorder) {
	recorder := &changeRecorder{}
	return New(root, WithChangeListener(recorder.listen)), recorder
}

func upserts(changes []Change) map[string]Change {
	result := make(map[string]Change)
	for _, change := range changes {
		if change.Kind == ChangeUpsert {
			result[change.ID] = change
		}
	}
	return result
}

func TestChangesReportInitialLoad(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: First\n", "body one")
	writeTask(t, root, StatusDone, "TASK-0002", "title: Second\n", "")

	tasks, recorder := newRecordingStore(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	changes := recorder.take()
	if len(changes) != 2 {
		t.Fatalf("changes = %d, want 2: %+v", len(changes), changes)
	}
	first, ok := upserts(changes)["TASK-0001"]
	if !ok {
		t.Fatalf("missing upsert for TASK-0001: %+v", changes)
	}
	if first.Task.Title != "First" {
		t.Errorf("title = %q, want First", first.Task.Title)
	}
	if first.Task.Body != "" {
		t.Errorf("change leaked body %q", first.Task.Body)
	}
}

func TestChangesSkipUnchangedReload(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: First\n", "")

	tasks, recorder := newRecordingStore(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	recorder.take()

	if err := tasks.Reload(); err != nil {
		t.Fatalf("second Reload: %v", err)
	}
	if changes := recorder.take(); len(changes) != 0 {
		t.Fatalf("changes = %+v, want none", changes)
	}
}

func TestChangesReportExternalEdit(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: First\n", "")
	tasks, recorder := newRecordingStore(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	recorder.take()

	writeTask(t, root, StatusTodo, "TASK-0001", "title: Edited\n", "")
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload after edit: %v", err)
	}

	changes := recorder.take()
	if len(changes) != 1 || changes[0].Kind != ChangeUpsert || changes[0].ID != "TASK-0001" {
		t.Fatalf("changes = %+v, want one upsert", changes)
	}
	if changes[0].Task.Title != "Edited" {
		t.Errorf("title = %q, want Edited", changes[0].Task.Title)
	}
}

func TestChangesReportMoveToAnotherStatus(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: First\n", "")
	if err := os.MkdirAll(filepath.Join(root, string(StatusDone)), dirPerm); err != nil {
		t.Fatalf("create done folder: %v", err)
	}
	tasks, recorder := newRecordingStore(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	recorder.take()

	if err := os.Rename(filepath.Join(root, string(StatusTodo), "TASK-0001"), filepath.Join(root, string(StatusDone), "TASK-0001")); err != nil {
		t.Fatalf("move task folder: %v", err)
	}
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload after move: %v", err)
	}

	changes := recorder.take()
	if len(changes) != 1 || changes[0].Kind != ChangeUpsert {
		t.Fatalf("changes = %+v, want one upsert", changes)
	}
	if changes[0].Task.Status != StatusDone {
		t.Errorf("status = %q, want done", changes[0].Task.Status)
	}
}

func TestChangesReportDeletion(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: First\n", "")
	tasks, recorder := newRecordingStore(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	recorder.take()

	if err := os.RemoveAll(filepath.Join(root, string(StatusTodo), "TASK-0001")); err != nil {
		t.Fatalf("remove task folder: %v", err)
	}
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload after delete: %v", err)
	}

	changes := recorder.take()
	if len(changes) != 1 || changes[0].Kind != ChangeDelete || changes[0].ID != "TASK-0001" {
		t.Fatalf("changes = %+v, want one delete", changes)
	}
}

func TestChangesReportDeletedDescAsDeletion(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: First\n", "")
	tasks, recorder := newRecordingStore(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	recorder.take()

	if err := os.Remove(filepath.Join(root, string(StatusTodo), "TASK-0001", descFileName)); err != nil {
		t.Fatalf("remove desc.md: %v", err)
	}
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload after desc.md removal: %v", err)
	}

	changes := recorder.take()
	if len(changes) != 2 {
		t.Fatalf("changes = %+v, want a delete and a board warning", changes)
	}
	deleted, warning := false, false
	for _, change := range changes {
		switch change.Kind {
		case ChangeDelete:
			deleted = change.ID == "TASK-0001"
		case ChangeBoard:
			warning = true
		}
	}
	if !deleted || !warning {
		t.Errorf("changes = %+v, want delete of TASK-0001 and a board warning", changes)
	}
}

func TestChangesReportWarningsAsBoardChange(t *testing.T) {
	root := t.TempDir()
	tasks, recorder := newRecordingStore(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	recorder.take()

	if err := os.MkdirAll(filepath.Join(root, "junk"), dirPerm); err != nil {
		t.Fatalf("create junk folder: %v", err)
	}
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload with junk: %v", err)
	}

	changes := recorder.take()
	if len(changes) != 1 || changes[0].Kind != ChangeBoard {
		t.Fatalf("changes = %+v, want one board change", changes)
	}
}

func TestOwnWriteEmitsChange(t *testing.T) {
	root := t.TempDir()
	tasks, recorder := newRecordingStore(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	recorder.take()

	created, err := tasks.Create(CreateInput{Title: "New"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	changes := recorder.take()
	if len(changes) != 1 || changes[0].Kind != ChangeUpsert || changes[0].ID != created.ID {
		t.Fatalf("changes = %+v, want one upsert for %s", changes, created.ID)
	}
}

func TestChangesReportComputedRelationChanges(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: Work\nblockedBy: [TASK-0002]\n", "")
	writeTask(t, root, StatusTodo, "TASK-0002", "title: Blocker\norder: 1000\n", "")

	tasks, recorder := newRecordingStore(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if !tasks.Board().Columns[StatusTodo][1].Blocked && !tasks.Board().Columns[StatusTodo][0].Blocked {
		t.Fatal("setup did not block the dependent task")
	}
	recorder.take()

	if _, err := tasks.Move("TASK-0002", MoveInput{Status: StatusDone}); err != nil {
		t.Fatalf("Move: %v", err)
	}

	upserted := upserts(recorder.take())
	dependent, ok := upserted["TASK-0001"]
	if !ok {
		t.Fatalf("no event for the task that stopped being blocked: %+v", upserted)
	}
	if dependent.Task.Blocked {
		t.Error("dependent task is still blocked in the event")
	}
	if _, ok := upserted["TASK-0002"]; !ok {
		t.Error("moved blocker has no event")
	}
}
