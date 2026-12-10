// Package api serves the JSON board API and the embedded SPA.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"tasktracker/internal/store"
)

const (
	indexFile    = "index.html"
	jsonMIMEType = "application/json; charset=utf-8"
	maxJSONBody  = 1 << 20

	maxFilesPerRequest = 16
	multipartSlack     = 1 << 20
)

// Store is the subset of the task store the HTTP layer needs.
type Store interface {
	Board() store.Board
	Task(id string) (store.Task, bool)
	Create(input store.CreateInput) (store.Task, error)
	Update(id, version string, input store.UpdateInput) (store.Task, error)
	Move(id string, input store.MoveInput) (store.Task, error)
	Delete(id string) error
	DeleteImpact(id string) (store.DeleteImpact, error)
	AddAttachments(id string, uploads []store.AttachmentUpload) ([]string, error)
	DeleteAttachment(id, name string) error
	OpenAttachment(id, name string) (io.ReadSeekCloser, store.Attachment, error)
	StageAttachments(token string, uploads []store.AttachmentUpload) ([]string, error)
	DeleteStagedAttachment(token, name string) error
	OpenStagedAttachment(token, name string) (io.ReadSeekCloser, store.Attachment, error)
}

// Config is the set of dependencies and request policy for the API handler.
type Config struct {
	Store          Store
	Events         *Hub
	AllowedHosts   []string
	AllowedOrigins []string
	MaxUpload      int64
	Assets         fs.FS
}

type handler struct {
	store     Store
	hub       *Hub
	assets    fs.FS
	maxUpload int64
}

// New builds the root HTTP handler: origin and host guards, API routes, SPA.
func New(cfg Config) http.Handler {
	h := &handler{store: cfg.Store, hub: cfg.Events, assets: cfg.Assets, maxUpload: cfg.MaxUpload}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/board", h.board)
	mux.HandleFunc("GET /api/events", h.events)
	mux.HandleFunc("POST /api/tasks", h.createTask)
	mux.HandleFunc("GET /api/tasks/{id}", h.task)
	mux.HandleFunc("PATCH /api/tasks/{id}", h.updateTask)
	mux.HandleFunc("POST /api/tasks/{id}/move", h.moveTask)
	mux.HandleFunc("DELETE /api/tasks/{id}", h.deleteTask)
	mux.HandleFunc("GET /api/tasks/{id}/delete-impact", h.deleteImpact)
	mux.HandleFunc("POST /api/tasks/{id}/attachments", h.uploadAttachments)
	mux.HandleFunc("GET /api/tasks/{id}/files/{name}", h.attachment)
	mux.HandleFunc("DELETE /api/tasks/{id}/files/{name}", h.deleteAttachment)
	mux.HandleFunc("POST /api/uploads/{token}", h.stageAttachments)
	mux.HandleFunc("GET /api/uploads/{token}/{name}", h.stagedAttachment)
	mux.HandleFunc("DELETE /api/uploads/{token}/{name}", h.deleteStagedAttachment)
	mux.Handle("/api", http.HandlerFunc(apiNotFound))
	mux.Handle("/api/", http.HandlerFunc(apiNotFound))
	mux.Handle("/", spaHandler(cfg.Assets))

	return originGuard(cfg.AllowedOrigins, hostGuard(cfg.AllowedHosts, mux))
}

func (h *handler) board(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.store.Board())
}

func (h *handler) task(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !store.ValidID(id) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid task id")
		return
	}
	task, ok := h.store.Task(id)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "task not found")
		return
	}
	writeJSON(w, http.StatusOK, task)
}

type createRequest struct {
	Title     string       `json:"title"`
	Type      string       `json:"type"`
	Priority  string       `json:"priority"`
	Labels    []string     `json:"labels"`
	Body      string       `json:"body"`
	Status    store.Status `json:"status"`
	Parent    string       `json:"parent"`
	BlockedBy []string     `json:"blockedBy"`
	Stage     string       `json:"stage"`
}

func (h *handler) createTask(w http.ResponseWriter, r *http.Request) {
	var body createRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	task, err := h.store.Create(store.CreateInput{
		Title:     body.Title,
		Type:      body.Type,
		Priority:  body.Priority,
		Labels:    body.Labels,
		Body:      body.Body,
		Status:    body.Status,
		Parent:    body.Parent,
		BlockedBy: body.BlockedBy,
		Staged:    body.Stage,
	})
	if err != nil {
		writeStoreError(w, err, task)
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

type updateRequest struct {
	Title     *string   `json:"title"`
	Type      *string   `json:"type"`
	Priority  *string   `json:"priority"`
	Labels    *[]string `json:"labels"`
	Body      *string   `json:"body"`
	Parent    *string   `json:"parent"`
	BlockedBy *[]string `json:"blockedBy"`
}

func (h *handler) updateTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !store.ValidID(id) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid task id")
		return
	}
	version := r.Header.Get("If-Match")
	if version == "" {
		writeError(w, http.StatusPreconditionRequired, "precondition_required", "If-Match header is required")
		return
	}
	var body updateRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	task, err := h.store.Update(id, version, store.UpdateInput{
		Title:     body.Title,
		Type:      body.Type,
		Priority:  body.Priority,
		Labels:    body.Labels,
		Body:      body.Body,
		Parent:    body.Parent,
		BlockedBy: body.BlockedBy,
	})
	if err != nil {
		writeStoreError(w, err, task)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

type moveRequest struct {
	Status   store.Status `json:"status"`
	BeforeID string       `json:"beforeId"`
	AfterID  string       `json:"afterId"`
}

func (h *handler) moveTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !store.ValidID(id) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid task id")
		return
	}
	var body moveRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	task, err := h.store.Move(id, store.MoveInput{
		Status:   body.Status,
		BeforeID: body.BeforeID,
		AfterID:  body.AfterID,
	})
	if err != nil {
		writeStoreError(w, err, task)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (h *handler) deleteTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !store.ValidID(id) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid task id")
		return
	}
	if err := h.store.Delete(id); err != nil {
		writeStoreError(w, err, store.Task{})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) deleteImpact(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !store.ValidID(id) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid task id")
		return
	}
	impact, err := h.store.DeleteImpact(id)
	if err != nil {
		writeStoreError(w, err, store.Task{})
		return
	}
	writeJSON(w, http.StatusOK, impact)
}

func (h *handler) uploadAttachments(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !store.ValidID(id) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid task id")
		return
	}
	uploads, ok := h.readUploads(w, r)
	if !ok {
		return
	}
	names, err := h.store.AddAttachments(id, uploads)
	if err != nil {
		writeStoreError(w, err, store.Task{})
		return
	}
	writeJSON(w, http.StatusCreated, map[string][]string{"names": names})
}

func (h *handler) stageAttachments(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if !store.ValidUploadToken(token) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid upload token")
		return
	}
	uploads, ok := h.readUploads(w, r)
	if !ok {
		return
	}
	names, err := h.store.StageAttachments(token, uploads)
	if err != nil {
		writeStoreError(w, err, store.Task{})
		return
	}
	writeJSON(w, http.StatusCreated, map[string][]string{"names": names})
}

func (h *handler) readUploads(w http.ResponseWriter, r *http.Request) ([]store.AttachmentUpload, bool) {
	if h.maxUpload <= 0 {
		writeError(w, http.StatusInternalServerError, "internal", "upload limit is not configured")
		return nil, false
	}

	r.Body = http.MaxBytesReader(w, r.Body, h.maxUpload*maxFilesPerRequest+multipartSlack)
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("invalid multipart body: %v", err))
		return nil, false
	}

	uploads := make([]store.AttachmentUpload, 0)
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeMultipartError(w, err)
			return nil, false
		}
		if part.FormName() != "file" {
			if closeErr := part.Close(); closeErr != nil {
				writeError(w, http.StatusBadRequest, "bad_request", closeErr.Error())
				return nil, false
			}
			continue
		}
		if len(uploads) >= maxFilesPerRequest {
			if closeErr := part.Close(); closeErr != nil {
				writeError(w, http.StatusBadRequest, "bad_request", closeErr.Error())
				return nil, false
			}
			writeError(w, http.StatusBadRequest, "bad_request", "too many files")
			return nil, false
		}

		name := part.FileName()
		data, readErr := io.ReadAll(io.LimitReader(part, h.maxUpload+1))
		closeErr := part.Close()
		if readErr != nil {
			writeMultipartError(w, readErr)
			return nil, false
		}
		if closeErr != nil {
			writeError(w, http.StatusBadRequest, "bad_request", closeErr.Error())
			return nil, false
		}
		if int64(len(data)) > h.maxUpload {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "attachment exceeds the upload limit")
			return nil, false
		}
		if name == "" || name == "blob" {
			name = "screenshot-" + time.Now().Format("20060102-150405") + ".png"
		}
		uploads = append(uploads, store.AttachmentUpload{Name: name, Data: data})
	}

	if len(uploads) == 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "no files uploaded")
		return nil, false
	}
	return uploads, true
}

func (h *handler) attachment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !store.ValidID(id) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid task id")
		return
	}
	file, attachment, err := h.store.OpenAttachment(id, r.PathValue("name"))
	if err != nil {
		writeStoreError(w, err, store.Task{})
		return
	}
	serveAttachment(w, r, file, attachment)
}

func (h *handler) stagedAttachment(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if !store.ValidUploadToken(token) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid upload token")
		return
	}
	file, attachment, err := h.store.OpenStagedAttachment(token, r.PathValue("name"))
	if err != nil {
		writeStoreError(w, err, store.Task{})
		return
	}
	serveAttachment(w, r, file, attachment)
}

func serveAttachment(w http.ResponseWriter, r *http.Request, file io.ReadSeekCloser, attachment store.Attachment) {
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			slog.Warn("close attachment", "name", attachment.Name, "error", closeErr)
		}
	}()

	contentType := attachment.Mime
	disposition := "inline"
	if strings.HasSuffix(strings.ToLower(attachment.Name), ".svg") || contentType == "image/svg+xml" {
		contentType = "text/plain; charset=utf-8"
		disposition = "attachment"
	} else if !strings.HasPrefix(contentType, "image/") {
		disposition = "attachment"
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("%s; filename=%q", disposition, attachment.Name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, attachment.Name, attachment.ModTime, file)
}

func (h *handler) deleteStagedAttachment(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if !store.ValidUploadToken(token) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid upload token")
		return
	}
	if err := h.store.DeleteStagedAttachment(token, r.PathValue("name")); err != nil {
		writeStoreError(w, err, store.Task{})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) deleteAttachment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !store.ValidID(id) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid task id")
		return
	}
	if err := h.store.DeleteAttachment(id, r.PathValue("name")); err != nil {
		writeStoreError(w, err, store.Task{})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeMultipartError(w http.ResponseWriter, err error) {
	var maxBytes *http.MaxBytesError
	if errors.As(err, &maxBytes) {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "upload is too large")
		return
	}
	writeError(w, http.StatusBadRequest, "bad_request", err.Error())
}

func writeStoreError(w http.ResponseWriter, err error, current store.Task) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, store.ErrVersionConflict):
		writeJSON(w, http.StatusConflict, current)
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, store.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
	case errors.Is(err, store.ErrCycle):
		writeError(w, http.StatusBadRequest, "cycle", err.Error())
	default:
		slog.Error("request failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, value any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	if err := json.NewDecoder(r.Body).Decode(value); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return nil
}

func apiNotFound(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, "not_found", "unknown endpoint")
}

func hostGuard(allowed []string, next http.Handler) http.Handler {
	allowedHosts := make(map[string]struct{}, len(allowed))
	for _, host := range allowed {
		allowedHosts[strings.ToLower(host)] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := allowedHosts[strings.ToLower(r.Host)]; !ok {
			writeError(w, http.StatusForbidden, "forbidden", "unexpected host")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func originGuard(allowed []string, next http.Handler) http.Handler {
	allowedOrigins := make(map[string]struct{}, len(allowed))
	for _, origin := range allowed {
		allowedOrigins[origin] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mutating(r.Method) {
			if _, ok := allowedOrigins[r.Header.Get("Origin")]; !ok {
				writeError(w, http.StatusForbidden, "forbidden", "unexpected origin")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func mutating(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete:
		return true
	}
	return false
}

func spaHandler(assets fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(assets))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" {
			if info, err := fs.Stat(assets, name); err == nil && !info.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		serveIndex(w, assets)
	})
}

func serveIndex(w http.ResponseWriter, assets fs.FS) {
	data, err := fs.ReadFile(assets, indexFile)
	if err != nil {
		http.Error(w, "index.html not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(data); err != nil {
		return
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		http.Error(w, "encode response", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", jsonMIMEType)
	w.WriteHeader(status)
	if _, err := w.Write(data); err != nil {
		return
	}
}

type errorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorBody{Error: message, Code: code})
}
