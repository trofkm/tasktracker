package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"tasktracker/internal/store"
)

const (
	testHost   = "127.0.0.1:7420"
	testOrigin = "http://127.0.0.1:7420"
)

type fakeStore struct {
	board store.Board
	tasks map[string]store.Task

	createFunc func(store.CreateInput) (store.Task, error)
	updateFunc func(string, string, store.UpdateInput) (store.Task, error)
	moveFunc   func(string, store.MoveInput) (store.Task, error)

	deleteFunc       func(string) error
	deleteImpactFunc func(string) (store.DeleteImpact, error)

	addAttachmentsFunc   func(string, []store.AttachmentUpload) ([]string, error)
	deleteAttachmentFunc func(string, string) error
	openAttachmentFunc   func(string, string) (io.ReadSeekCloser, store.Attachment, error)

	stageAttachmentsFunc     func(string, []store.AttachmentUpload) ([]string, error)
	deleteStagedFunc         func(string, string) error
	openStagedAttachmentFunc func(string, string) (io.ReadSeekCloser, store.Attachment, error)
}

func (f fakeStore) Board() store.Board { return f.board }

func (f fakeStore) Task(id string) (store.Task, bool) {
	task, ok := f.tasks[id]
	return task, ok
}

func (f fakeStore) Create(input store.CreateInput) (store.Task, error) {
	if f.createFunc != nil {
		return f.createFunc(input)
	}
	return store.Task{}, nil
}

func (f fakeStore) Update(id, version string, input store.UpdateInput) (store.Task, error) {
	if f.updateFunc != nil {
		return f.updateFunc(id, version, input)
	}
	return store.Task{}, nil
}

func (f fakeStore) Move(id string, input store.MoveInput) (store.Task, error) {
	if f.moveFunc != nil {
		return f.moveFunc(id, input)
	}
	return store.Task{}, nil
}

func (f fakeStore) Delete(id string) error {
	if f.deleteFunc != nil {
		return f.deleteFunc(id)
	}
	return nil
}

func (f fakeStore) DeleteImpact(id string) (store.DeleteImpact, error) {
	if f.deleteImpactFunc != nil {
		return f.deleteImpactFunc(id)
	}
	return store.DeleteImpact{References: []store.Reference{}}, nil
}

func (f fakeStore) AddAttachments(id string, uploads []store.AttachmentUpload) ([]string, error) {
	if f.addAttachmentsFunc != nil {
		return f.addAttachmentsFunc(id, uploads)
	}
	return nil, nil
}

func (f fakeStore) DeleteAttachment(id, name string) error {
	if f.deleteAttachmentFunc != nil {
		return f.deleteAttachmentFunc(id, name)
	}
	return nil
}

func (f fakeStore) OpenAttachment(id, name string) (io.ReadSeekCloser, store.Attachment, error) {
	if f.openAttachmentFunc != nil {
		return f.openAttachmentFunc(id, name)
	}
	return nil, store.Attachment{}, store.ErrNotFound
}

func (f fakeStore) StageAttachments(token string, uploads []store.AttachmentUpload) ([]string, error) {
	if f.stageAttachmentsFunc != nil {
		return f.stageAttachmentsFunc(token, uploads)
	}
	return nil, nil
}

func (f fakeStore) DeleteStagedAttachment(token, name string) error {
	if f.deleteStagedFunc != nil {
		return f.deleteStagedFunc(token, name)
	}
	return nil
}

func (f fakeStore) OpenStagedAttachment(token, name string) (io.ReadSeekCloser, store.Attachment, error) {
	if f.openStagedAttachmentFunc != nil {
		return f.openStagedAttachmentFunc(token, name)
	}
	return nil, store.Attachment{}, store.ErrNotFound
}

func newTestHandler(tasks Store) http.Handler {
	return New(Config{
		Store:          tasks,
		Events:         NewHub(),
		AllowedHosts:   []string{testHost, "localhost:7420"},
		AllowedOrigins: []string{testOrigin, "http://localhost:7420"},
		MaxUpload:      1 << 20,
		Assets: fstest.MapFS{
			indexFile: &fstest.MapFile{Data: []byte("<!doctype html><html></html>")},
		},
	})
}

func do(t *testing.T, handler http.Handler, method, target, host string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, target, nil)
	request.Host = host
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func doJSON(t *testing.T, handler http.Handler, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Host = testHost
	request.Header.Set("Origin", testOrigin)
	request.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestBoard(t *testing.T) {
	tasks := fakeStore{
		board: store.Board{
			Columns: map[store.Status][]store.Task{
				store.StatusTodo: {{ID: "TASK-0001", Status: store.StatusTodo, Title: "One"}},
			},
		},
		tasks: map[string]store.Task{},
	}

	recorder := do(t, newTestHandler(tasks), http.MethodGet, "/api/board", testHost)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); got != jsonMIMEType {
		t.Errorf("content-type = %q, want %q", got, jsonMIMEType)
	}

	var board store.Board
	if err := json.Unmarshal(recorder.Body.Bytes(), &board); err != nil {
		t.Fatalf("decode board: %v", err)
	}
	if got := len(board.Columns[store.StatusTodo]); got != 1 {
		t.Errorf("todo tasks = %d, want 1", got)
	}
}

func TestTask(t *testing.T) {
	tasks := fakeStore{
		tasks: map[string]store.Task{
			"TASK-0001": {ID: "TASK-0001", Status: store.StatusTodo, Title: "One", Body: "hello"},
		},
	}

	recorder := do(t, newTestHandler(tasks), http.MethodGet, "/api/tasks/TASK-0001", testHost)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	var task store.Task
	if err := json.Unmarshal(recorder.Body.Bytes(), &task); err != nil {
		t.Fatalf("decode task: %v", err)
	}
	if task.Body != "hello" {
		t.Errorf("body = %q, want hello", task.Body)
	}
}

func TestCreateTask(t *testing.T) {
	var received store.CreateInput
	tasks := fakeStore{createFunc: func(input store.CreateInput) (store.Task, error) {
		received = input
		return store.Task{ID: "TASK-0001", Title: input.Title, Status: input.Status}, nil
	}}

	recorder := doJSON(t, newTestHandler(tasks), http.MethodPost, "/api/tasks",
		`{"title":"New","status":"in-progress","labels":["a"]}`, nil)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", recorder.Code)
	}
	if received.Title != "New" || received.Status != store.StatusInProgress || len(received.Labels) != 1 {
		t.Errorf("received = %+v", received)
	}

	var task store.Task
	if err := json.Unmarshal(recorder.Body.Bytes(), &task); err != nil {
		t.Fatalf("decode task: %v", err)
	}
	if task.ID != "TASK-0001" {
		t.Errorf("id = %q, want TASK-0001", task.ID)
	}
}

func TestUpdateRequiresIfMatch(t *testing.T) {
	recorder := doJSON(t, newTestHandler(fakeStore{}), http.MethodPatch, "/api/tasks/TASK-0001", `{"title":"X"}`, nil)
	if recorder.Code != http.StatusPreconditionRequired {
		t.Fatalf("status = %d, want 428", recorder.Code)
	}
}

func TestUpdateTask(t *testing.T) {
	tasks := fakeStore{updateFunc: func(id, version string, input store.UpdateInput) (store.Task, error) {
		if id != "TASK-0001" || version != "v1" {
			t.Errorf("id=%q version=%q", id, version)
		}
		return store.Task{ID: id, Title: "Updated", Version: "v2"}, nil
	}}

	recorder := doJSON(t, newTestHandler(tasks), http.MethodPatch, "/api/tasks/TASK-0001",
		`{"title":"Updated"}`, map[string]string{"If-Match": "v1"})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
}

func TestUpdateVersionConflict(t *testing.T) {
	current := store.Task{ID: "TASK-0001", Title: "Latest", Version: "v2"}
	tasks := fakeStore{updateFunc: func(string, string, store.UpdateInput) (store.Task, error) {
		return current, store.ErrVersionConflict
	}}

	recorder := doJSON(t, newTestHandler(tasks), http.MethodPatch, "/api/tasks/TASK-0001",
		`{"title":"Mine"}`, map[string]string{"If-Match": "v1"})
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", recorder.Code)
	}

	var task store.Task
	if err := json.Unmarshal(recorder.Body.Bytes(), &task); err != nil {
		t.Fatalf("decode conflict task: %v", err)
	}
	if task.Version != "v2" {
		t.Errorf("version = %q, want v2", task.Version)
	}
}

func TestMoveTask(t *testing.T) {
	tasks := fakeStore{moveFunc: func(id string, input store.MoveInput) (store.Task, error) {
		if id != "TASK-0001" || input.Status != store.StatusDone || input.BeforeID != "TASK-0002" {
			t.Errorf("id=%q input=%+v", id, input)
		}
		return store.Task{ID: id, Status: store.StatusDone}, nil
	}}

	recorder := doJSON(t, newTestHandler(tasks), http.MethodPost, "/api/tasks/TASK-0001/move",
		`{"status":"done","beforeId":"TASK-0002"}`, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
}

func TestInvalidJSON(t *testing.T) {
	recorder := doJSON(t, newTestHandler(fakeStore{}), http.MethodPost, "/api/tasks", `{`, nil)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}

func TestTaskLifecycle(t *testing.T) {
	root := t.TempDir()
	tasks := store.New(root)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	handler := newTestHandler(tasks)

	create := doJSON(t, handler, http.MethodPost, "/api/tasks", `{"title":"First","body":"hello","labels":["a"]}`, nil)
	if create.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201: %s", create.Code, create.Body)
	}
	var created store.Task
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if created.ID != "TASK-0001" || created.Body != "hello" {
		t.Errorf("created = %+v", created)
	}
	if !created.HasOrder {
		t.Error("created task has no explicit order")
	}

	update := doJSON(t, handler, http.MethodPatch, "/api/tasks/TASK-0001", `{"title":"Renamed"}`,
		map[string]string{"If-Match": created.Version})
	if update.Code != http.StatusOK {
		t.Fatalf("update status = %d, want 200: %s", update.Code, update.Body)
	}
	var updated store.Task
	if err := json.Unmarshal(update.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated: %v", err)
	}
	if updated.Title != "Renamed" || updated.Version == created.Version {
		t.Errorf("updated = %+v", updated)
	}

	stale := doJSON(t, handler, http.MethodPatch, "/api/tasks/TASK-0001", `{"title":"Stale"}`,
		map[string]string{"If-Match": created.Version})
	if stale.Code != http.StatusConflict {
		t.Fatalf("stale status = %d, want 409: %s", stale.Code, stale.Body)
	}
	var conflict store.Task
	if err := json.Unmarshal(stale.Body.Bytes(), &conflict); err != nil {
		t.Fatalf("decode conflict: %v", err)
	}
	if conflict.Version != updated.Version {
		t.Errorf("conflict version = %q, want %q", conflict.Version, updated.Version)
	}

	move := doJSON(t, handler, http.MethodPost, "/api/tasks/TASK-0001/move", `{"status":"done"}`, nil)
	if move.Code != http.StatusOK {
		t.Fatalf("move status = %d, want 200: %s", move.Code, move.Body)
	}
	var moved store.Task
	if err := json.Unmarshal(move.Body.Bytes(), &moved); err != nil {
		t.Fatalf("decode moved: %v", err)
	}
	if moved.Status != store.StatusDone {
		t.Errorf("status = %q, want done", moved.Status)
	}

	board := do(t, handler, http.MethodGet, "/api/board", testHost)
	var data store.Board
	if err := json.Unmarshal(board.Body.Bytes(), &data); err != nil {
		t.Fatalf("decode board: %v", err)
	}
	if got := len(data.Columns[store.StatusDone]); got != 1 {
		t.Errorf("done tasks = %d, want 1", got)
	}
	if got := len(data.Columns[store.StatusTodo]); got != 0 {
		t.Errorf("todo tasks = %d, want 0", got)
	}

	descPath := filepath.Join(root, string(store.StatusDone), "TASK-0001", "desc.md")
	desc, err := os.ReadFile(descPath)
	if err != nil {
		t.Fatalf("read desc.md: %v", err)
	}
	if !strings.Contains(string(desc), "title: Renamed") {
		t.Errorf("desc.md missing title:\n%s", desc)
	}
}

func doWithOrigin(t *testing.T, handler http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, target, nil)
	request.Host = testHost
	request.Header.Set("Origin", testOrigin)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func pngBytes() []byte {
	return append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, make([]byte, 16)...)
}

func newStoreHandler(t *testing.T, maxUpload int64, options ...store.Option) (http.Handler, *store.Store) {
	t.Helper()
	tasks := store.New(t.TempDir(), options...)
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	handler := New(Config{
		Store:          tasks,
		AllowedHosts:   []string{testHost},
		AllowedOrigins: []string{testOrigin},
		MaxUpload:      maxUpload,
		Assets:         fstest.MapFS{indexFile: &fstest.MapFile{Data: []byte("ok")}},
	})
	return handler, tasks
}

func newAttachmentHandler(t *testing.T, maxUpload int64) http.Handler {
	t.Helper()
	handler, tasks := newStoreHandler(t, maxUpload)
	if _, err := tasks.Create(store.CreateInput{Title: "With files"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	return handler
}

func uploadAttachment(t *testing.T, handler http.Handler, filename string, data []byte) *httptest.ResponseRecorder {
	return uploadTo(t, handler, "/api/tasks/TASK-0001/attachments", filename, data)
}

func uploadTo(t *testing.T, handler http.Handler, target, filename string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}

	request := httptest.NewRequest(http.MethodPost, target, &body)
	request.Host = testHost
	request.Header.Set("Origin", testOrigin)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestAttachmentLifecycle(t *testing.T) {
	handler := newAttachmentHandler(t, 1<<20)
	png := pngBytes()

	created := uploadAttachment(t, handler, "My Shot.PNG", png)
	if created.Code != http.StatusCreated {
		t.Fatalf("upload status = %d, want 201: %s", created.Code, created.Body)
	}
	var payload struct {
		Names []string `json:"names"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode upload response: %v", err)
	}
	if len(payload.Names) != 1 || payload.Names[0] != "my-shot.png" {
		t.Fatalf("names = %v, want [my-shot.png]", payload.Names)
	}

	served := do(t, handler, http.MethodGet, "/api/tasks/TASK-0001/files/my-shot.png", testHost)
	if served.Code != http.StatusOK {
		t.Fatalf("serve status = %d, want 200: %s", served.Code, served.Body)
	}
	if got := served.Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("content-type = %q, want image/png", got)
	}
	if got := served.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("nosniff = %q", got)
	}
	if got := served.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "inline;") {
		t.Errorf("disposition = %q, want inline", got)
	}
	if !bytes.Equal(served.Body.Bytes(), png) {
		t.Error("served body does not match upload")
	}

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)
	if response := uploadAttachment(t, handler, "vector.svg", svg); response.Code != http.StatusCreated {
		t.Fatalf("svg upload status = %d: %s", response.Code, response.Body)
	}
	svgServed := do(t, handler, http.MethodGet, "/api/tasks/TASK-0001/files/vector.svg", testHost)
	if svgServed.Code != http.StatusOK {
		t.Fatalf("svg serve status = %d: %s", svgServed.Code, svgServed.Body)
	}
	if got := svgServed.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("svg content-type = %q", got)
	}
	if got := svgServed.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment;") {
		t.Errorf("svg disposition = %q, want attachment", got)
	}

	deleted := doWithOrigin(t, handler, http.MethodDelete, "/api/tasks/TASK-0001/files/my-shot.png")
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204: %s", deleted.Code, deleted.Body)
	}
	if missing := do(t, handler, http.MethodGet, "/api/tasks/TASK-0001/files/my-shot.png", testHost); missing.Code != http.StatusNotFound {
		t.Errorf("deleted file status = %d, want 404", missing.Code)
	}

	forbidden := do(t, handler, http.MethodGet, "/api/tasks/TASK-0001/files/desc.md", testHost)
	if forbidden.Code != http.StatusBadRequest {
		t.Errorf("desc.md status = %d, want 400", forbidden.Code)
	}
}

func TestAttachmentTooLarge(t *testing.T) {
	handler := newAttachmentHandler(t, 4)
	response := uploadAttachment(t, handler, "big.bin", []byte("12345"))
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413: %s", response.Code, response.Body)
	}
}

func TestUnnamedAttachmentGetsScreenshotName(t *testing.T) {
	handler := newAttachmentHandler(t, 1<<20)
	response := uploadAttachment(t, handler, "", pngBytes())
	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", response.Code, response.Body)
	}
	var payload struct {
		Names []string `json:"names"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(payload.Names) != 1 {
		t.Fatalf("names = %v, want one", payload.Names)
	}
	name := payload.Names[0]
	if !strings.HasPrefix(name, "screenshot-") || !strings.HasSuffix(name, ".png") {
		t.Errorf("name = %q, want screenshot-*.png", name)
	}
}

func TestOriginGuard(t *testing.T) {
	handler := newTestHandler(fakeStore{})

	request := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(`{"title":"X"}`))
	request.Host = testHost
	request.Header.Set("Origin", "http://evil.example")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Errorf("foreign origin status = %d, want 403", recorder.Code)
	}

	withoutOrigin := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(`{"title":"X"}`))
	withoutOrigin.Host = testHost
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, withoutOrigin)
	if recorder.Code != http.StatusForbidden {
		t.Errorf("missing origin status = %d, want 403", recorder.Code)
	}
}

func TestInvalidID(t *testing.T) {
	recorder := do(t, newTestHandler(fakeStore{}), http.MethodGet, "/api/tasks/TASK-1", testHost)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
	var body errorBody
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if body.Code != "bad_request" {
		t.Errorf("code = %q, want bad_request", body.Code)
	}
}

func TestTaskNotFound(t *testing.T) {
	recorder := do(t, newTestHandler(fakeStore{}), http.MethodGet, "/api/tasks/TASK-0002", testHost)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}

func TestHostGuard(t *testing.T) {
	recorder := do(t, newTestHandler(fakeStore{}), http.MethodGet, "/api/board", "evil.example:7420")
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", recorder.Code)
	}
}

func TestSPAFallback(t *testing.T) {
	store := fakeStore{board: store.Board{Columns: map[store.Status][]store.Task{}}}
	handler := newTestHandler(store)

	recorder := do(t, handler, http.MethodGet, "/task/TASK-0001", testHost)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if got := recorder.Body.String(); got != "<!doctype html><html></html>" {
		t.Errorf("body = %q, want index.html", got)
	}

	apiRecorder := do(t, handler, http.MethodGet, "/api/unknown", testHost)
	if apiRecorder.Code != http.StatusNotFound {
		t.Errorf("api status = %d, want 404", apiRecorder.Code)
	}

	apiRoot := do(t, handler, http.MethodGet, "/api", testHost)
	if apiRoot.Code != http.StatusNotFound {
		t.Errorf("api root status = %d, want 404", apiRoot.Code)
	}
	if got := apiRoot.Header().Get("Content-Type"); got != jsonMIMEType {
		t.Errorf("api root content-type = %q, want %q", got, jsonMIMEType)
	}
}

func TestPatchCycleReturns400(t *testing.T) {
	tasks := fakeStore{updateFunc: func(string, string, store.UpdateInput) (store.Task, error) {
		return store.Task{}, store.ErrCycle
	}}

	recorder := doJSON(t, newTestHandler(tasks), http.MethodPatch, "/api/tasks/TASK-0001",
		`{"blockedBy":["TASK-0002"]}`, map[string]string{"If-Match": "v1"})
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
	if body := recorder.Body.String(); !strings.Contains(body, `"code":"cycle"`) {
		t.Errorf("body = %s, want cycle code", body)
	}
}

func TestDeleteTask(t *testing.T) {
	deleted := ""
	tasks := fakeStore{deleteFunc: func(id string) error {
		deleted = id
		return nil
	}}

	recorder := doJSON(t, newTestHandler(tasks), http.MethodDelete, "/api/tasks/TASK-0001", "", nil)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if deleted != "TASK-0001" {
		t.Errorf("deleted = %q", deleted)
	}
}

func TestDeleteImpact(t *testing.T) {
	tasks := fakeStore{deleteImpactFunc: func(id string) (store.DeleteImpact, error) {
		if id != "TASK-0001" {
			t.Errorf("id = %q", id)
		}
		return store.DeleteImpact{References: []store.Reference{
			{ID: "TASK-0002", Title: "Child", Status: store.StatusTodo, Field: "parent"},
		}}, nil
	}}

	recorder := do(t, newTestHandler(tasks), http.MethodGet, "/api/tasks/TASK-0001/delete-impact", testHost)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	var impact store.DeleteImpact
	if err := json.Unmarshal(recorder.Body.Bytes(), &impact); err != nil {
		t.Fatalf("decode impact: %v", err)
	}
	if len(impact.References) != 1 || impact.References[0].ID != "TASK-0002" {
		t.Errorf("impact = %+v", impact)
	}
}

func TestRelationsLifecycle(t *testing.T) {
	tasks := store.New(t.TempDir())
	if err := tasks.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	handler := newTestHandler(tasks)

	create := func(body string) store.Task {
		t.Helper()
		recorder := doJSON(t, handler, http.MethodPost, "/api/tasks", body, nil)
		if recorder.Code != http.StatusCreated {
			t.Fatalf("create status = %d: %s", recorder.Code, recorder.Body)
		}
		var task store.Task
		if err := json.Unmarshal(recorder.Body.Bytes(), &task); err != nil {
			t.Fatalf("decode created: %v", err)
		}
		return task
	}

	parent := create(`{"title":"Parent"}`)
	child := create(`{"title":"Child","parent":"TASK-0001"}`)
	if child.Parent != parent.ID {
		t.Fatalf("parent = %q, want %q", child.Parent, parent.ID)
	}

	boardRecorder := do(t, handler, http.MethodGet, "/api/board", testHost)
	var board store.Board
	if err := json.Unmarshal(boardRecorder.Body.Bytes(), &board); err != nil {
		t.Fatalf("decode board: %v", err)
	}
	storedParent := board.Columns[store.StatusTodo][0]
	if strings.Join(storedParent.Children, ",") != child.ID {
		t.Errorf("children = %v, want %s", storedParent.Children, child.ID)
	}
	if storedParent.Progress == nil || storedParent.Progress.Total != 1 {
		t.Errorf("progress = %+v", storedParent.Progress)
	}

	blocked := doJSON(t, handler, http.MethodPatch, "/api/tasks/TASK-0002",
		`{"blockedBy":["TASK-0001"]}`, map[string]string{"If-Match": child.Version})
	if blocked.Code != http.StatusOK {
		t.Fatalf("patch status = %d: %s", blocked.Code, blocked.Body)
	}
	var blockedTask store.Task
	if err := json.Unmarshal(blocked.Body.Bytes(), &blockedTask); err != nil {
		t.Fatalf("decode blocked: %v", err)
	}
	if !blockedTask.Blocked {
		t.Error("child should be blocked by the open parent task")
	}

	cycle := doJSON(t, handler, http.MethodPatch, "/api/tasks/TASK-0001",
		`{"blockedBy":["TASK-0002"]}`, map[string]string{"If-Match": parent.Version})
	if cycle.Code != http.StatusBadRequest {
		t.Fatalf("cycle status = %d, want 400: %s", cycle.Code, cycle.Body)
	}
	if body := cycle.Body.String(); !strings.Contains(body, `"code":"cycle"`) {
		t.Errorf("body = %s, want cycle code", body)
	}

	impactRecorder := do(t, handler, http.MethodGet, "/api/tasks/TASK-0001/delete-impact", testHost)
	var impact store.DeleteImpact
	if err := json.Unmarshal(impactRecorder.Body.Bytes(), &impact); err != nil {
		t.Fatalf("decode impact: %v", err)
	}
	if len(impact.References) != 2 {
		t.Errorf("impact = %+v, want 2 references", impact)
	}

	if recorder := doJSON(t, handler, http.MethodDelete, "/api/tasks/TASK-0001", "", nil); recorder.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", recorder.Code)
	}
	remaining, ok := tasks.Task("TASK-0002")
	if !ok {
		t.Fatal("child was deleted")
	}
	if remaining.Parent != "" || len(remaining.BlockedBy) != 0 {
		t.Errorf("references were not cleaned: %+v", remaining)
	}
}

const testUploadToken = "0123456789abcdef0123456789abcdef"

func newStagingHandler(t *testing.T) (http.Handler, *store.Store, string) {
	t.Helper()
	staging := t.TempDir()
	handler, tasks := newStoreHandler(t, 1<<20, store.WithStagingRoot(staging))
	return handler, tasks, staging
}

func TestStagedUploadLifecycle(t *testing.T) {
	handler, _, staging := newStagingHandler(t)

	created := uploadTo(t, handler, "/api/uploads/"+testUploadToken, "My Shot.PNG", pngBytes())
	if created.Code != http.StatusCreated {
		t.Fatalf("stage status = %d, want 201: %s", created.Code, created.Body)
	}
	var payload struct {
		Names []string `json:"names"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode stage response: %v", err)
	}
	if len(payload.Names) != 1 || payload.Names[0] != "my-shot.png" {
		t.Fatalf("names = %v, want [my-shot.png]", payload.Names)
	}

	served := do(t, handler, http.MethodGet, "/api/uploads/"+testUploadToken+"/my-shot.png", testHost)
	if served.Code != http.StatusOK {
		t.Fatalf("serve status = %d, want 200: %s", served.Code, served.Body)
	}
	if got := served.Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("content-type = %q, want image/png", got)
	}

	body := `{"title":"Staged","status":"todo","body":"![](my-shot.png)","stage":"` + testUploadToken + `"}`
	response := doJSON(t, handler, http.MethodPost, "/api/tasks", body, nil)
	if response.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201: %s", response.Code, response.Body)
	}
	var task store.Task
	if err := json.Unmarshal(response.Body.Bytes(), &task); err != nil {
		t.Fatalf("decode created task: %v", err)
	}
	if len(task.Attachments) != 1 || task.Attachments[0].Name != "my-shot.png" {
		t.Fatalf("attachments = %+v, want my-shot.png", task.Attachments)
	}
	if _, err := os.Stat(filepath.Join(staging, testUploadToken)); !os.IsNotExist(err) {
		t.Errorf("staging folder survived the create: %v", err)
	}
	if served := do(t, handler, http.MethodGet, "/api/tasks/"+task.ID+"/files/my-shot.png", testHost); served.Code != http.StatusOK {
		t.Errorf("task attachment status = %d, want 200", served.Code)
	}
}

func TestStagedAttachmentDelete(t *testing.T) {
	handler, _, staging := newStagingHandler(t)

	if created := uploadTo(t, handler, "/api/uploads/"+testUploadToken, "shot.png", pngBytes()); created.Code != http.StatusCreated {
		t.Fatalf("stage status = %d, want 201: %s", created.Code, created.Body)
	}
	deleted := doWithOrigin(t, handler, http.MethodDelete, "/api/uploads/"+testUploadToken+"/shot.png")
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204: %s", deleted.Code, deleted.Body)
	}
	if _, err := os.Stat(filepath.Join(staging, testUploadToken, "shot.png")); !os.IsNotExist(err) {
		t.Errorf("staged file survived the delete: %v", err)
	}
	if served := do(t, handler, http.MethodGet, "/api/uploads/"+testUploadToken+"/shot.png", testHost); served.Code != http.StatusNotFound {
		t.Errorf("serve status = %d, want 404", served.Code)
	}
}

func TestStagedUploadRejectsInvalidToken(t *testing.T) {
	handler, _, _ := newStagingHandler(t)

	response := uploadTo(t, handler, "/api/uploads/short", "shot.png", pngBytes())
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", response.Code, response.Body)
	}
}
