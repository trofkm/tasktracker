package app

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"tasktracker/internal/store"
)

const (
	agentBlockStart = "<!-- tasktracker:start -->"
	agentBlockEnd   = "<!-- tasktracker:end -->"
	agentFilePerm   = 0o644
	rootPlaceholder = "{{root}}"
	// Go raw strings cannot hold a backtick, so the template writes ~ and
	// agentBlock swaps it for inline code markers.
	backtickPlaceholder = "~"
)

// ErrBrokenAgentBlock reports an AGENTS.md with only one of the tasktracker
// markers.
var ErrBrokenAgentBlock = errors.New("AGENTS.md has an incomplete tasktracker block")

const agentBlockTemplate = `## Tasks

Tasks live in ~{{root}}/~. Status = folder: ~backlog~, ~todo~, ~in-progress~, ~done~, ~postponed~.
Each task is a ~TASK-NNNN/~ folder with ~desc.md~ (YAML frontmatter + markdown) and attachments.

- Find tasks: ~ls {{root}}/todo~.
- Take only unblocked tasks: every ID in a task's ~blockedBy~ must be in ~{{root}}/done/~.
- ~parent: TASK-NNNN~ means this is a subtask. Read the parent to understand the context.
- If a task needs preparatory work, create a subtask (~parent~) or a blocking task and add its ID to ~blockedBy~.
- Read a task: ~desc.md~ and every image in its folder. Screenshots matter; open them.
- Taking a task: ~mv {{root}}/todo/TASK-NNNN {{root}}/in-progress/~.
- Finished: move it to ~done/~ and append an ~## Agent notes~ section to ~desc.md~ with what was done.
- Found a new problem: create ~{{root}}/todo/TASK-NNNN/desc.md~, where NNNN = the highest number + 1.
- Do not change the ~order~ field and do not rename attachment files.
- Do not move tasks to ~postponed/~ without a human request.
`

// Init creates the task tree and writes the agent block into agentFile.
func Init(root, agentFile string) error {
	tasks := store.New(root)
	if err := tasks.Reload(); err != nil {
		return fmt.Errorf("prepare task tree: %w", err)
	}

	if err := writeAgentBlock(agentFile, agentBlock(root)); err != nil {
		return err
	}
	slog.Info("task tree initialized", "root", root, "agents", agentFile)
	return nil
}

func agentBlock(root string) string {
	body := strings.NewReplacer(
		rootPlaceholder, displayRoot(root),
		backtickPlaceholder, "`",
	).Replace(agentBlockTemplate)
	return agentBlockStart + "\n" + body + agentBlockEnd
}

func writeAgentBlock(path, block string) error {
	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read %s: %w", path, err)
	}

	merged, err := mergeAgentBlock(string(existing), block)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if merged == string(existing) {
		return nil
	}
	if err := writeFileAtomic(path, []byte(merged), agentFilePerm); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// writeFileAtomic replaces the file through a synced temp file so a crash never
// leaves a truncated AGENTS.md behind.
func writeFileAtomic(path string, data []byte, perm os.FileMode) (err error) {
	tmp := path + ".tmp"
	file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return fmt.Errorf("create %s: %w", tmp, err)
	}

	closed := false
	defer func() {
		if !closed {
			if closeErr := file.Close(); closeErr != nil && err == nil {
				err = fmt.Errorf("close %s: %w", tmp, closeErr)
			}
		}
		if err != nil {
			if removeErr := os.Remove(tmp); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("remove %s: %w", tmp, removeErr))
			}
		}
	}()

	if _, err := file.Write(data); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync %s: %w", tmp, err)
	}
	closed = true
	if err := file.Close(); err != nil {
		return fmt.Errorf("close %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename %s: %w", tmp, err)
	}
	return nil
}

// mergeAgentBlock replaces the marked block, appends a missing one, and leaves
// the rest of the file alone. Markers count only as whole lines.
func mergeAgentBlock(existing, block string) (string, error) {
	startLine, startEnd, startOK := findMarkerLine(existing, agentBlockStart)
	endLine, endEnd, endOK := findMarkerLine(existing, agentBlockEnd)
	switch {
	case startOK && endOK && endLine > startEnd:
		return existing[:startLine] + block + existing[endEnd:], nil
	case !startOK && !endOK:
		switch {
		case existing == "":
			return block + "\n", nil
		case strings.HasSuffix(existing, "\n"):
			return existing + "\n" + block + "\n", nil
		default:
			return existing + "\n\n" + block + "\n", nil
		}
	default:
		return "", ErrBrokenAgentBlock
	}
}

// findMarkerLine returns the byte range of the first line that contains only
// marker and the line's position, ignoring surrounding whitespace.
func findMarkerLine(content, marker string) (lineStart, lineEnd int, ok bool) {
	for offset := 0; offset <= len(content); {
		next := strings.IndexByte(content[offset:], '\n')
		end := len(content)
		if next >= 0 {
			end = offset + next
		}
		if strings.TrimSpace(content[offset:end]) == marker {
			return offset, end, true
		}
		if next < 0 {
			break
		}
		offset = end + 1
	}
	return 0, 0, false
}

// displayRoot formats the task root the way the agent sees it: relative to the
// project and with forward slashes.
func displayRoot(root string) string {
	cleaned := filepath.ToSlash(filepath.Clean(root))
	cleaned = strings.TrimPrefix(cleaned, "./")
	if cleaned == "" {
		return "."
	}
	return cleaned
}
