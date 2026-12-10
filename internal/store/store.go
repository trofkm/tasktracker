// Package store owns the task index and every filesystem mutation of the task tree.
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"tasktracker/internal/mdfile"
)

// Status is a task column: the folder name, never stored in desc.md.
type Status string

const (
	StatusBacklog    Status = "backlog"
	StatusTodo       Status = "todo"
	StatusInProgress Status = "in-progress"
	StatusDone       Status = "done"
	StatusPostponed  Status = "postponed"
)

const (
	typeBug     = "bug"
	typeFeature = "feature"
	typeTask    = "task"

	priorityLow      = "low"
	priorityMedium   = "medium"
	priorityHigh     = "high"
	priorityCritical = "critical"

	defaultType     = typeTask
	defaultPriority = priorityMedium
	descFileName    = "desc.md"
	dirPerm         = 0o755
	mimeSniffLen    = 512
	idPrefix        = "TASK-"
)

type Task struct {
	ID          string         `json:"id"`
	Status      Status         `json:"status"`
	Title       string         `json:"title"`
	Type        string         `json:"type"`
	Priority    string         `json:"priority"`
	Labels      []string       `json:"labels"`
	Created     time.Time      `json:"created"`
	Updated     time.Time      `json:"updated"`
	Order       float64        `json:"order"`
	Parent      string         `json:"parent,omitempty"`
	BlockedBy   []string       `json:"blockedBy"`
	Blocks      []string       `json:"blocks"`
	Children    []string       `json:"children"`
	Blocked     bool           `json:"blocked"`
	Progress    *Progress      `json:"progress,omitempty"`
	Body        string         `json:"body,omitempty"`
	Attachments []Attachment   `json:"attachments"`
	Extra       map[string]any `json:"-"`
	Version     string         `json:"version"`
	Warnings    []string       `json:"warnings,omitempty"`

	// HasOrder reports whether desc.md carries an explicit order; unordered
	// tasks sort last within a column.
	HasOrder bool `json:"hasOrder"`
}

// Progress counts finished direct subtasks of a parent.
type Progress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// Attachment is a file stored next to desc.md.
type Attachment struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	Mime    string    `json:"mime"`
	IsImage bool      `json:"isImage"`
	ModTime time.Time `json:"modTime"`
}

// Board is the grouped view of every task, without bodies.
type Board struct {
	Columns  map[Status][]Task `json:"columns"`
	Warnings []string          `json:"warnings,omitempty"`
	// Root is the task tree path as configured, with forward slashes.
	Root string `json:"root"`
}

var (
	idPattern = regexp.MustCompile("^" + regexp.QuoteMeta(idPrefix) + `\d{4,}$`)
	// errNoDesc marks a folder without its mandatory file.
	errNoDesc = errors.New(descFileName + " is missing")
)

// ValidID reports whether id matches the on-disk task folder format.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// Store holds the task index. The mutex guards the index and every write.
type Store struct {
	root        string
	stagingRoot string

	mu       sync.RWMutex
	byID     map[string][]*Task
	byStatus map[Status][]*Task
	warnings []string
	onChange func([]Change)
}

// New returns an empty store rooted at root.
func New(root string, options ...Option) *Store {
	store := &Store{root: root, stagingRoot: filepath.Join(os.TempDir(), stagingDirName)}
	for _, option := range options {
		option(store)
	}
	return store
}

// Reload rebuilds the index from a full scan of the task tree.
func (s *Store) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reload()
}

// Board returns every task grouped by status, sorted, without bodies.
func (s *Store) Board() Board {
	s.mu.RLock()
	defer s.mu.RUnlock()

	board := Board{
		Columns:  make(map[Status][]Task, len(s.byStatus)),
		Warnings: append([]string(nil), s.warnings...),
		Root:     filepath.ToSlash(filepath.Clean(s.root)),
	}
	for _, status := range statuses() {
		tasks := s.byStatus[status]
		copies := make([]Task, 0, len(tasks))
		for _, task := range tasks {
			clone := cloneTask(task)
			clone.Body = ""
			copies = append(copies, clone)
		}
		board.Columns[status] = copies
	}
	return board
}

// Task returns one task with its body.
func (s *Store) Task(id string) (Task, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	tasks := s.byID[id]
	if len(tasks) == 0 {
		return Task{}, false
	}
	return cloneTask(tasks[0]), true
}

func (s *Store) reload() error {
	warnings := make([]string, 0)
	warn := func(format string, args ...any) {
		warnings = append(warnings, fmt.Sprintf(format, args...))
	}

	for _, status := range statuses() {
		dir := filepath.Join(s.root, string(status))
		if err := os.MkdirAll(dir, dirPerm); err != nil {
			return fmt.Errorf("create status folder %q: %w", status, err)
		}
	}

	byID := make(map[string][]*Task)
	byStatus := make(map[Status][]*Task)

	for _, status := range statuses() {
		dir := filepath.Join(s.root, string(status))
		entries, err := os.ReadDir(dir)
		if err != nil {
			return fmt.Errorf("read status folder %q: %w", status, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if !entry.IsDir() || strings.HasPrefix(name, ".") {
				continue
			}
			if !ValidID(name) {
				warn("ignored folder %s/%s: expected TASK-NNNN", status, name)
				continue
			}
			task, err := loadTask(dir, status, name)
			switch {
			case errors.Is(err, errNoDesc):
				warn("%s/%s: %v", status, name, err)
				continue
			case errors.Is(err, fs.ErrNotExist):
				// The folder vanished between ReadDir and the read.
				continue
			case err != nil:
				return err
			}
			byID[task.ID] = append(byID[task.ID], task)
			byStatus[status] = append(byStatus[status], task)
		}
	}

	if err := collectUnknownRootFolders(s.root, warn); err != nil {
		return err
	}

	for id, duplicates := range byID {
		if len(duplicates) < 2 {
			continue
		}
		for _, task := range duplicates {
			task.Warnings = append(task.Warnings, fmt.Sprintf("duplicate task id %s in multiple columns", id))
		}
	}

	applyRelations(byID)

	for _, column := range byStatus {
		sort.SliceStable(column, func(i, j int) bool { return less(column[i], column[j]) })
	}

	var changes []Change
	warningsChanged := !slices.Equal(s.warnings, warnings)
	if s.onChange != nil {
		changes = diffIndex(s.byID, byID)
		if warningsChanged {
			changes = append(changes, Change{Kind: ChangeBoard})
		}
	}

	s.byID = byID
	s.byStatus = byStatus
	s.warnings = warnings

	if len(changes) > 0 {
		s.onChange(changes)
	}
	return nil
}

func collectUnknownRootFolders(root string, warn func(string, ...any)) error {
	known := make(map[string]bool)
	for _, status := range statuses() {
		known[string(status)] = true
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return fmt.Errorf("read task root %q: %w", root, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") || known[name] {
			continue
		}
		warn("ignored folder at task root: %s", name)
	}
	return nil
}

func loadTask(statusDir string, status Status, id string) (*Task, error) {
	dir := filepath.Join(statusDir, id)
	task := &Task{
		ID:          id,
		Status:      status,
		Title:       id,
		Type:        defaultType,
		Priority:    defaultPriority,
		Labels:      []string{},
		BlockedBy:   []string{},
		Blocks:      []string{},
		Children:    []string{},
		Attachments: []Attachment{},
		Extra:       map[string]any{},
	}

	descPath := filepath.Join(dir, descFileName)
	data, err := os.ReadFile(descPath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, errNoDesc
	case err != nil:
		return nil, fmt.Errorf("read %q: %w", descPath, err)
	default:
		info, statErr := os.Stat(descPath)
		if statErr != nil {
			return nil, fmt.Errorf("stat %q: %w", descPath, statErr)
		}
		task.Created = info.ModTime()
		task.Updated = info.ModTime()
		task.Version = hashBytes(data)

		document, parseErr := mdfile.Parse(data)
		task.Body = document.Body()
		if parseErr != nil {
			task.Warnings = append(task.Warnings, parseErr.Error())
		} else {
			applyFrontmatter(task, document.Fields())
		}
	}

	attachments, attachmentWarnings, err := listAttachments(dir)
	if err != nil {
		return nil, err
	}
	task.Attachments = attachments
	task.Warnings = append(task.Warnings, attachmentWarnings...)
	return task, nil
}

func applyFrontmatter(task *Task, fields map[string]any) {
	if title := stringField(task, fields, "title"); title != "" {
		task.Title = title
	}
	if taskType := stringField(task, fields, "type"); taskType != "" {
		task.Type = taskType
		if !validType(taskType) {
			task.Warnings = append(task.Warnings, fmt.Sprintf("type: unknown value %q", taskType))
		}
	}
	if priority := stringField(task, fields, "priority"); priority != "" {
		task.Priority = priority
		if !validPriority(priority) {
			task.Warnings = append(task.Warnings, fmt.Sprintf("priority: unknown value %q", priority))
		}
	}
	task.Labels = stringsField(task, fields, "labels")
	task.Parent = stringField(task, fields, "parent")
	task.BlockedBy = stringsField(task, fields, "blockedBy")

	if created, ok := timeField(task, fields, "created"); ok {
		task.Created = created
	}
	if updated, ok := timeField(task, fields, "updated"); ok {
		task.Updated = updated
	}
	if order, ok := floatField(task, fields, "order"); ok {
		task.Order = order
		task.HasOrder = true
	}

	extra := make(map[string]any)
	for key, value := range fields {
		if !isKnownField(key) {
			extra[key] = value
		}
	}
	task.Extra = extra
}

func isKnownField(key string) bool {
	switch key {
	case "title", "type", "priority", "labels", "created", "updated", "order", "parent", "blockedBy":
		return true
	}
	return false
}

func validType(value string) bool {
	switch value {
	case typeBug, typeFeature, typeTask:
		return true
	}
	return false
}

func validPriority(value string) bool {
	switch value {
	case priorityLow, priorityMedium, priorityHigh, priorityCritical:
		return true
	}
	return false
}

func stringField(task *Task, fields map[string]any, key string) string {
	value, ok := fields[key]
	if !ok || value == nil {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		task.Warnings = append(task.Warnings, fmt.Sprintf("%s: expected string, got %T", key, value))
		return ""
	}
	return text
}

func stringsField(task *Task, fields map[string]any, key string) []string {
	value, ok := fields[key]
	if !ok || value == nil {
		return []string{}
	}
	switch typed := value.(type) {
	case []any:
		out := make([]string, 0, len(typed))
		for index, item := range typed {
			text, ok := item.(string)
			if !ok {
				task.Warnings = append(task.Warnings, fmt.Sprintf("%s[%d]: expected string, got %T", key, index, item))
				continue
			}
			out = append(out, text)
		}
		return out
	case []string:
		return append([]string(nil), typed...)
	default:
		task.Warnings = append(task.Warnings, fmt.Sprintf("%s: expected list of strings, got %T", key, value))
		return []string{}
	}
}

func timeField(task *Task, fields map[string]any, key string) (time.Time, bool) {
	value, ok := fields[key]
	if !ok || value == nil {
		return time.Time{}, false
	}
	switch typed := value.(type) {
	case time.Time:
		return typed, true
	case string:
		parsed, err := time.Parse(time.RFC3339, typed)
		if err != nil {
			task.Warnings = append(task.Warnings, fmt.Sprintf("%s: expected RFC 3339 timestamp, got %q", key, typed))
			return time.Time{}, false
		}
		return parsed, true
	default:
		task.Warnings = append(task.Warnings, fmt.Sprintf("%s: expected timestamp, got %T", key, value))
		return time.Time{}, false
	}
}

func floatField(task *Task, fields map[string]any, key string) (float64, bool) {
	value, ok := fields[key]
	if !ok || value == nil {
		return 0, false
	}
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	default:
		task.Warnings = append(task.Warnings, fmt.Sprintf("%s: expected number, got %T", key, value))
		return 0, false
	}
}

func cloneTask(task *Task) Task {
	clone := *task
	clone.Labels = cloneStrings(task.Labels)
	clone.BlockedBy = cloneStrings(task.BlockedBy)
	clone.Blocks = cloneStrings(task.Blocks)
	clone.Children = cloneStrings(task.Children)
	clone.Warnings = cloneStrings(task.Warnings)
	clone.Attachments = cloneAttachments(task.Attachments)
	clone.Extra = cloneExtra(task.Extra)
	if task.Progress != nil {
		progress := *task.Progress
		clone.Progress = &progress
	}
	return clone
}

func cloneStrings(values []string) []string {
	out := make([]string, len(values))
	copy(out, values)
	return out
}

func cloneAttachments(values []Attachment) []Attachment {
	out := make([]Attachment, len(values))
	copy(out, values)
	return out
}

func cloneExtra(values map[string]any) map[string]any {
	if values == nil {
		return nil
	}
	out := make(map[string]any, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

func listAttachments(dir string) ([]Attachment, []string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("read task folder %q: %w", dir, err)
	}

	attachments := make([]Attachment, 0)
	warnings := make([]string, 0)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || name == descFileName || IsTransient(name) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("attachment %q: %v", name, err))
			continue
		}
		mime, isImage, err := detectMIME(filepath.Join(dir, name))
		if err != nil {
			warnings = append(warnings, err.Error())
			continue
		}
		attachments = append(attachments, Attachment{
			Name:    name,
			Size:    info.Size(),
			Mime:    mime,
			IsImage: isImage,
			ModTime: info.ModTime(),
		})
	}
	sort.Slice(attachments, func(i, j int) bool { return attachments[i].Name < attachments[j].Name })
	return attachments, warnings, nil
}

func detectMIME(path string) (mime string, isImage bool, err error) {
	file, err := os.Open(path)
	if err != nil {
		return "", false, fmt.Errorf("open attachment %q: %w", path, err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("close attachment %q: %w", path, closeErr)
		}
	}()

	head := make([]byte, mimeSniffLen)
	n, err := file.Read(head)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", false, fmt.Errorf("read attachment %q: %w", path, err)
	}
	mime = http.DetectContentType(head[:n])
	return mime, strings.HasPrefix(mime, "image/"), nil
}

// IsTransient reports whether a file name is editor or write noise.
func IsTransient(name string) bool {
	return strings.HasPrefix(name, ".") ||
		strings.HasPrefix(name, "~") ||
		strings.HasSuffix(name, ".tmp") ||
		strings.HasSuffix(name, ".swp")
}

func less(a, b *Task) bool {
	if a.HasOrder != b.HasOrder {
		return a.HasOrder
	}
	if a.HasOrder && a.Order != b.Order {
		return a.Order < b.Order
	}
	if !a.Created.Equal(b.Created) {
		return a.Created.Before(b.Created)
	}
	return a.ID < b.ID
}

func statuses() []Status {
	return []Status{StatusBacklog, StatusTodo, StatusInProgress, StatusDone, StatusPostponed}
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// CreateInput is the payload for a new task.
type CreateInput struct {
	Title     string
	Type      string
	Priority  string
	Labels    []string
	Body      string
	Status    Status
	Parent    string
	BlockedBy []string
	// Staged is an upload token whose files move into the new task folder.
	Staged string
}

// UpdateInput carries only the fields a PATCH wants to change.
type UpdateInput struct {
	Title     *string
	Type      *string
	Priority  *string
	Labels    *[]string
	Body      *string
	Parent    *string
	BlockedBy *[]string
}

// MoveInput places a task in a status column between two neighbours.
type MoveInput struct {
	Status   Status
	BeforeID string
	AfterID  string
}

var (
	ErrNotFound        = errors.New("task not found")
	ErrVersionConflict = errors.New("version conflict")
	ErrConflict        = errors.New("task conflict")
	ErrInvalidInput    = errors.New("invalid input")
	ErrCycle           = errors.New("relation cycle")
)

const (
	orderStep         = 1000.0
	minOrderGap       = 1e-6
	filePerm          = 0o644
	maxAttachmentName = 200
)

// ValidStatus reports whether status is one of the four columns.
func ValidStatus(status Status) bool {
	switch status {
	case StatusBacklog, StatusTodo, StatusInProgress, StatusDone, StatusPostponed:
		return true
	}
	return false
}

// Create allocates an ID, writes a new task folder, and returns the stored task.
func (s *Store) Create(input CreateInput) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reload(); err != nil {
		return Task{}, err
	}

	status := input.Status
	if status == "" {
		status = StatusTodo
	}
	if !ValidStatus(status) {
		return Task{}, fmt.Errorf("%w: unknown status %q", ErrInvalidInput, status)
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return Task{}, fmt.Errorf("%w: title is required", ErrInvalidInput)
	}
	taskType, err := normalizeType(input.Type)
	if err != nil {
		return Task{}, err
	}
	priority, err := normalizePriority(input.Priority)
	if err != nil {
		return Task{}, err
	}
	labels := input.Labels
	if labels == nil {
		labels = []string{}
	}
	parent := strings.TrimSpace(input.Parent)
	blockedBy := normalizeReferences(input.BlockedBy)
	if err := s.validateReferences(parent, blockedBy); err != nil {
		return Task{}, err
	}

	statusDir := filepath.Join(s.root, string(status))
	if err := os.MkdirAll(statusDir, dirPerm); err != nil {
		return Task{}, fmt.Errorf("create status folder %q: %w", status, err)
	}

	order := orderStep
	if last, ok := s.maxOrder(status); ok {
		order = last + orderStep
	}
	now := time.Now().Truncate(time.Second)

	id, dir, err := createTaskFolder(statusDir, s.maxIDNumber()+1)
	if err != nil {
		return Task{}, err
	}
	data, err := buildNewDocument(newDocument{
		title:     title,
		taskType:  taskType,
		priority:  priority,
		labels:    labels,
		parent:    parent,
		blockedBy: blockedBy,
		body:      input.Body,
		created:   now,
		order:     order,
	})
	if err != nil {
		return Task{}, cleanupFolder(dir, err)
	}
	stagedDir := ""
	if input.Staged != "" {
		resolved, err := s.stagingDir(input.Staged)
		if err != nil {
			return Task{}, cleanupFolder(dir, err)
		}
		if err := copyStagedFiles(resolved, dir); err != nil {
			return Task{}, cleanupFolder(dir, err)
		}
		stagedDir = resolved
	}
	if err := writeFileAtomic(filepath.Join(dir, descFileName), data); err != nil {
		return Task{}, cleanupFolder(dir, err)
	}
	if stagedDir != "" {
		discardStaging(stagedDir)
	}

	if err := s.reload(); err != nil {
		return Task{}, err
	}
	created, err := s.currentTask(id)
	if err != nil {
		return Task{}, err
	}
	return cloneTask(created), nil
}

// Update rewrites desc.md when version matches the current hash; on a mismatch
// it returns ErrVersionConflict together with the current task.
func (s *Store) Update(id, version string, input UpdateInput) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reload(); err != nil {
		return Task{}, err
	}
	current, err := s.currentTask(id)
	if err != nil {
		return Task{}, err
	}
	if version != current.Version {
		return cloneTask(current), ErrVersionConflict
	}

	if input.Parent != nil {
		parent := strings.TrimSpace(*input.Parent)
		input.Parent = &parent
	}
	if input.BlockedBy != nil {
		blockedBy := normalizeReferences(*input.BlockedBy)
		input.BlockedBy = &blockedBy
	}
	if err := s.validateRelations(current, input.Parent, input.BlockedBy); err != nil {
		return Task{}, err
	}

	descPath := filepath.Join(s.taskDir(current), descFileName)
	data, err := os.ReadFile(descPath)
	if err != nil {
		return Task{}, fmt.Errorf("read %q: %w", descPath, err)
	}
	document, err := mdfile.Parse(data)
	if err != nil {
		return Task{}, fmt.Errorf("%w: %s has invalid frontmatter: %v", ErrConflict, id, err)
	}

	if input.Title != nil {
		title := strings.TrimSpace(*input.Title)
		if title == "" {
			return Task{}, fmt.Errorf("%w: title is required", ErrInvalidInput)
		}
		if err := document.Set("title", title); err != nil {
			return Task{}, fmt.Errorf("set title: %w", err)
		}
	}
	if input.Type != nil {
		taskType, err := normalizeType(*input.Type)
		if err != nil {
			return Task{}, err
		}
		if err := document.Set("type", taskType); err != nil {
			return Task{}, fmt.Errorf("set type: %w", err)
		}
	}
	if input.Priority != nil {
		priority, err := normalizePriority(*input.Priority)
		if err != nil {
			return Task{}, err
		}
		if err := document.Set("priority", priority); err != nil {
			return Task{}, fmt.Errorf("set priority: %w", err)
		}
	}
	if input.Labels != nil {
		labels := *input.Labels
		if labels == nil {
			labels = []string{}
		}
		if err := document.Set("labels", labels); err != nil {
			return Task{}, fmt.Errorf("set labels: %w", err)
		}
	}
	if input.Parent != nil {
		if *input.Parent == "" {
			document.Delete("parent")
		} else if err := document.Set("parent", *input.Parent); err != nil {
			return Task{}, fmt.Errorf("set parent: %w", err)
		}
	}
	if input.BlockedBy != nil {
		if len(*input.BlockedBy) == 0 {
			document.Delete("blockedBy")
		} else if err := document.Set("blockedBy", *input.BlockedBy); err != nil {
			return Task{}, fmt.Errorf("set blockedBy: %w", err)
		}
	}
	if input.Body != nil {
		document.SetBody(*input.Body)
	}
	if err := document.Set("created", current.Created); err != nil {
		return Task{}, fmt.Errorf("set created: %w", err)
	}
	if err := document.Set("updated", time.Now().Truncate(time.Second)); err != nil {
		return Task{}, fmt.Errorf("set updated: %w", err)
	}

	out, err := document.Marshal()
	if err != nil {
		return Task{}, fmt.Errorf("marshal desc.md: %w", err)
	}
	if err := writeFileAtomic(descPath, out); err != nil {
		return Task{}, fmt.Errorf("write desc.md: %w", err)
	}

	if err := s.reload(); err != nil {
		return Task{}, err
	}
	updated, err := s.currentTask(id)
	if err != nil {
		return Task{}, err
	}
	return cloneTask(updated), nil
}

// Move renames the task folder to the destination status and assigns order.
func (s *Store) Move(id string, input MoveInput) (result Task, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reload(); err != nil {
		return Task{}, err
	}
	current, err := s.currentTask(id)
	if err != nil {
		return Task{}, err
	}
	if !ValidStatus(input.Status) {
		return Task{}, fmt.Errorf("%w: unknown status %q", ErrInvalidInput, input.Status)
	}

	destination := make([]*Task, 0, len(s.byStatus[input.Status]))
	for _, task := range s.byStatus[input.Status] {
		if task == current {
			continue
		}
		destination = append(destination, task)
	}
	index, err := insertionIndex(destination, input.BeforeID, input.AfterID)
	if err != nil {
		return Task{}, err
	}

	finalOrder := make([]*Task, 0, len(destination)+1)
	finalOrder = append(finalOrder, destination[:index]...)
	finalOrder = append(finalOrder, current)
	finalOrder = append(finalOrder, destination[index:]...)
	order, renumber := computeOrder(finalOrder, index)

	toValidate := finalOrder
	if !renumber {
		toValidate = []*Task{current}
	}
	if err := s.ensureEditable(toValidate); err != nil {
		return Task{}, err
	}

	var oldDir, newDir string
	renamed := false
	ordersWritten := false
	defer func() {
		if err == nil {
			return
		}
		if renamed && !ordersWritten {
			if rollbackErr := os.Rename(newDir, oldDir); rollbackErr != nil {
				err = errors.Join(err, fmt.Errorf("rollback move: %w", rollbackErr))
			}
		}
		if reloadErr := s.reload(); reloadErr != nil {
			err = errors.Join(err, fmt.Errorf("reload after failed move: %w", reloadErr))
		}
	}()

	if input.Status != current.Status {
		if err := os.MkdirAll(filepath.Join(s.root, string(input.Status)), dirPerm); err != nil {
			return Task{}, fmt.Errorf("create status folder %q: %w", input.Status, err)
		}
		oldDir = s.taskDir(current)
		newDir = filepath.Join(s.root, string(input.Status), current.ID)
		if _, statErr := os.Stat(newDir); statErr == nil {
			return Task{}, fmt.Errorf("%w: destination %q already exists", ErrConflict, newDir)
		} else if !errors.Is(statErr, fs.ErrNotExist) {
			return Task{}, fmt.Errorf("stat destination %q: %w", newDir, statErr)
		}
		if err := os.Rename(oldDir, newDir); err != nil {
			return Task{}, fmt.Errorf("move task folder: %w", err)
		}
		renamed = true
	}

	// The in-memory task keeps its old status so the index diff sees the move.
	// Orders are written through the destination folder instead.
	if renumber {
		for position, task := range finalOrder {
			if err := s.writeOrder(task.ID, input.Status, float64(position+1)*orderStep); err != nil {
				return Task{}, err
			}
		}
	} else if err := s.writeOrder(current.ID, input.Status, order); err != nil {
		return Task{}, err
	}
	ordersWritten = true

	if err := s.reload(); err != nil {
		return Task{}, err
	}
	moved, lookupErr := s.currentTask(id)
	if lookupErr != nil {
		return Task{}, lookupErr
	}
	result = cloneTask(moved)
	return result, nil
}

// Delete removes the task folder and drops every reference to the id from the
// other tasks.
func (s *Store) Delete(id string) (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reload(); err != nil {
		return err
	}
	current, err := s.currentTask(id)
	if err != nil {
		return err
	}
	defer func() {
		if err == nil {
			return
		}
		if reloadErr := s.reload(); reloadErr != nil {
			err = errors.Join(err, fmt.Errorf("reload after failed delete: %w", reloadErr))
		}
	}()

	// Clean references first: if this fails the task stays, and a retry is safe.
	if err := s.removeReferences(id); err != nil {
		return err
	}
	dir := s.taskDir(current)
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("remove task folder %q: %w", dir, err)
	}
	return s.reload()
}

// removeReferences rewrites the tasks that point at id.
func (s *Store) removeReferences(id string) error {
	for _, task := range indexTasks(s.byID) {
		if task.ID == id {
			continue
		}
		hasParent := task.Parent == id
		blockers := make([]string, 0, len(task.BlockedBy))
		for _, blockerID := range task.BlockedBy {
			if blockerID != id {
				blockers = append(blockers, blockerID)
			}
		}
		hasBlocker := len(blockers) != len(task.BlockedBy)
		if !hasParent && !hasBlocker {
			continue
		}

		descPath := filepath.Join(s.taskDir(task), descFileName)
		data, err := os.ReadFile(descPath)
		if err != nil {
			return fmt.Errorf("read %q: %w", descPath, err)
		}
		document, err := mdfile.Parse(data)
		if err != nil {
			return fmt.Errorf("%w: %s has invalid frontmatter: %v", ErrConflict, task.ID, err)
		}
		if hasParent {
			document.Delete("parent")
		}
		if hasBlocker {
			if len(blockers) == 0 {
				document.Delete("blockedBy")
			} else if err := document.Set("blockedBy", blockers); err != nil {
				return fmt.Errorf("set blockedBy for %s: %w", task.ID, err)
			}
		}
		out, err := document.Marshal()
		if err != nil {
			return fmt.Errorf("marshal %s: %w", task.ID, err)
		}
		if err := writeFileAtomic(descPath, out); err != nil {
			return fmt.Errorf("write %s: %w", task.ID, err)
		}
	}
	return nil
}

func (s *Store) currentTask(id string) (*Task, error) {
	tasks := s.byID[id]
	switch len(tasks) {
	case 0:
		return nil, ErrNotFound
	case 1:
		return tasks[0], nil
	default:
		return nil, fmt.Errorf("%w: duplicate task id %s", ErrConflict, id)
	}
}

func (s *Store) taskDir(task *Task) string {
	return filepath.Join(s.root, string(task.Status), task.ID)
}

func (s *Store) ensureEditable(tasks []*Task) error {
	for _, task := range tasks {
		descPath := filepath.Join(s.taskDir(task), descFileName)
		data, err := os.ReadFile(descPath)
		if err != nil {
			return fmt.Errorf("read %q: %w", descPath, err)
		}
		if _, err := mdfile.Parse(data); err != nil {
			return fmt.Errorf("%w: %s has invalid frontmatter: %v", ErrConflict, task.ID, err)
		}
	}
	return nil
}

func (s *Store) writeOrder(id string, status Status, order float64) error {
	descPath := filepath.Join(s.root, string(status), id, descFileName)
	data, err := os.ReadFile(descPath)
	if err != nil {
		return fmt.Errorf("read %q: %w", descPath, err)
	}
	document, err := mdfile.Parse(data)
	if err != nil {
		return fmt.Errorf("%w: %s has invalid frontmatter: %v", ErrConflict, id, err)
	}
	if err := document.Set("order", order); err != nil {
		return fmt.Errorf("set order for %s: %w", id, err)
	}
	out, err := document.Marshal()
	if err != nil {
		return fmt.Errorf("marshal %s: %w", id, err)
	}
	if err := writeFileAtomic(descPath, out); err != nil {
		return fmt.Errorf("write %s: %w", id, err)
	}
	return nil
}

func insertionIndex(tasks []*Task, beforeID, afterID string) (int, error) {
	if beforeID != "" && afterID != "" {
		beforeIndex := indexOfTask(tasks, beforeID)
		afterIndex := indexOfTask(tasks, afterID)
		if beforeIndex < 0 || afterIndex < 0 {
			return 0, fmt.Errorf("%w: beforeId and afterId must be in the destination column", ErrInvalidInput)
		}
		if afterIndex != beforeIndex+1 {
			return 0, fmt.Errorf("%w: beforeId and afterId are not adjacent", ErrInvalidInput)
		}
		return afterIndex, nil
	}
	if beforeID != "" {
		index := indexOfTask(tasks, beforeID)
		if index < 0 {
			return 0, fmt.Errorf("%w: beforeId is not in the destination column", ErrInvalidInput)
		}
		return index + 1, nil
	}
	if afterID != "" {
		index := indexOfTask(tasks, afterID)
		if index < 0 {
			return 0, fmt.Errorf("%w: afterId is not in the destination column", ErrInvalidInput)
		}
		return index, nil
	}
	return len(tasks), nil
}

func indexOfTask(tasks []*Task, id string) int {
	for index, task := range tasks {
		if task.ID == id {
			return index
		}
	}
	return -1
}

func computeOrder(order []*Task, index int) (float64, bool) {
	var previous, next *Task
	if index > 0 {
		previous = order[index-1]
	}
	if index+1 < len(order) {
		next = order[index+1]
	}
	if (previous != nil && !previous.HasOrder) || (next != nil && !next.HasOrder) {
		return 0, true
	}
	switch {
	case previous != nil && next != nil:
		if next.Order-previous.Order < minOrderGap {
			return 0, true
		}
		return (previous.Order + next.Order) / 2, false
	case previous != nil:
		return previous.Order + orderStep, false
	case next != nil:
		return next.Order - orderStep, false
	default:
		return orderStep, false
	}
}

func createTaskFolder(statusDir string, number int) (string, string, error) {
	for {
		id := formatID(number)
		dir := filepath.Join(statusDir, id)
		err := os.Mkdir(dir, dirPerm)
		if err == nil {
			return id, dir, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", "", fmt.Errorf("create task folder %q: %w", dir, err)
		}
		number++
	}
}

type documentField struct {
	key   string
	value any
}

// newDocument carries the frontmatter written when a task is created.
type newDocument struct {
	title     string
	taskType  string
	priority  string
	labels    []string
	parent    string
	blockedBy []string
	body      string
	created   time.Time
	order     float64
}

func buildNewDocument(fields newDocument) ([]byte, error) {
	document := mdfile.New()
	values := []documentField{
		{"title", fields.title},
		{"type", fields.taskType},
		{"priority", fields.priority},
		{"labels", fields.labels},
		{"created", fields.created},
		{"updated", fields.created},
		{"order", fields.order},
	}
	if fields.parent != "" {
		values = append(values, documentField{"parent", fields.parent})
	}
	if len(fields.blockedBy) > 0 {
		values = append(values, documentField{"blockedBy", fields.blockedBy})
	}
	for _, field := range values {
		if err := document.Set(field.key, field.value); err != nil {
			return nil, fmt.Errorf("set %s: %w", field.key, err)
		}
	}
	document.SetBody(fields.body)
	data, err := document.Marshal()
	if err != nil {
		return nil, fmt.Errorf("marshal desc.md: %w", err)
	}
	return data, nil
}

func cleanupFolder(dir string, cause error) error {
	if err := os.RemoveAll(dir); err != nil {
		return errors.Join(cause, fmt.Errorf("remove task folder %q: %w", dir, err))
	}
	return cause
}

func (s *Store) maxIDNumber() int {
	max := 0
	for id := range s.byID {
		if number, ok := idNumber(id); ok && number > max {
			max = number
		}
	}
	return max
}

func (s *Store) maxOrder(status Status) (float64, bool) {
	max := 0.0
	found := false
	for _, task := range s.byStatus[status] {
		if !task.HasOrder {
			continue
		}
		if !found || task.Order > max {
			max = task.Order
			found = true
		}
	}
	return max, found
}

func normalizeType(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return defaultType, nil
	}
	if !validType(value) {
		return "", fmt.Errorf("%w: unknown type %q", ErrInvalidInput, value)
	}
	return value, nil
}

func normalizePriority(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return defaultPriority, nil
	}
	if !validPriority(value) {
		return "", fmt.Errorf("%w: unknown priority %q", ErrInvalidInput, value)
	}
	return value, nil
}

func idNumber(id string) (int, bool) {
	if !strings.HasPrefix(id, idPrefix) {
		return 0, false
	}
	number, err := strconv.Atoi(strings.TrimPrefix(id, idPrefix))
	if err != nil {
		return 0, false
	}
	return number, true
}

func formatID(number int) string {
	return fmt.Sprintf("%s%04d", idPrefix, number)
}

func writeFileAtomic(path string, data []byte) (err error) {
	tmp := path + ".tmp"
	file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, filePerm)
	if err != nil {
		return fmt.Errorf("create temp file %q: %w", tmp, err)
	}

	closed := false
	defer func() {
		if !closed {
			if closeErr := file.Close(); closeErr != nil && err == nil {
				err = fmt.Errorf("close temp file %q: %w", tmp, closeErr)
			}
		}
		if err != nil {
			if removeErr := os.Remove(tmp); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("remove temp file %q: %w", tmp, removeErr))
			}
		}
	}()

	if _, err := file.Write(data); err != nil {
		return fmt.Errorf("write temp file %q: %w", tmp, err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync temp file %q: %w", tmp, err)
	}
	closed = true
	if err := file.Close(); err != nil {
		return fmt.Errorf("close temp file %q: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename temp file %q: %w", tmp, err)
	}
	return nil
}

// AttachmentUpload is one uploaded file waiting to be written next to desc.md.
type AttachmentUpload struct {
	Name string
	Data []byte
}

// AddAttachments writes uploads into the task folder and returns the names they
// were saved under.
func (s *Store) AddAttachments(id string, uploads []AttachmentUpload) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reload(); err != nil {
		return nil, err
	}
	task, err := s.currentTask(id)
	if err != nil {
		return nil, err
	}
	dir := s.taskDir(task)

	names, err := writeAttachments(dir, uploads)
	if err != nil {
		return nil, err
	}

	if err := s.reload(); err != nil {
		return nil, err
	}
	return names, nil
}

// writeAttachments sanitizes uploads into dir and removes what it wrote when a
// later file fails.
func writeAttachments(dir string, uploads []AttachmentUpload) ([]string, error) {
	names := make([]string, 0, len(uploads))
	written := make([]string, 0, len(uploads))
	for _, upload := range uploads {
		name := sanitizeAttachmentName(upload.Name)
		if reservedAttachmentName(name) {
			return nil, cleanupAttachments(written, fmt.Errorf("%w: reserved attachment name %q", ErrInvalidInput, upload.Name))
		}
		if len(name) > maxAttachmentName {
			return nil, cleanupAttachments(written, fmt.Errorf("%w: attachment name is too long", ErrInvalidInput))
		}
		unique, err := uniqueAttachmentName(dir, name)
		if err != nil {
			return nil, cleanupAttachments(written, err)
		}
		path, err := attachmentPath(dir, unique)
		if err != nil {
			return nil, cleanupAttachments(written, err)
		}
		if err := writeFileAtomic(path, upload.Data); err != nil {
			return nil, cleanupAttachments(written, err)
		}
		names = append(names, unique)
		written = append(written, path)
	}
	return names, nil
}

// DeleteAttachment removes one attachment from the task folder.
func (s *Store) DeleteAttachment(id, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reload(); err != nil {
		return err
	}
	task, err := s.currentTask(id)
	if err != nil {
		return err
	}
	if !validAttachmentName(name) {
		return fmt.Errorf("%w: invalid attachment name", ErrInvalidInput)
	}
	path, err := attachmentPath(s.taskDir(task), name)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNotFound
		}
		return fmt.Errorf("delete attachment %q: %w", name, err)
	}
	return s.reload()
}

// OpenAttachment opens one attachment and returns its metadata.
func (s *Store) OpenAttachment(id, name string) (io.ReadSeekCloser, Attachment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	tasks := s.byID[id]
	switch len(tasks) {
	case 0:
		return nil, Attachment{}, ErrNotFound
	case 1:
	default:
		return nil, Attachment{}, fmt.Errorf("%w: duplicate task id %s", ErrConflict, id)
	}
	task := tasks[0]
	if !validAttachmentName(name) {
		return nil, Attachment{}, fmt.Errorf("%w: invalid attachment name", ErrInvalidInput)
	}

	path, err := attachmentPath(s.taskDir(task), name)
	if err != nil {
		return nil, Attachment{}, err
	}
	return openAttachmentFile(path, name)
}

func openAttachmentFile(path, name string) (io.ReadSeekCloser, Attachment, error) {
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, Attachment{}, ErrNotFound
		}
		return nil, Attachment{}, fmt.Errorf("open attachment %q: %w", path, err)
	}
	info, err := file.Stat()
	if err != nil {
		return nil, Attachment{}, closeAttachment(file, fmt.Errorf("stat attachment %q: %w", path, err))
	}
	if info.IsDir() {
		return nil, Attachment{}, closeAttachment(file, ErrNotFound)
	}
	mimeType, isImage, err := detectMIME(path)
	if err != nil {
		return nil, Attachment{}, closeAttachment(file, err)
	}
	return file, Attachment{
		Name:    name,
		Size:    info.Size(),
		Mime:    mimeType,
		IsImage: isImage,
		ModTime: info.ModTime(),
	}, nil
}

func closeAttachment(file *os.File, cause error) error {
	if closeErr := file.Close(); closeErr != nil {
		return errors.Join(cause, fmt.Errorf("close attachment: %w", closeErr))
	}
	return cause
}

func sanitizeAttachmentName(name string) string {
	var builder strings.Builder
	for _, char := range strings.ToLower(name) {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9', char == '.', char == '_', char == '-':
			builder.WriteRune(char)
		default:
			builder.WriteByte('-')
		}
	}
	cleaned := strings.Trim(builder.String(), ".")
	if cleaned == "" {
		return "file"
	}
	return cleaned
}

func reservedAttachmentName(name string) bool {
	return name == descFileName || IsTransient(name) || strings.Contains(name, "..")
}

func attachmentPath(dir, name string) (string, error) {
	path := filepath.Join(dir, name)
	relative, err := filepath.Rel(dir, path)
	if err != nil {
		return "", fmt.Errorf("resolve attachment path: %w", err)
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: invalid attachment name", ErrInvalidInput)
	}
	return path, nil
}

func validAttachmentName(name string) bool {
	if name == "" || reservedAttachmentName(name) {
		return false
	}
	if filepath.Base(name) != name {
		return false
	}
	return !strings.ContainsAny(name, `/\`)
}

func uniqueAttachmentName(dir, name string) (string, error) {
	extension := filepath.Ext(name)
	base := strings.TrimSuffix(name, extension)
	for suffix := 1; ; suffix++ {
		candidate := name
		if suffix > 1 {
			candidate = fmt.Sprintf("%s-%d%s", base, suffix, extension)
		}
		_, err := os.Stat(filepath.Join(dir, candidate))
		if errors.Is(err, fs.ErrNotExist) {
			return candidate, nil
		}
		if err != nil {
			return "", fmt.Errorf("stat attachment %q: %w", candidate, err)
		}
	}
}

func cleanupAttachments(paths []string, cause error) error {
	for _, path := range paths {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			cause = errors.Join(cause, fmt.Errorf("remove attachment %q: %w", path, err))
		}
	}
	return cause
}
