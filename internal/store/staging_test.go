package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const testUploadToken = "0123456789abcdef0123456789abcdef"

func newStagingStore(t *testing.T) (*Store, string) {
	t.Helper()
	staging := t.TempDir()
	tasks := New(t.TempDir(), WithStagingRoot(staging))
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	return tasks, staging
}

func TestStageAttachmentsWritesFiles(t *testing.T) {
	tasks, staging := newStagingStore(t)

	names, err := tasks.StageAttachments(testUploadToken, []AttachmentUpload{
		{Name: "My Shot.PNG", Data: []byte("png")},
		{Name: "My Shot.PNG", Data: []byte("png2")},
	})
	if err != nil {
		t.Fatalf("StageAttachments: %v", err)
	}
	if len(names) != 2 || names[0] != "my-shot.png" || names[1] != "my-shot-2.png" {
		t.Fatalf("names = %v, want [my-shot.png my-shot-2.png]", names)
	}
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(staging, testUploadToken, name)); err != nil {
			t.Errorf("staged %q: %v", name, err)
		}
	}
}

func TestCreateCopiesStagedAttachments(t *testing.T) {
	tasks, staging := newStagingStore(t)
	if _, err := tasks.StageAttachments(testUploadToken, []AttachmentUpload{{Name: "shot.png", Data: []byte("png")}}); err != nil {
		t.Fatalf("StageAttachments: %v", err)
	}

	task, err := tasks.Create(CreateInput{Title: "With file", Body: "![](shot.png)", Staged: testUploadToken})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if len(task.Attachments) != 1 || task.Attachments[0].Name != "shot.png" {
		t.Fatalf("attachments = %+v, want shot.png", task.Attachments)
	}
	if _, err := os.Stat(filepath.Join(staging, testUploadToken)); !os.IsNotExist(err) {
		t.Errorf("staging folder survived the create: %v", err)
	}
}

func TestCreateWithoutStagedUploadsFails(t *testing.T) {
	tasks, _ := newStagingStore(t)

	if _, err := tasks.Create(CreateInput{Title: "Lost", Staged: testUploadToken}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("err = %v, want ErrInvalidInput", err)
	}
	if got := tasks.Board().Columns[StatusTodo]; len(got) != 0 {
		t.Errorf("task folder left behind: %+v", got)
	}
}

func TestStageAttachmentsRejectsInvalidToken(t *testing.T) {
	tasks, _ := newStagingStore(t)

	for _, token := range []string{"", "short", "../escape", "UPPER0123456789abcdef", "with/slash000000000"} {
		if _, err := tasks.StageAttachments(token, []AttachmentUpload{{Name: "a.png", Data: []byte("x")}}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("token %q: err = %v, want ErrInvalidInput", token, err)
		}
	}
}

func TestSweepKeepsActiveStaging(t *testing.T) {
	tasks, staging := newStagingStore(t)
	if _, err := tasks.StageAttachments(testUploadToken, []AttachmentUpload{{Name: "old.png", Data: []byte("x")}}); err != nil {
		t.Fatalf("StageAttachments: %v", err)
	}
	dir := filepath.Join(staging, testUploadToken)
	old := time.Now().Add(-2 * stagingTTL)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatalf("age staging folder: %v", err)
	}

	if _, err := tasks.StageAttachments(testUploadToken, []AttachmentUpload{{Name: "new.png", Data: []byte("y")}}); err != nil {
		t.Fatalf("second StageAttachments: %v", err)
	}
	for _, name := range []string{"old.png", "new.png"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("staged %q is gone: %v", name, err)
		}
	}
}

func TestSweepRemovesStaleStaging(t *testing.T) {
	tasks, staging := newStagingStore(t)
	stale := filepath.Join(staging, "ffffffffffffffff")
	if err := os.MkdirAll(stale, stagingDirPerm); err != nil {
		t.Fatalf("create stale folder: %v", err)
	}
	old := time.Now().Add(-2 * stagingTTL)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatalf("age staging folder: %v", err)
	}

	if _, err := tasks.StageAttachments(testUploadToken, []AttachmentUpload{{Name: "a.png", Data: []byte("x")}}); err != nil {
		t.Fatalf("StageAttachments: %v", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale staging folder survived: %v", err)
	}
	if _, err := os.Stat(filepath.Join(staging, testUploadToken)); err != nil {
		t.Errorf("fresh staging folder is gone: %v", err)
	}
}
