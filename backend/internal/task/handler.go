package task

import (
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/komalj/taskflow/internal/auth"
	"github.com/komalj/taskflow/internal/httputil"
	"github.com/komalj/taskflow/internal/models"
)

// Handler handles HTTP requests for the tasks resource.
type Handler struct {
	repo *Repository
}

// NewHandler creates a new task Handler.
func NewHandler(db *sql.DB) *Handler {
	return &Handler{repo: NewRepository(db)}
}

var validStatuses = map[string]bool{"todo": true, "in_progress": true, "done": true}
var validPriorities = map[string]bool{"low": true, "medium": true, "high": true}

// List returns tasks for a project, supporting ?status= and ?assignee= filters
// and ?page= / ?limit= pagination.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	_, ok := auth.GetUserID(r)
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	projectID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, "not found")
		return
	}

	f := ListFilter{}

	if s := r.URL.Query().Get("status"); s != "" {
		if !validStatuses[s] {
			httputil.WriteValidationError(w, map[string]string{"status": "must be todo, in_progress, or done"})
			return
		}
		f.Status = &s
	}
	if a := r.URL.Query().Get("assignee"); a != "" {
		id, err := uuid.Parse(a)
		if err != nil {
			httputil.WriteValidationError(w, map[string]string{"assignee": "must be a valid UUID"})
			return
		}
		f.AssigneeID = &id
	}

	f.Page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	f.Limit, _ = strconv.Atoi(r.URL.Query().Get("limit"))

	tasks, total, err := h.repo.List(r.Context(), projectID, f)
	if err != nil {
		slog.Error("listing tasks", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"tasks": tasks,
		"meta": map[string]any{
			"total": total,
			"page":  maxInt(f.Page, 1),
			"limit": f.Limit,
		},
	})
}

// Create adds a new task to a project.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.GetUserID(r)
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	projectID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, "not found")
		return
	}

	var req struct {
		Title       string  `json:"title"`
		Description *string `json:"description"`
		Status      string  `json:"status"`
		Priority    string  `json:"priority"`
		AssigneeID  *string `json:"assignee_id"`
		DueDate     *string `json:"due_date"` // ISO date: "2026-04-15"
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	fields := map[string]string{}
	if strings.TrimSpace(req.Title) == "" {
		fields["title"] = "is required"
	}
	if req.Status != "" && !validStatuses[req.Status] {
		fields["status"] = "must be todo, in_progress, or done"
	}
	if req.Priority != "" && !validPriorities[req.Priority] {
		fields["priority"] = "must be low, medium, or high"
	}
	if len(fields) > 0 {
		httputil.WriteValidationError(w, fields)
		return
	}

	// Apply defaults.
	if req.Status == "" {
		req.Status = "todo"
	}
	if req.Priority == "" {
		req.Priority = "medium"
	}

	t := models.Task{
		ID:          uuid.New(),
		Title:       strings.TrimSpace(req.Title),
		Description: req.Description,
		Status:      req.Status,
		Priority:    req.Priority,
		ProjectID:   projectID,
		CreatedBy:   userID,
	}

	if req.AssigneeID != nil && *req.AssigneeID != "" {
		id, err := uuid.Parse(*req.AssigneeID)
		if err != nil {
			httputil.WriteValidationError(w, map[string]string{"assignee_id": "must be a valid UUID"})
			return
		}
		t.AssigneeID = &id
	}
	if req.DueDate != nil && *req.DueDate != "" {
		due, err := time.Parse("2006-01-02", *req.DueDate)
		if err != nil {
			httputil.WriteValidationError(w, map[string]string{"due_date": "must be in YYYY-MM-DD format"})
			return
		}
		t.DueDate = &due
	}

	if err := h.repo.Create(r.Context(), &t); err != nil {
		slog.Error("creating task", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	httputil.WriteJSON(w, http.StatusCreated, t)
}

// Update applies a partial update to a task.
// Any field omitted from the request body is left unchanged.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.GetUserID(r)
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, "not found")
		return
	}

	existing, err := h.repo.GetByID(r.Context(), id)
	if err != nil {
		slog.Error("getting task for update", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if existing == nil {
		httputil.WriteError(w, http.StatusNotFound, "not found")
		return
	}

	// Task update is allowed by the project owner or task creator.
	ownerID, err := h.repo.GetProjectOwner(r.Context(), id)
	if err != nil && err != sql.ErrNoRows {
		slog.Error("getting project owner", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if existing.CreatedBy != userID && ownerID != userID {
		httputil.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}

	// Use a raw JSON map so we can distinguish "field not provided" from "field set to null".
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	f := UpdateFields{}
	fields := map[string]string{}

	if v, ok := raw["title"]; ok {
		var s string
		_ = json.Unmarshal(v, &s)
		if strings.TrimSpace(s) == "" {
			fields["title"] = "cannot be empty"
		}
		f.Title = &s
	}
	if v, ok := raw["description"]; ok {
		var s string
		_ = json.Unmarshal(v, &s)
		f.Description = &s
	}
	if v, ok := raw["status"]; ok {
		var s string
		_ = json.Unmarshal(v, &s)
		if !validStatuses[s] {
			fields["status"] = "must be todo, in_progress, or done"
		}
		f.Status = &s
	}
	if v, ok := raw["priority"]; ok {
		var s string
		_ = json.Unmarshal(v, &s)
		if !validPriorities[s] {
			fields["priority"] = "must be low, medium, or high"
		}
		f.Priority = &s
	}
	if v, ok := raw["assignee_id"]; ok {
		// null JSON value means clear the assignee.
		if string(v) == "null" {
			empty := ""
			f.AssigneeID = &empty
		} else {
			var s string
			_ = json.Unmarshal(v, &s)
			if _, err := uuid.Parse(s); err != nil {
				fields["assignee_id"] = "must be a valid UUID or null"
			}
			f.AssigneeID = &s
		}
	}
	if v, ok := raw["due_date"]; ok {
		if string(v) == "null" {
			f.ClearDueDate = true
		} else {
			var s string
			_ = json.Unmarshal(v, &s)
			due, err := time.Parse("2006-01-02", s)
			if err != nil {
				fields["due_date"] = "must be in YYYY-MM-DD format or null"
			} else {
				f.DueDate = &due
			}
		}
	}

	if len(fields) > 0 {
		httputil.WriteValidationError(w, fields)
		return
	}

	updated, err := h.repo.Update(r.Context(), id, f)
	if err != nil {
		slog.Error("updating task", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if updated == nil {
		httputil.WriteError(w, http.StatusNotFound, "not found")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, updated)
}

// Delete removes a task. Only the project owner or task creator may do this.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.GetUserID(r)
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, "not found")
		return
	}

	existing, err := h.repo.GetByID(r.Context(), id)
	if err != nil {
		slog.Error("getting task for delete", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if existing == nil {
		httputil.WriteError(w, http.StatusNotFound, "not found")
		return
	}

	ownerID, err := h.repo.GetProjectOwner(r.Context(), id)
	if err != nil && err != sql.ErrNoRows {
		slog.Error("getting project owner for task delete", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if existing.CreatedBy != userID && ownerID != userID {
		httputil.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}

	if err := h.repo.Delete(r.Context(), id); err != nil {
		slog.Error("deleting task", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Stats returns task counts by status and by assignee for a project (bonus endpoint).
func (h *Handler) Stats(w http.ResponseWriter, r *http.Request) {
	_, ok := auth.GetUserID(r)
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	projectID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, "not found")
		return
	}

	stats, err := h.repo.Stats(r.Context(), projectID)
	if err != nil {
		slog.Error("getting task stats", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, stats)
}

// maxInt returns the larger of two ints.
// (Go 1.21+ has a built-in max, but we keep this for clarity in older toolchains.)
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
