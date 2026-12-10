package store

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

const (
	stagingDirName = "tasktracker-staging"
	stagingDirPerm = 0o700
	// stagingTTL bounds what an abandoned create dialog can leave behind.
	stagingTTL = 24 * time.Hour
)

var uploadTokenPattern = regexp.MustCompile(`^[a-z0-9-]{16,64}$`)

// WithStagingRoot overrides where uploads wait before their task exists.
func WithStagingRoot(path string) Option {
	return func(s *Store) {
		s.stagingRoot = path
	}
}

// ValidUploadToken reports whether token can name a staging folder.
func ValidUploadToken(token string) bool { return uploadTokenPattern.MatchString(token) }

// StageAttachments writes uploads into the staging folder of token and returns
// their final names. Create copies them into the task folder.
func (s *Store) StageAttachments(token string, uploads []AttachmentUpload) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	dir, err := s.stagingDir(token)
	if err != nil {
		return nil, err
	}
	if err := sweepStaging(s.stagingRoot, token); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, stagingDirPerm); err != nil {
		return nil, fmt.Errorf("create staging folder %q: %w", dir, err)
	}
	return writeAttachments(dir, uploads)
}

// DeleteStagedAttachment removes one file from a staging folder.
func (s *Store) DeleteStagedAttachment(token, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	dir, err := s.stagingDir(token)
	if err != nil {
		return err
	}
	if !validAttachmentName(name) {
		return fmt.Errorf("%w: invalid attachment name", ErrInvalidInput)
	}
	path, err := attachmentPath(dir, name)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNotFound
		}
		return fmt.Errorf("delete staged attachment %q: %w", name, err)
	}
	return nil
}

// OpenStagedAttachment opens one staged file and returns its metadata.
func (s *Store) OpenStagedAttachment(token, name string) (io.ReadSeekCloser, Attachment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	dir, err := s.stagingDir(token)
	if err != nil {
		return nil, Attachment{}, err
	}
	if !validAttachmentName(name) {
		return nil, Attachment{}, fmt.Errorf("%w: invalid attachment name", ErrInvalidInput)
	}
	path, err := attachmentPath(dir, name)
	if err != nil {
		return nil, Attachment{}, err
	}
	return openAttachmentFile(path, name)
}

// stagingDir resolves the folder of a staging token and keeps the private
// staging root in place.
func (s *Store) stagingDir(token string) (string, error) {
	if !ValidUploadToken(token) {
		return "", fmt.Errorf("%w: invalid upload token", ErrInvalidInput)
	}
	if err := prepareStagingRoot(s.stagingRoot); err != nil {
		return "", err
	}
	return filepath.Join(s.stagingRoot, token), nil
}

// prepareStagingRoot guards against a symlink planted in a shared temp folder.
func prepareStagingRoot(root string) error {
	if err := os.MkdirAll(root, stagingDirPerm); err != nil {
		return fmt.Errorf("create staging root %q: %w", root, err)
	}
	info, err := os.Lstat(root)
	if err != nil {
		return fmt.Errorf("stat staging root %q: %w", root, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("staging root %q is not a directory", root)
	}
	if info.Mode().Perm() != stagingDirPerm {
		if err := os.Chmod(root, stagingDirPerm); err != nil {
			return fmt.Errorf("chmod staging root %q: %w", root, err)
		}
	}
	return nil
}

func sweepStaging(root, keep string) error {
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read staging root %q: %w", root, err)
	}
	cutoff := time.Now().Add(-stagingTTL)
	for _, entry := range entries {
		// The folder of the current upload is never stale to its own dialog.
		if entry.Name() == keep {
			continue
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("stat staging folder %q: %w", entry.Name(), err)
		}
		if info.ModTime().After(cutoff) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(root, entry.Name())); err != nil {
			return fmt.Errorf("remove stale staging folder %q: %w", entry.Name(), err)
		}
	}
	return nil
}

// copyStagedFiles copies the staged uploads into a new task folder. Staging is
// left intact so a failed create can be retried.
func copyStagedFiles(stagedDir, taskDir string) error {
	entries, err := os.ReadDir(stagedDir)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: staged uploads expired", ErrInvalidInput)
	}
	if err != nil {
		return fmt.Errorf("read staged uploads %q: %w", stagedDir, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !validAttachmentName(name) {
			return fmt.Errorf("%w: invalid staged attachment %q", ErrInvalidInput, name)
		}
		data, err := os.ReadFile(filepath.Join(stagedDir, name))
		if err != nil {
			return fmt.Errorf("read staged attachment %q: %w", name, err)
		}
		path, err := attachmentPath(taskDir, name)
		if err != nil {
			return err
		}
		if err := writeFileAtomic(path, data); err != nil {
			return err
		}
	}
	return nil
}

// discardStaging removes a consumed staging folder. The sweep picks up a
// leftover folder later, so a removal failure is logged rather than fatal.
func discardStaging(dir string) {
	if err := os.RemoveAll(dir); err != nil {
		slog.Warn("remove staging folder", "path", dir, "error", err)
	}
}
