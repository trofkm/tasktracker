package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"tasktracker/internal/store"
)

func newStreamingServer(t *testing.T, tasks *store.Store, hub *Hub) *httptest.Server {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	host := "127.0.0.1:" + strconv.Itoa(port)

	handler := New(Config{
		Store:          tasks,
		Events:         hub,
		AllowedHosts:   []string{host},
		AllowedOrigins: []string{"http://" + host},
		MaxUpload:      1 << 20,
		Assets: fstest.MapFS{
			indexFile: &fstest.MapFile{Data: []byte("<!doctype html><html></html>")},
		},
	})

	server := httptest.NewUnstartedServer(handler)
	if err := server.Listener.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	return server
}

func openStream(t *testing.T, server *httptest.Server) (*http.Response, *bufio.Reader) {
	t.Helper()
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			t.Errorf("close stream: %v", closeErr)
		}
	})
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
	if contentType := response.Header.Get("Content-Type"); contentType != eventStreamMIMEType {
		t.Fatalf("content type = %q, want %q", contentType, eventStreamMIMEType)
	}
	return response, bufio.NewReader(response.Body)
}

func readEvent(t *testing.T, reader *bufio.Reader) (string, string) {
	t.Helper()
	name := ""
	data := ""
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read event: %v", err)
		}
		line = strings.TrimSuffix(line, "\n")
		switch {
		case line == "":
			if name != "" {
				return name, data
			}
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		}
	}
}

func TestEventStreamDeliversTaskChanges(t *testing.T) {
	tasks, hub, _ := newStoreWithHub(t)
	server := newStreamingServer(t, tasks, hub)
	_, reader := openStream(t, server)

	created, err := tasks.Create(store.CreateInput{Title: "Streamed", Body: "hidden"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	name, data := readEvent(t, reader)
	if name != eventTaskUpserted {
		t.Fatalf("event = %q, want %q", name, eventTaskUpserted)
	}
	var task store.Task
	if err := json.Unmarshal([]byte(data), &task); err != nil {
		t.Fatalf("decode task: %v", err)
	}
	if task.ID != created.ID || task.Title != "Streamed" {
		t.Errorf("task = %+v", task)
	}
	if task.Body != "" {
		t.Errorf("event leaked body %q", task.Body)
	}
}

func TestEventStreamDeliversDeletion(t *testing.T) {
	tasks, hub, root := newStoreWithHub(t)
	created, err := tasks.Create(store.CreateInput{Title: "Gone"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	server := newStreamingServer(t, tasks, hub)
	_, reader := openStream(t, server)

	if err := os.RemoveAll(filepath.Join(root, string(store.StatusTodo), created.ID)); err != nil {
		t.Fatalf("remove task folder: %v", err)
	}
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	name, data := readEvent(t, reader)
	if name != eventTaskDeleted {
		t.Fatalf("event = %q, want %q", name, eventTaskDeleted)
	}
	var payload struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if payload.ID != created.ID {
		t.Errorf("id = %q, want %q", payload.ID, created.ID)
	}
}

func TestEventStreamDeliversBoardReload(t *testing.T) {
	tasks, hub, root := newStoreWithHub(t)
	server := newStreamingServer(t, tasks, hub)
	_, reader := openStream(t, server)

	if err := os.MkdirAll(filepath.Join(root, "junk"), 0o755); err != nil {
		t.Fatalf("create junk folder: %v", err)
	}
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	name, data := readEvent(t, reader)
	if name != eventBoardReload {
		t.Fatalf("event = %q, want %q", name, eventBoardReload)
	}
	if data != "{}" {
		t.Errorf("data = %q, want {}", data)
	}
}

func TestHubCloseEndsStreams(t *testing.T) {
	hub := NewHub()
	client, unsubscribe := hub.Subscribe()

	hub.Close()

	if _, open := <-client; open {
		t.Error("stream is still open after Close")
	}
	unsubscribe()
	hub.Close()
}

func TestHubDropsSlowClient(t *testing.T) {
	hub := NewHub()
	client, unsubscribe := hub.Subscribe()

	changes := make([]store.Change, clientBuffer+1)
	for index := range changes {
		changes[index] = store.Change{Kind: store.ChangeBoard}
	}
	hub.Publish(changes)

	drained := 0
	for range client {
		drained++
	}
	if drained != clientBuffer {
		t.Errorf("drained = %d, want %d", drained, clientBuffer)
	}
	// The client was already dropped; releasing it again must be safe.
	unsubscribe()
}

func newStoreWithHub(t *testing.T) (*store.Store, *Hub, string) {
	t.Helper()
	root := t.TempDir()
	hub := NewHub()
	tasks := store.New(root, store.WithChangeListener(hub.Publish))
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	return tasks, hub, root
}
