package store

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tasktracker/internal/mdfile"
)

func writeTask(t *testing.T, root string, status Status, id, frontmatter, body string) string {
	t.Helper()
	dir := filepath.Join(root, string(status), id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create task folder: %v", err)
	}
	content := ""
	if frontmatter != "" {
		content = "---\n" + frontmatter + "---\n"
	}
	content += body
	if err := os.WriteFile(filepath.Join(dir, descFileName), []byte(content), 0o644); err != nil {
		t.Fatalf("write desc.md: %v", err)
	}
	return dir
}

func taskIDs(tasks []Task) []string {
	ids := make([]string, len(tasks))
	for i, task := range tasks {
		ids[i] = task.ID
	}
	return ids
}

func hasWarning(warnings []string, substring string) bool {
	for _, warning := range warnings {
		if strings.Contains(warning, substring) {
			return true
		}
	}
	return false
}

func TestReloadBuildsBoard(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: First\ntype: bug\npriority: high\nlabels: [a, b]\norder: 1000\n", "body one")
	writeTask(t, root, StatusTodo, "TASK-0002", "title: Second\norder: 2000\n", "body two")
	writeTask(t, root, StatusDone, "TASK-0003", "title: Done\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	board := tasks.Board()
	if got := len(board.Columns[StatusTodo]); got != 2 {
		t.Errorf("todo tasks = %d, want 2", got)
	}
	if got := len(board.Columns[StatusDone]); got != 1 {
		t.Errorf("done tasks = %d, want 1", got)
	}
	if got := len(board.Columns[StatusInProgress]); got != 0 {
		t.Errorf("in-progress tasks = %d, want 0", got)
	}

	if want := filepath.ToSlash(filepath.Clean(root)); board.Root != want {
		t.Errorf("board root = %q, want %q", board.Root, want)
	}

	first := board.Columns[StatusTodo][0]
	if first.Body != "" {
		t.Errorf("board leaked body %q", first.Body)
	}
	if first.Title != "First" {
		t.Errorf("title = %q, want First", first.Title)
	}
	if got := len(first.Labels); got != 2 {
		t.Errorf("labels = %v, want 2 entries", first.Labels)
	}

	task, ok := tasks.Task("TASK-0001")
	if !ok {
		t.Fatal("TASK-0001 not found")
	}
	if task.Body != "body one" {
		t.Errorf("body = %q, want body one", task.Body)
	}
	if task.Version == "" {
		t.Error("version is empty")
	}
	if len(task.Warnings) != 0 {
		t.Errorf("unexpected warnings: %v", task.Warnings)
	}
}

func TestBoardOrder(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: One\norder: 2000\ncreated: 2026-01-01T00:00:00Z\n", "")
	writeTask(t, root, StatusTodo, "TASK-0002", "title: Two\norder: 1000\ncreated: 2026-01-02T00:00:00Z\n", "")
	writeTask(t, root, StatusTodo, "TASK-0003", "title: Three\ncreated: 2025-01-01T00:00:00Z\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	got := taskIDs(tasks.Board().Columns[StatusTodo])
	want := []string{"TASK-0002", "TASK-0001", "TASK-0003"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("order = %v, want %v", got, want)
	}

	board := tasks.Board().Columns[StatusTodo]
	if !board[0].HasOrder || !board[1].HasOrder {
		t.Errorf("ordered tasks lost the flag: %+v", board)
	}
	if board[2].HasOrder {
		t.Errorf("task without order reports HasOrder")
	}
}

func TestBacklogColumn(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusBacklog, "TASK-0001", "title: Idea\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	column := tasks.Board().Columns[StatusBacklog]
	if got := taskIDs(column); len(got) != 1 || got[0] != "TASK-0001" {
		t.Errorf("backlog column = %v, want TASK-0001", got)
	}
	if !ValidStatus(StatusBacklog) {
		t.Error("ValidStatus rejects backlog")
	}
}

func TestMissingDesc(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, string(StatusTodo), "TASK-0001")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create folder: %v", err)
	}

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	if _, ok := tasks.Task("TASK-0001"); ok {
		t.Error("task folder without desc.md became a card")
	}
	board := tasks.Board()
	if !hasWarning(board.Warnings, "desc.md is missing") {
		t.Errorf("warnings = %v, want missing desc.md", board.Warnings)
	}
}

func TestInvalidFrontmatter(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: [unclosed\n", "raw body\n")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	task, ok := tasks.Task("TASK-0001")
	if !ok {
		t.Fatal("TASK-0001 not found")
	}
	if !hasWarning(task.Warnings, "invalid frontmatter") {
		t.Errorf("warnings = %v, want invalid frontmatter", task.Warnings)
	}
	if !strings.Contains(task.Body, "title: [unclosed") {
		t.Errorf("body = %q, want the whole file", task.Body)
	}
}

func TestDuplicateID(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: In todo\n", "")
	writeTask(t, root, StatusDone, "TASK-0001", "title: In done\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	board := tasks.Board()
	if got := len(board.Columns[StatusTodo]); got != 1 {
		t.Errorf("todo tasks = %d, want 1", got)
	}
	if got := len(board.Columns[StatusDone]); got != 1 {
		t.Errorf("done tasks = %d, want 1", got)
	}
	if !hasWarning(board.Columns[StatusTodo][0].Warnings, "duplicate task id") {
		t.Errorf("todo warnings = %v", board.Columns[StatusTodo][0].Warnings)
	}
	if !hasWarning(board.Columns[StatusDone][0].Warnings, "duplicate task id") {
		t.Errorf("done warnings = %v", board.Columns[StatusDone][0].Warnings)
	}
}

func TestUnknownFoldersAreWarnings(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "mystery"), 0o755); err != nil {
		t.Fatalf("create unknown folder: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, string(StatusTodo), "not-a-task"), 0o755); err != nil {
		t.Fatalf("create non-task folder: %v", err)
	}

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	warnings := tasks.Board().Warnings
	if !hasWarning(warnings, "ignored folder at task root: mystery") {
		t.Errorf("warnings = %v, want unknown root folder", warnings)
	}
	if !hasWarning(warnings, "ignored folder todo/not-a-task") {
		t.Errorf("warnings = %v, want non-task folder", warnings)
	}
}

func TestAttachments(t *testing.T) {
	root := t.TempDir()
	dir := writeTask(t, root, StatusTodo, "TASK-0001", "title: With files\n", "")

	png := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, make([]byte, 16)...)
	if err := os.WriteFile(filepath.Join(dir, "shot.png"), png, 0o644); err != nil {
		t.Fatalf("write png: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatalf("write notes: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".hidden"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write hidden: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "desc.md.tmp"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write temp: %v", err)
	}

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	task, ok := tasks.Task("TASK-0001")
	if !ok {
		t.Fatal("TASK-0001 not found")
	}
	if got := len(task.Attachments); got != 2 {
		t.Fatalf("attachments = %v, want 2", task.Attachments)
	}

	var image *Attachment
	for i := range task.Attachments {
		if task.Attachments[i].Name == "shot.png" {
			image = &task.Attachments[i]
		}
	}
	if image == nil {
		t.Fatal("shot.png not found")
	}
	if !image.IsImage {
		t.Error("shot.png is not marked as an image")
	}
	if image.Mime != "image/png" {
		t.Errorf("mime = %q, want image/png", image.Mime)
	}
	if image.Size != int64(len(png)) {
		t.Errorf("size = %d, want %d", image.Size, len(png))
	}
}

func TestFieldValidationWarnings(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: 123\npriority: 5\nlabels: nope\norder: \"1000\"\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	task, ok := tasks.Task("TASK-0001")
	if !ok {
		t.Fatal("TASK-0001 not found")
	}

	if task.Title != "TASK-0001" {
		t.Errorf("title = %q, want the folder id", task.Title)
	}
	if task.Priority != defaultPriority {
		t.Errorf("priority = %q, want %q", task.Priority, defaultPriority)
	}
	if len(task.Labels) != 0 {
		t.Errorf("labels = %v, want empty", task.Labels)
	}
	if !hasWarning(task.Warnings, "title: expected string") {
		t.Errorf("warnings = %v, want a title type warning", task.Warnings)
	}
	if !hasWarning(task.Warnings, "priority: expected string") {
		t.Errorf("warnings = %v, want a priority type warning", task.Warnings)
	}
	if !hasWarning(task.Warnings, "labels: expected list of strings") {
		t.Errorf("warnings = %v, want a labels type warning", task.Warnings)
	}
	if !hasWarning(task.Warnings, "order: expected number") {
		t.Errorf("warnings = %v, want an order type warning", task.Warnings)
	}
}

func TestUnknownEnumWarnings(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: X\ntype: chore\npriority: urgent\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	task, ok := tasks.Task("TASK-0001")
	if !ok {
		t.Fatal("TASK-0001 not found")
	}

	if task.Type != "chore" {
		t.Errorf("type = %q, want chore", task.Type)
	}
	if task.Priority != "urgent" {
		t.Errorf("priority = %q, want urgent", task.Priority)
	}
	if !hasWarning(task.Warnings, `type: unknown value "chore"`) {
		t.Errorf("warnings = %v, want an unknown type warning", task.Warnings)
	}
	if !hasWarning(task.Warnings, `priority: unknown value "urgent"`) {
		t.Errorf("warnings = %v, want an unknown priority warning", task.Warnings)
	}
}

func TestBrokenAttachmentIsWarning(t *testing.T) {
	root := t.TempDir()
	dir := writeTask(t, root, StatusTodo, "TASK-0001", "title: X\n", "")
	if err := os.Symlink("missing-target", filepath.Join(dir, "broken.bin")); err != nil {
		t.Skipf("symlink: %v", err)
	}

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload must survive a broken attachment: %v", err)
	}
	task, ok := tasks.Task("TASK-0001")
	if !ok {
		t.Fatal("TASK-0001 not found")
	}
	if len(task.Attachments) != 0 {
		t.Errorf("attachments = %v, want none", task.Attachments)
	}
	if !hasWarning(task.Warnings, "broken.bin") {
		t.Errorf("warnings = %v, want a broken attachment warning", task.Warnings)
	}
}

func TestReturnedTaskDoesNotAliasIndex(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: X\nlabels: [a]\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	first, ok := tasks.Task("TASK-0001")
	if !ok {
		t.Fatal("TASK-0001 not found")
	}
	first.Labels[0] = "mutated"
	first.Warnings = append(first.Warnings, "mutated")

	second, _ := tasks.Task("TASK-0001")
	if second.Labels[0] != "a" {
		t.Errorf("labels leaked through Task: %v", second.Labels)
	}
	if len(second.Warnings) != 0 {
		t.Errorf("warnings leaked through Task: %v", second.Warnings)
	}

	board := tasks.Board()
	board.Columns[StatusTodo][0].Labels[0] = "mutated"

	third, _ := tasks.Task("TASK-0001")
	if third.Labels[0] != "a" {
		t.Errorf("labels leaked through Board: %v", third.Labels)
	}
}

func TestCreateTask(t *testing.T) {
	root := t.TempDir()
	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	created, err := tasks.Create(CreateInput{
		Title:    "New task",
		Type:     "bug",
		Priority: "high",
		Labels:   []string{"a"},
		Body:     "body",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID != "TASK-0001" {
		t.Errorf("id = %q, want TASK-0001", created.ID)
	}
	if created.Status != StatusTodo || created.Type != "bug" || created.Priority != "high" {
		t.Errorf("task = %+v", created)
	}
	if created.Body != "body" {
		t.Errorf("body = %q, want body", created.Body)
	}

	descPath := filepath.Join(root, string(StatusTodo), "TASK-0001", descFileName)
	data, err := os.ReadFile(descPath)
	if err != nil {
		t.Fatalf("read desc.md: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, "title: New task") {
		t.Errorf("missing title:\n%s", text)
	}
	if !strings.Contains(text, "labels: [a]") {
		t.Errorf("missing labels:\n%s", text)
	}
	if !strings.HasSuffix(text, "---\nbody") {
		t.Errorf("missing body:\n%s", text)
	}

	second, err := tasks.Create(CreateInput{Title: "Second"})
	if err != nil {
		t.Fatalf("Create second: %v", err)
	}
	if second.ID != "TASK-0002" {
		t.Errorf("second id = %q, want TASK-0002", second.ID)
	}
	if second.Type != defaultType || second.Priority != defaultPriority {
		t.Errorf("defaults = %q/%q", second.Type, second.Priority)
	}

	if got := len(tasks.Board().Columns[StatusTodo]); got != 2 {
		t.Errorf("todo tasks = %d, want 2", got)
	}
}

func TestCreateValidation(t *testing.T) {
	cases := []CreateInput{
		{Title: ""},
		{Title: "X", Type: "chore"},
		{Title: "X", Priority: "urgent"},
		{Title: "X", Status: "nope"},
	}
	for _, input := range cases {
		tasks := New(t.TempDir())
		if _, err := tasks.Create(input); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("Create(%+v) err = %v, want ErrInvalidInput", input, err)
		}
	}
}

func TestUpdateTask(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: Old\ntype: task\npriority: low\nlabels: [x]\ncreated: 2026-01-01T00:00:00Z\n", "old body")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	before, ok := tasks.Task("TASK-0001")
	if !ok {
		t.Fatal("TASK-0001 not found")
	}

	title := "New"
	priority := "high"
	labels := []string{"y", "z"}
	body := "new body"
	updated, err := tasks.Update("TASK-0001", before.Version, UpdateInput{
		Title:    &title,
		Priority: &priority,
		Labels:   &labels,
		Body:     &body,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Title != "New" || updated.Priority != "high" {
		t.Errorf("task = %+v", updated)
	}
	if updated.Body != "new body" {
		t.Errorf("body = %q", updated.Body)
	}
	if updated.Version == before.Version {
		t.Error("version did not change")
	}

	descPath := filepath.Join(root, string(StatusTodo), "TASK-0001", descFileName)
	data, err := os.ReadFile(descPath)
	if err != nil {
		t.Fatalf("read desc.md: %v", err)
	}
	text := string(data)
	document, parseErr := mdfile.Parse(data)
	if parseErr != nil {
		t.Fatalf("parse written desc.md: %v", parseErr)
	}
	parsedLabels, ok := document.Fields()["labels"].([]any)
	if !ok || len(parsedLabels) != 2 || parsedLabels[0] != "y" || parsedLabels[1] != "z" {
		t.Errorf("labels = %v, want [y z]", document.Fields()["labels"])
	}
	if !strings.HasSuffix(text, "---\nnew body") {
		t.Errorf("body not written:\n%s", text)
	}
	if _, err := os.Stat(descPath + ".tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("temp file left behind: %v", err)
	}
}

func TestUpdatePreservesUnknownFields(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: Old\nparent: TASK-0002\ncustom: keep\n", "body")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	before, _ := tasks.Task("TASK-0001")
	title := "New"
	if _, err := tasks.Update("TASK-0001", before.Version, UpdateInput{Title: &title}); err != nil {
		t.Fatalf("Update: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(root, string(StatusTodo), "TASK-0001", descFileName))
	if err != nil {
		t.Fatalf("read desc.md: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, "parent: TASK-0002") {
		t.Errorf("parent lost:\n%s", text)
	}
	if !strings.Contains(text, "custom: keep") {
		t.Errorf("unknown field lost:\n%s", text)
	}
	if !strings.HasSuffix(text, "---\nbody") {
		t.Errorf("body changed:\n%s", text)
	}
}

func TestUpdateVersionConflict(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: X\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	before, _ := tasks.Task("TASK-0001")

	current, err := tasks.Update("TASK-0001", "stale", UpdateInput{})
	if !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("err = %v, want ErrVersionConflict", err)
	}
	if current.Version != before.Version {
		t.Errorf("current version = %q, want %q", current.Version, before.Version)
	}
}

func TestMoveBetweenStatuses(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: X\norder: 1000\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	moved, err := tasks.Move("TASK-0001", MoveInput{Status: StatusDone})
	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	if moved.Status != StatusDone {
		t.Errorf("status = %q, want done", moved.Status)
	}
	if moved.Order != orderStep {
		t.Errorf("order = %v, want %v", moved.Order, orderStep)
	}

	if _, err := os.Stat(filepath.Join(root, string(StatusTodo), "TASK-0001")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old folder still present: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, string(StatusDone), "TASK-0001", descFileName)); err != nil {
		t.Errorf("new folder missing: %v", err)
	}
	if got := len(tasks.Board().Columns[StatusDone]); got != 1 {
		t.Errorf("done tasks = %d, want 1", got)
	}
}

func TestMoveReorder(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: One\norder: 1000\ncreated: 2026-01-01T00:00:00Z\n", "")
	writeTask(t, root, StatusTodo, "TASK-0002", "title: Two\norder: 2000\ncreated: 2026-01-02T00:00:00Z\n", "")
	writeTask(t, root, StatusTodo, "TASK-0003", "title: Three\norder: 3000\ncreated: 2026-01-03T00:00:00Z\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	if _, err := tasks.Move("TASK-0001", MoveInput{Status: StatusTodo, BeforeID: "TASK-0003"}); err != nil {
		t.Fatalf("Move: %v", err)
	}

	got := taskIDs(tasks.Board().Columns[StatusTodo])
	want := []string{"TASK-0002", "TASK-0003", "TASK-0001"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestMoveInvalidNeighbor(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: One\n", "")
	writeTask(t, root, StatusDone, "TASK-0002", "title: Two\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	if _, err := tasks.Move("TASK-0001", MoveInput{Status: StatusTodo, AfterID: "TASK-0002"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("err = %v, want ErrInvalidInput", err)
	}
}

func TestMoveRenumbersSmallGap(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: One\norder: 1000\ncreated: 2026-01-01T00:00:00Z\n", "")
	writeTask(t, root, StatusTodo, "TASK-0002", "title: Two\norder: 1000.0000001\ncreated: 2026-01-02T00:00:00Z\n", "")
	writeTask(t, root, StatusTodo, "TASK-0003", "title: Three\norder: 3000\ncreated: 2026-01-03T00:00:00Z\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	moved, err := tasks.Move("TASK-0003", MoveInput{Status: StatusTodo, BeforeID: "TASK-0001", AfterID: "TASK-0002"})
	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	if moved.Order != 2000 {
		t.Errorf("moved order = %v, want 2000", moved.Order)
	}

	got := taskIDs(tasks.Board().Columns[StatusTodo])
	want := []string{"TASK-0001", "TASK-0003", "TASK-0002"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("order = %v, want %v", got, want)
	}
	for id, wantOrder := range map[string]float64{"TASK-0001": 1000, "TASK-0003": 2000, "TASK-0002": 3000} {
		task, ok := tasks.Task(id)
		if !ok {
			t.Errorf("%s not found", id)
			continue
		}
		if task.Order != wantOrder {
			t.Errorf("%s order = %v, want %v", id, task.Order, wantOrder)
		}
	}
}

func samplePNG() []byte {
	return append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, make([]byte, 16)...)
}

func TestAddAttachments(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: X\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	names, err := tasks.AddAttachments("TASK-0001", []AttachmentUpload{
		{Name: "My Shot.PNG", Data: samplePNG()},
		{Name: "my shot.png", Data: samplePNG()},
		{Name: "notes.txt", Data: []byte("hello")},
	})
	if err != nil {
		t.Fatalf("AddAttachments: %v", err)
	}
	want := []string{"my-shot.png", "my-shot-2.png", "notes.txt"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("names = %v, want %v", names, want)
	}
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(root, string(StatusTodo), "TASK-0001", name)); err != nil {
			t.Errorf("attachment %q not written: %v", name, err)
		}
	}

	task, ok := tasks.Task("TASK-0001")
	if !ok {
		t.Fatal("TASK-0001 not found")
	}
	if len(task.Attachments) != 3 {
		t.Errorf("attachments = %v, want 3", task.Attachments)
	}
}

func TestAddAttachmentReservedNames(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: X\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	for _, name := range []string{"desc.md", "DESC.MD", "report.tmp", "x.swp", "a..b"} {
		_, err := tasks.AddAttachments("TASK-0001", []AttachmentUpload{{Name: name, Data: []byte("x")}})
		if !errors.Is(err, ErrInvalidInput) {
			t.Errorf("AddAttachments(%q) err = %v, want ErrInvalidInput", name, err)
		}
	}

	task, _ := tasks.Task("TASK-0001")
	if len(task.Attachments) != 0 {
		t.Errorf("attachments = %v, want none", task.Attachments)
	}
}

func TestDeleteAttachment(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: X\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	names, err := tasks.AddAttachments("TASK-0001", []AttachmentUpload{{Name: "photo.png", Data: samplePNG()}})
	if err != nil {
		t.Fatalf("AddAttachments: %v", err)
	}

	if err := tasks.DeleteAttachment("TASK-0001", names[0]); err != nil {
		t.Fatalf("DeleteAttachment: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, string(StatusTodo), "TASK-0001", names[0])); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("attachment still on disk: %v", err)
	}
	task, _ := tasks.Task("TASK-0001")
	if len(task.Attachments) != 0 {
		t.Errorf("attachments = %v, want none", task.Attachments)
	}

	if err := tasks.DeleteAttachment("TASK-0001", names[0]); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete err = %v, want ErrNotFound", err)
	}
	if err := tasks.DeleteAttachment("TASK-0001", descFileName); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("delete desc.md err = %v, want ErrInvalidInput", err)
	}
}

func TestOpenAttachment(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, StatusTodo, "TASK-0001", "title: X\n", "")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	names, err := tasks.AddAttachments("TASK-0001", []AttachmentUpload{{Name: "photo.png", Data: samplePNG()}})
	if err != nil {
		t.Fatalf("AddAttachments: %v", err)
	}

	file, attachment, err := tasks.OpenAttachment("TASK-0001", names[0])
	if err != nil {
		t.Fatalf("OpenAttachment: %v", err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	}()
	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(data, samplePNG()) {
		t.Error("attachment content mismatch")
	}
	if attachment.Mime != "image/png" || !attachment.IsImage {
		t.Errorf("attachment = %+v", attachment)
	}
	if attachment.Size != int64(len(samplePNG())) {
		t.Errorf("size = %d, want %d", attachment.Size, len(samplePNG()))
	}

	if _, _, err := tasks.OpenAttachment("TASK-0001", "../desc.md"); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("traversal err = %v, want ErrInvalidInput", err)
	}
	if _, _, err := tasks.OpenAttachment("TASK-0001", "missing.png"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing err = %v, want ErrNotFound", err)
	}
}

func TestValidID(t *testing.T) {
	valid := []string{"TASK-0001", "TASK-12345"}
	for _, id := range valid {
		if !ValidID(id) {
			t.Errorf("ValidID(%q) = false, want true", id)
		}
	}
	invalid := []string{"", "TASK-1", "task-0001", "TASK-0001x", "../TASK-0001", "TASK-001"}
	for _, id := range invalid {
		if ValidID(id) {
			t.Errorf("ValidID(%q) = true, want false", id)
		}
	}
}

func TestReloadCreatesStatusFolders(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nested", "tasks")

	tasks := New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	for _, status := range statuses() {
		info, err := os.Stat(filepath.Join(root, string(status)))
		if err != nil {
			t.Errorf("status folder %s: %v", status, err)
			continue
		}
		if !info.IsDir() {
			t.Errorf("status folder %s is not a directory", status)
		}
	}
}
