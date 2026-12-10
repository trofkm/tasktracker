package store

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

const (
	relationParent    = "parent"
	relationBlockedBy = "blockedBy"
)

// DeleteImpact lists the tasks that reference the task being deleted.
type DeleteImpact struct {
	References []Reference `json:"references"`
}

// Reference is one relation from another task to the deleted one.
type Reference struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status Status `json:"status"`
	Field  string `json:"field"`
}

// applyRelations recomputes the fields that are never stored on disk: blocks,
// children, blocked and progress.
func applyRelations(byID map[string][]*Task) {
	tasks := indexTasks(byID)
	for _, task := range tasks {
		task.Blocks = []string{}
		task.Children = []string{}
		task.Blocked = false
		task.Progress = nil
	}

	for _, task := range tasks {
		if task.Parent != "" {
			switch parent := firstTask(byID, task.Parent); {
			case task.Parent == task.ID:
				task.Warnings = append(task.Warnings, "parent: task cannot be its own parent")
			case parent == nil:
				task.Warnings = append(task.Warnings, fmt.Sprintf("parent: %s does not exist", task.Parent))
			default:
				parent.Children = append(parent.Children, task.ID)
			}
		}
		for _, blockerID := range task.BlockedBy {
			if blockerID == task.ID {
				task.Warnings = append(task.Warnings, "blockedBy: task cannot block itself")
				task.Blocked = true
				continue
			}
			blocker := firstTask(byID, blockerID)
			if blocker == nil {
				task.Warnings = append(task.Warnings, fmt.Sprintf("blockedBy: %s does not exist", blockerID))
				continue
			}
			blocker.Blocks = append(blocker.Blocks, task.ID)
			if blocker.Status != StatusDone {
				task.Blocked = true
			}
		}
	}

	for _, task := range tasks {
		sort.Strings(task.Blocks)
		task.Blocks = slices.Compact(task.Blocks)
		sort.Strings(task.Children)
		task.Children = slices.Compact(task.Children)
	}

	for id := range blockedCycleMembers(tasks) {
		for _, task := range byID[id] {
			task.Warnings = append(task.Warnings, "blockedBy: cycle detected")
			task.Blocked = true
		}
	}
	for id := range parentCycleMembers(tasks) {
		for _, task := range byID[id] {
			task.Warnings = append(task.Warnings, "parent: cycle detected")
		}
	}

	for _, task := range tasks {
		if len(task.Children) == 0 {
			continue
		}
		done := 0
		for _, childID := range task.Children {
			if child := firstTask(byID, childID); child != nil && child.Status == StatusDone {
				done++
			}
		}
		task.Progress = &Progress{Done: done, Total: len(task.Children)}
	}
}

// blockedCycleMembers returns ids that take part in a blockedBy cycle. Missing
// references are ignored, so they never form an edge.
func blockedCycleMembers(tasks []*Task) map[string]bool {
	graph := make(map[string][]string, len(tasks))
	for _, task := range tasks {
		edges := make([]string, 0, len(task.BlockedBy))
		for _, blockerID := range task.BlockedBy {
			if blockerID == task.ID {
				continue
			}
			edges = append(edges, blockerID)
		}
		graph[task.ID] = edges
	}
	return cycleMembers(graph)
}

func parentCycleMembers(tasks []*Task) map[string]bool {
	graph := make(map[string][]string, len(tasks))
	for _, task := range tasks {
		edges := []string{}
		if task.Parent != "" && task.Parent != task.ID {
			edges = append(edges, task.Parent)
		}
		graph[task.ID] = edges
	}
	return cycleMembers(graph)
}

// cycleMembers runs Tarjan's SCC and returns ids of components larger than one
// node.
func cycleMembers(graph map[string][]string) map[string]bool {
	var (
		next    int
		stack   []string
		indices = make(map[string]int, len(graph))
		low     = make(map[string]int, len(graph))
		onStack = make(map[string]bool, len(graph))
		members = make(map[string]bool)
	)

	var visit func(string)
	visit = func(node string) {
		indices[node] = next
		low[node] = next
		next++
		stack = append(stack, node)
		onStack[node] = true

		for _, edge := range graph[node] {
			if _, known := graph[edge]; !known {
				continue
			}
			if _, visited := indices[edge]; !visited {
				visit(edge)
				low[node] = min(low[node], low[edge])
			} else if onStack[edge] {
				low[node] = min(low[node], indices[edge])
			}
		}

		if low[node] != indices[node] {
			return
		}
		component := make([]string, 0, 1)
		for {
			last := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[last] = false
			component = append(component, last)
			if last == node {
				break
			}
		}
		if len(component) > 1 {
			for _, member := range component {
				members[member] = true
			}
		}
	}

	for node := range graph {
		if _, visited := indices[node]; !visited {
			visit(node)
		}
	}
	return members
}

// validateRelations checks a proposed parent and blockedBy against the index.
// Unchanged fields are skipped so an existing manual cycle does not block edits.
func (s *Store) validateRelations(current *Task, parent *string, blockedBy *[]string) error {
	if parent != nil && *parent != "" && *parent != current.Parent {
		if err := s.validateParent(current.ID, *parent); err != nil {
			return err
		}
	}
	if blockedBy != nil && !slices.Equal(*blockedBy, current.BlockedBy) {
		if err := s.validateBlockedBy(current.ID, *blockedBy); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) validateParent(id, parent string) error {
	if parent == id {
		return fmt.Errorf("%w: a task cannot be its own parent", ErrCycle)
	}
	if firstTask(s.byID, parent) == nil {
		return fmt.Errorf("%w: parent %s does not exist", ErrInvalidInput, parent)
	}
	visited := map[string]bool{}
	for current := parent; current != ""; {
		if current == id {
			return fmt.Errorf("%w: parent chain loops back to %s", ErrCycle, id)
		}
		if visited[current] {
			// An existing manual cycle: this change does not create it.
			return nil
		}
		visited[current] = true
		task := firstTask(s.byID, current)
		if task == nil {
			return nil
		}
		current = task.Parent
	}
	return nil
}

func (s *Store) validateBlockedBy(id string, blockedBy []string) error {
	proposed := make([]string, 0, len(blockedBy))
	for _, blockerID := range blockedBy {
		if blockerID == id {
			return fmt.Errorf("%w: a task cannot block itself", ErrCycle)
		}
		if firstTask(s.byID, blockerID) == nil {
			return fmt.Errorf("%w: blocker %s does not exist", ErrInvalidInput, blockerID)
		}
		if !slices.Contains(proposed, blockerID) {
			proposed = append(proposed, blockerID)
		}
	}

	visited := make(map[string]bool, len(s.byID))
	pending := append([]string(nil), proposed...)
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if current == id {
			return fmt.Errorf("%w: blockedBy loops back to %s", ErrCycle, id)
		}
		if visited[current] {
			continue
		}
		visited[current] = true
		if task := firstTask(s.byID, current); task != nil {
			pending = append(pending, task.BlockedBy...)
		}
	}
	return nil
}

// validateReferences checks that parent and blockedBy point at existing tasks.
// A task that does not exist yet cannot create a cycle, so create uses this.
func (s *Store) validateReferences(parent string, blockedBy []string) error {
	if parent != "" && firstTask(s.byID, parent) == nil {
		return fmt.Errorf("%w: parent %s does not exist", ErrInvalidInput, parent)
	}
	for _, blockerID := range blockedBy {
		if firstTask(s.byID, blockerID) == nil {
			return fmt.Errorf("%w: blocker %s does not exist", ErrInvalidInput, blockerID)
		}
	}
	return nil
}

// DeleteImpact reports which tasks hold a reference to id.
func (s *Store) DeleteImpact(id string) (DeleteImpact, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, ok := s.byID[id]; !ok {
		return DeleteImpact{}, ErrNotFound
	}
	impact := DeleteImpact{References: make([]Reference, 0)}
	for _, task := range indexTasks(s.byID) {
		if task.ID == id {
			continue
		}
		if task.Parent == id {
			impact.References = append(impact.References, Reference{
				ID:     task.ID,
				Title:  task.Title,
				Status: task.Status,
				Field:  relationParent,
			})
		}
		if slices.Contains(task.BlockedBy, id) {
			impact.References = append(impact.References, Reference{
				ID:     task.ID,
				Title:  task.Title,
				Status: task.Status,
				Field:  relationBlockedBy,
			})
		}
	}
	sort.Slice(impact.References, func(i, j int) bool {
		if impact.References[i].ID != impact.References[j].ID {
			return impact.References[i].ID < impact.References[j].ID
		}
		return impact.References[i].Field < impact.References[j].Field
	})
	return impact, nil
}

// normalizeReferences trims ids, drops empty entries and removes duplicates
// while keeping the original order.
func normalizeReferences(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		id := strings.TrimSpace(value)
		if id == "" || slices.Contains(out, id) {
			continue
		}
		out = append(out, id)
	}
	return out
}

func indexTasks(byID map[string][]*Task) []*Task {
	tasks := make([]*Task, 0, len(byID))
	for _, group := range byID {
		tasks = append(tasks, group...)
	}
	return tasks
}

func firstTask(byID map[string][]*Task, id string) *Task {
	tasks := byID[id]
	if len(tasks) == 0 {
		return nil
	}
	return tasks[0]
}
