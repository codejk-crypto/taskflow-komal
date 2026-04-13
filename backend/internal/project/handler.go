package project

import (
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/komalj/taskflow/internal/auth"
	"github.com/komalj/taskflow/internal/httputil"
	"github.com/komalj/taskflow/internal/models"
)

// Handler handles HTTP requests for the projects resource.
type Handler struct {
	repo *Repository
}

// NewHandler creates a new project Handler with its own repository.
func NewHandler(db *sql.DB) *Handler {
	return &Handler{repo: NewRepository(db)}
}

// List returns all projects accessible to the authenticated user.
// A project is accessible if the user owns it or has a task assigned to them in it.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.GetUserID(r)
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	projects, err := h.repo.List(r.Context(), userID)
	if err != nil {
		slog.Error("listing projects", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{"projects": projects})
}

// Create creates a new project owned by the authenticated user.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.GetUserID(r)
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req struct {
		Name        string  `json:"name"`
		Description *string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if strings.TrimSpace(req.Name) == "" {
		httputil.WriteValidationError(w, map[string]string{"name": "is required"})
		return
	}

	p := models.Project{
		ID:          uuid.New(),
		Name:        strings.TrimSpace(req.Name),
		Description: req.Description,
		OwnerID:     userID,
	}

	if err := h.repo.Create(r.Context(), &p); err != nil {
		slog.Error("creating project", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	httputil.WriteJSON(w, http.StatusCreated, p)
}

// Get retrieves a project by ID, including all its tasks.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	_, ok := auth.GetUserID(r)
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, "not found")
		return
	}

	p, err := h.repo.GetByID(r.Context(), id)
	if err != nil {
		slog.Error("getting project", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if p == nil {
		httputil.WriteError(w, http.StatusNotFound, "not found")
		return
	}

	tasks, err := h.repo.GetTasks(r.Context(), id)
	if err != nil {
		slog.Error("getting project tasks", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	result := models.ProjectWithTasks{
		Project: *p,
		Tasks:   tasks,
	}

	httputil.WriteJSON(w, http.StatusOK, result)
}

// Update modifies a project's name and/or description.
// Only the project owner may perform this action.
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
		slog.Error("getting project for update", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if existing == nil {
		httputil.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	if existing.OwnerID != userID {
		httputil.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}

	var req struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) == "" {
		httputil.WriteValidationError(w, map[string]string{"name": "cannot be empty"})
		return
	}

	updated, err := h.repo.Update(r.Context(), id, req.Name, req.Description)
	if err != nil {
		slog.Error("updating project", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if updated == nil {
		httputil.WriteError(w, http.StatusNotFound, "not found")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, updated)
}

// Delete removes a project and all its tasks. Only the project owner may do this.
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
		slog.Error("getting project for delete", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if existing == nil {
		httputil.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	if existing.OwnerID != userID {
		httputil.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}

	if err := h.repo.Delete(r.Context(), id); err != nil {
		slog.Error("deleting project", "error", err)
		httputil.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
