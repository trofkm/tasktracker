package store

import (
	"fmt"
	"slices"
	"strings"
)

// ChangeKind identifies what an index update did.
type ChangeKind int

const (
	ChangeUpsert ChangeKind = iota
	ChangeDelete
	ChangeBoard
)

// Change is one index update pushed to the change listener.
type Change struct {
	Kind ChangeKind
	ID   string
	Task Task
}

// WithChangeListener registers a callback invoked after the index changed. It
// runs with the store mutex held: it must not call back into the store or block.
func WithChangeListener(listener func([]Change)) Option {
	return func(s *Store) {
		s.onChange = listener
	}
}

// Option configures a Store.
type Option func(*Store)

func diffIndex(previous, next map[string][]*Task) []Change {
	changes := make([]Change, 0, len(next))
	for id, tasks := range next {
		if sameTasks(previous[id], tasks) {
			continue
		}
		for _, task := range tasks {
			snapshot := cloneTask(task)
			snapshot.Body = ""
			changes = append(changes, Change{Kind: ChangeUpsert, ID: id, Task: snapshot})
		}
	}
	for id := range previous {
		if _, ok := next[id]; !ok {
			changes = append(changes, Change{Kind: ChangeDelete, ID: id})
		}
	}
	slices.SortStableFunc(changes, func(a, b Change) int {
		return strings.Compare(a.ID, b.ID)
	})
	return changes
}

func sameTasks(previous, next []*Task) bool {
	if len(previous) != len(next) {
		return false
	}
	return slices.Equal(taskSignatures(previous), taskSignatures(next))
}

func taskSignatures(tasks []*Task) []string {
	signatures := make([]string, len(tasks))
	for index, task := range tasks {
		signatures[index] = taskSignature(task)
	}
	slices.Sort(signatures)
	return signatures
}

func taskSignature(task *Task) string {
	var builder strings.Builder
	builder.WriteString(task.Version)
	builder.WriteByte('|')
	builder.WriteString(string(task.Status))
	for _, attachment := range task.Attachments {
		fmt.Fprintf(&builder, "|%s:%d:%d", attachment.Name, attachment.Size, attachment.ModTime.UnixNano())
	}
	for _, warning := range task.Warnings {
		builder.WriteString("|!")
		builder.WriteString(warning)
	}
	if task.Blocked {
		builder.WriteString("|blocked")
	}
	for _, id := range task.Blocks {
		builder.WriteString("|>")
		builder.WriteString(id)
	}
	for _, id := range task.Children {
		builder.WriteString("|+")
		builder.WriteString(id)
	}
	if task.Progress != nil {
		fmt.Fprintf(&builder, "|progress:%d/%d", task.Progress.Done, task.Progress.Total)
	}
	return builder.String()
}
