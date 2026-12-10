package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tasktracker/internal/mdfile"
)

func mustCreate(t *testing.T, tasks *Store, input CreateInput) Task {
	t.Helper()
	task, err := tasks.Create(input)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return task
}

func mustUpdate(t *testing.T, tasks *Store, id, version string, input UpdateInput) Task {
	t.Helper()
	task, err := tasks.Update(id, version, input)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	return task
}

func requireTask(t *testing.T, tasks *Store, id string) Task {
	t.Helper()
	task, ok := tasks.Task(id)
	if !ok {
		t.Fatalf("task %s is missing", id)
	}
	return task
}

func strptr(value string) *string { return &value }

func TestRelationsAreComputed(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: Work\nparent: TASK-0004\nblockedBy: [TASK-0002, TASK-0003]\n", "")
	writeTask(t, root, StatusDone, "TASK-0002", "title: Done blocker\n", "")
	writeTask(t, root, StatusInProgress, "TASK-0003", "title: Open blocker\n", "")
	writeTask(t, root, StatusTodo, "TASK-0004", "title: Parent\n", "")
	writeTask(t, root, StatusDone, "TASK-0005", "title: Child\nparent: TASK-0004\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	work := requireTask(t, tasks, "TASK-0001")
	if !work.Blocked {
		t.Error("TASK-0001 should be blocked by an open task")
	}
	if strings.Join(work.Blocks, ",") != "" {
		t.Errorf("TASK-0001 blocks = %v, want none", work.Blocks)
	}

	doneBlocker := requireTask(t, tasks, "TASK-0002")
	if strings.Join(doneBlocker.Blocks, ",") != "TASK-0001" {
		t.Errorf("TASK-0002 blocks = %v, want [TASK-0001]", doneBlocker.Blocks)
	}

	parent := requireTask(t, tasks, "TASK-0004")
	if strings.Join(parent.Children, ",") != "TASK-0001,TASK-0005" {
		t.Errorf("TASK-0004 children = %v", parent.Children)
	}
	if parent.Progress == nil || parent.Progress.Done != 1 || parent.Progress.Total != 2 {
		t.Errorf("TASK-0004 progress = %+v, want 1/2", parent.Progress)
	}
}

func TestBlockedIgnoresDoneBlockers(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: Work\nblockedBy: [TASK-0002]\n", "")
	writeTask(t, root, StatusDone, "TASK-0002", "title: Blocker\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if requireTask(t, tasks, "TASK-0001").Blocked {
		t.Error("a done blocker must not block")
	}
}

func TestMissingReferencesWarn(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: Work\nblockedBy: [TASK-0009]\nparent: TASK-0008\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	task := requireTask(t, tasks, "TASK-0001")
	if task.Blocked {
		t.Error("a missing blocker must not block")
	}
	if !hasWarning(task.Warnings, "blockedBy: TASK-0009 does not exist") {
		t.Errorf("warnings = %v", task.Warnings)
	}
	if !hasWarning(task.Warnings, "parent: TASK-0008 does not exist") {
		t.Errorf("warnings = %v", task.Warnings)
	}
}

func TestManualBlockedByCycleWarns(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: One\nblockedBy: [TASK-0002]\n", "")
	writeTask(t, root, StatusTodo, "TASK-0002", "title: Two\nblockedBy: [TASK-0001]\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	for _, id := range []string{"TASK-0001", "TASK-0002"} {
		task := requireTask(t, tasks, id)
		if !hasWarning(task.Warnings, "blockedBy: cycle detected") {
			t.Errorf("%s warnings = %v", id, task.Warnings)
		}
		if !task.Blocked {
			t.Errorf("%s should be blocked inside a cycle", id)
		}
	}
}

func TestManualParentCycleWarns(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: One\nparent: TASK-0002\n", "")
	writeTask(t, root, StatusTodo, "TASK-0002", "title: Two\nparent: TASK-0001\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	for _, id := range []string{"TASK-0001", "TASK-0002"} {
		task := requireTask(t, tasks, id)
		if !hasWarning(task.Warnings, "parent: cycle detected") {
			t.Errorf("%s warnings = %v", id, task.Warnings)
		}
	}
}

func TestCreateValidatesReferences(t *testing.T) {
	tasks := New(t.TempDir())
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	if _, err := tasks.Create(CreateInput{Title: "X", Parent: "TASK-0009"}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("unknown parent: err = %v, want ErrInvalidInput", err)
	}
	if _, err := tasks.Create(CreateInput{Title: "X", BlockedBy: []string{"TASK-0009"}}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("unknown blocker: err = %v, want ErrInvalidInput", err)
	}
}

func TestCreateWithRelations(t *testing.T) {
	tasks := New(t.TempDir())
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	parent := mustCreate(t, tasks, CreateInput{Title: "Parent"})
	blocker := mustCreate(t, tasks, CreateInput{Title: "Blocker"})

	child := mustCreate(t, tasks, CreateInput{Title: "Child", Parent: parent.ID, BlockedBy: []string{blocker.ID}})

	if child.Parent != parent.ID {
		t.Errorf("parent = %q, want %q", child.Parent, parent.ID)
	}
	if len(child.BlockedBy) != 1 || child.BlockedBy[0] != blocker.ID {
		t.Errorf("blockedBy = %v", child.BlockedBy)
	}
	if !child.Blocked {
		t.Error("child should be blocked by its open blocker")
	}
	if got := requireTask(t, tasks, parent.ID).Children; len(got) != 1 || got[0] != child.ID {
		t.Errorf("parent children = %v", got)
	}
}

func TestUpdateRejectsCycles(t *testing.T) {
	tasks := New(t.TempDir())
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	first := mustCreate(t, tasks, CreateInput{Title: "First"})
	second := mustCreate(t, tasks, CreateInput{Title: "Second"})

	first = mustUpdate(t, tasks, first.ID, first.Version, UpdateInput{BlockedBy: &[]string{second.ID}})

	if _, err := tasks.Update(second.ID, second.Version, UpdateInput{BlockedBy: &[]string{first.ID}}); !errors.Is(err, ErrCycle) {
		t.Errorf("blockedBy cycle: err = %v, want ErrCycle", err)
	}
	if _, err := tasks.Update(first.ID, first.Version, UpdateInput{BlockedBy: &[]string{first.ID}}); !errors.Is(err, ErrCycle) {
		t.Errorf("self block: err = %v, want ErrCycle", err)
	}
	if _, err := tasks.Update(first.ID, first.Version, UpdateInput{Parent: strptr(first.ID)}); !errors.Is(err, ErrCycle) {
		t.Errorf("self parent: err = %v, want ErrCycle", err)
	}

	first = mustUpdate(t, tasks, first.ID, first.Version, UpdateInput{Parent: strptr(second.ID)})
	if _, err := tasks.Update(second.ID, second.Version, UpdateInput{Parent: strptr(first.ID)}); !errors.Is(err, ErrCycle) {
		t.Errorf("parent cycle: err = %v, want ErrCycle", err)
	}
}

func TestUpdateRejectsUnknownReference(t *testing.T) {
	tasks := New(t.TempDir())
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	task := mustCreate(t, tasks, CreateInput{Title: "X"})

	if _, err := tasks.Update(task.ID, task.Version, UpdateInput{Parent: strptr("TASK-0009")}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("err = %v, want ErrInvalidInput", err)
	}
	if _, err := tasks.Update(task.ID, task.Version, UpdateInput{BlockedBy: &[]string{"TASK-0009"}}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("err = %v, want ErrInvalidInput", err)
	}
}

func TestUpdateSetsAndClearsRelations(t *testing.T) {
	root := t.TempDir()
	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	task := mustCreate(t, tasks, CreateInput{Title: "X"})
	parent := mustCreate(t, tasks, CreateInput{Title: "Parent"})
	blocker := mustCreate(t, tasks, CreateInput{Title: "Blocker"})

	updated := mustUpdate(t, tasks, task.ID, task.Version, UpdateInput{
		Parent:    strptr(parent.ID),
		BlockedBy: &[]string{blocker.ID, blocker.ID},
	})
	if updated.Parent != parent.ID {
		t.Errorf("parent = %q", updated.Parent)
	}
	if len(updated.BlockedBy) != 1 {
		t.Errorf("blockedBy = %v, want one entry", updated.BlockedBy)
	}

	cleared := mustUpdate(t, tasks, task.ID, updated.Version, UpdateInput{
		Parent:    strptr(""),
		BlockedBy: &[]string{},
	})
	if cleared.Parent != "" || len(cleared.BlockedBy) != 0 {
		t.Errorf("relations were not cleared: %+v", cleared)
	}

	descPath := filepath.Join(root, string(cleared.Status), cleared.ID, descFileName)
	data, err := os.ReadFile(descPath)
	if err != nil {
		t.Fatalf("read desc.md: %v", err)
	}
	document, err := mdfile.Parse(data)
	if err != nil {
		t.Fatalf("parse desc.md: %v", err)
	}
	fields := document.Fields()
	if _, ok := fields["parent"]; ok {
		t.Error("parent key survived clearing")
	}
	if _, ok := fields["blockedBy"]; ok {
		t.Error("blockedBy key survived clearing")
	}
}

func TestDeleteImpactListsReferences(t *testing.T) {
	tasks := New(t.TempDir())
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	doomed := mustCreate(t, tasks, CreateInput{Title: "Doomed"})
	child := mustCreate(t, tasks, CreateInput{Title: "Child", Parent: doomed.ID})
	blocked := mustCreate(t, tasks, CreateInput{Title: "Blocked", BlockedBy: []string{doomed.ID}})

	impact, err := tasks.DeleteImpact(doomed.ID)
	if err != nil {
		t.Fatalf("DeleteImpact: %v", err)
	}
	if len(impact.References) != 2 {
		t.Fatalf("references = %+v, want 2", impact.References)
	}
	if impact.References[0].ID != child.ID || impact.References[0].Field != relationParent {
		t.Errorf("reference[0] = %+v", impact.References[0])
	}
	if impact.References[1].ID != blocked.ID || impact.References[1].Field != relationBlockedBy {
		t.Errorf("reference[1] = %+v", impact.References[1])
	}

	if _, err := tasks.DeleteImpact("TASK-0009"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestDeleteCleansReferences(t *testing.T) {
	root := t.TempDir()
	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	doomed := mustCreate(t, tasks, CreateInput{Title: "Doomed"})
	child := mustCreate(t, tasks, CreateInput{Title: "Child", Parent: doomed.ID})
	blocked := mustCreate(t, tasks, CreateInput{Title: "Blocked", BlockedBy: []string{doomed.ID}})
	other := mustCreate(t, tasks, CreateInput{Title: "Other"})

	if err := tasks.Delete(doomed.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	if _, ok := tasks.Task(doomed.ID); ok {
		t.Error("deleted task is still in the index")
	}
	if _, err := os.Stat(filepath.Join(root, string(doomed.Status), doomed.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("task folder still exists: %v", err)
	}
	if got := requireTask(t, tasks, child.ID); got.Parent != "" {
		t.Errorf("child parent = %q, want empty", got.Parent)
	}
	if got := requireTask(t, tasks, blocked.ID); len(got.BlockedBy) != 0 {
		t.Errorf("blocked blockedBy = %v, want empty", got.BlockedBy)
	}
	if got := requireTask(t, tasks, other.ID); got.Parent != "" || len(got.BlockedBy) != 0 {
		t.Errorf("unrelated task changed: %+v", got)
	}

	if err := tasks.Delete("TASK-0009"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestUpdateIgnoresUnchangedRelationsInManualCycle(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: One\nparent: TASK-0002\nblockedBy: [TASK-0002]\n", "")
	writeTask(t, root, StatusTodo, "TASK-0002", "title: Two\nparent: TASK-0001\nblockedBy: [TASK-0001]\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	first := requireTask(t, tasks, "TASK-0001")

	updated, err := tasks.Update(first.ID, first.Version, UpdateInput{
		Title:     strptr("Renamed"),
		Parent:    strptr("TASK-0002"),
		BlockedBy: &[]string{"TASK-0002"},
	})
	if err != nil {
		t.Fatalf("edit that keeps the manual cycle must pass: %v", err)
	}
	if updated.Title != "Renamed" {
		t.Errorf("title = %q, want Renamed", updated.Title)
	}
}
