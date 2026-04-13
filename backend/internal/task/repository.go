package task

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/komalj/taskflow/internal/models"
)

// Repository handles all database operations for tasks.
type Repository struct {
	db *sql.DB
}

// NewRepository creates a new task Repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// ListFilter holds optional filters for listing tasks.
type ListFilter struct {
	Status     *string
	AssigneeID *uuid.UUID
	Page       int
	Limit      int
}

// List returns tasks for a project, with optional filters and pagination.
func (r *Repository) List(ctx context.Context, projectID uuid.UUID, f ListFilter) ([]models.Task, int, error) {
	where := []string{"project_id = $1"}
	args := []any{projectID}
	idx := 2

	if f.Status != nil {
		where = append(where, fmt.Sprintf("status = $%d", idx))
		args = append(args, *f.Status)
		idx++
	}
	if f.AssigneeID != nil {
		where = append(where, fmt.Sprintf("assignee_id = $%d", idx))
		args = append(args, *f.AssigneeID)
		idx++
	}

	whereClause := "WHERE " + strings.Join(where, " AND ")

	// Count for pagination.
	var total int
	if err := r.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT COUNT(*) FROM tasks %s`, whereClause), args...,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting tasks: %w", err)
	}

	// Default pagination.
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 20
	}
	if f.Page < 1 {
		f.Page = 1
	}
	offset := (f.Page - 1) * f.Limit

	query := fmt.Sprintf(`
		SELECT id, title, description, status, priority,
		       project_id, assignee_id, created_by, due_date, created_at, updated_at
		FROM tasks %s
		ORDER BY created_at DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, idx, idx+1)
	args = append(args, f.Limit, offset)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("querying tasks: %w", err)
	}
	defer rows.Close()

	tasks, err := scanTasks(rows)
	return tasks, total, err
}

// Create inserts a new task.
func (r *Repository) Create(ctx context.Context, t *models.Task) error {
	var desc sql.NullString
	if t.Description != nil {
		desc = sql.NullString{String: *t.Description, Valid: true}
	}
	var assigneeID sql.NullString
	if t.AssigneeID != nil {
		assigneeID = sql.NullString{String: t.AssigneeID.String(), Valid: true}
	}
	var dueDate sql.NullTime
	if t.DueDate != nil {
		dueDate = sql.NullTime{Time: *t.DueDate, Valid: true}
	}

	return r.db.QueryRowContext(ctx, `
		INSERT INTO tasks
		  (id, title, description, status, priority, project_id, assignee_id, created_by, due_date, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW(), NOW())
		RETURNING created_at, updated_at
	`, t.ID, t.Title, desc, t.Status, t.Priority,
		t.ProjectID, assigneeID, t.CreatedBy, dueDate,
	).Scan(&t.CreatedAt, &t.UpdatedAt)
}

// GetByID retrieves a task by its UUID. Returns nil if not found.
func (r *Repository) GetByID(ctx context.Context, id uuid.UUID) (*models.Task, error) {
	var t models.Task
	var desc sql.NullString
	var assigneeID sql.NullString
	var dueDate sql.NullTime

	err := r.db.QueryRowContext(ctx, `
		SELECT id, title, description, status, priority,
		       project_id, assignee_id, created_by, due_date, created_at, updated_at
		FROM tasks WHERE id = $1
	`, id).Scan(
		&t.ID, &t.Title, &desc, &t.Status, &t.Priority,
		&t.ProjectID, &assigneeID, &t.CreatedBy, &dueDate,
		&t.CreatedAt, &t.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("getting task: %w", err)
	}
	if desc.Valid {
		t.Description = &desc.String
	}
	if assigneeID.Valid {
		id, _ := uuid.Parse(assigneeID.String)
		t.AssigneeID = &id
	}
	if dueDate.Valid {
		t.DueDate = &dueDate.Time
	}
	return &t, nil
}

// UpdateFields holds the patch payload for a task update.
type UpdateFields struct {
	Title       *string
	Description *string
	Status      *string
	Priority    *string
	AssigneeID  *string // "null" means clear the assignee
	DueDate     *time.Time
	ClearDueDate bool
}

// Update applies a partial update to a task and returns the updated record.
func (r *Repository) Update(ctx context.Context, id uuid.UUID, f UpdateFields) (*models.Task, error) {
	// Build the SET clause dynamically to only touch provided fields.
	sets := []string{"updated_at = NOW()"}
	args := []any{}
	idx := 1

	push := func(col string, val any) {
		sets = append(sets, fmt.Sprintf("%s = $%d", col, idx))
		args = append(args, val)
		idx++
	}

	if f.Title != nil {
		push("title", *f.Title)
	}
	if f.Description != nil {
		push("description", *f.Description)
	}
	if f.Status != nil {
		push("status", *f.Status)
	}
	if f.Priority != nil {
		push("priority", *f.Priority)
	}
	if f.AssigneeID != nil {
		if *f.AssigneeID == "" {
			push("assignee_id", nil)
		} else {
			push("assignee_id", *f.AssigneeID)
		}
	}
	if f.ClearDueDate {
		push("due_date", nil)
	} else if f.DueDate != nil {
		push("due_date", *f.DueDate)
	}

	args = append(args, id)
	query := fmt.Sprintf(`
		UPDATE tasks SET %s WHERE id = $%d
		RETURNING id, title, description, status, priority,
		          project_id, assignee_id, created_by, due_date, created_at, updated_at
	`, strings.Join(sets, ", "), idx)

	var t models.Task
	var desc sql.NullString
	var assigneeID sql.NullString
	var dueDate sql.NullTime

	err := r.db.QueryRowContext(ctx, query, args...).Scan(
		&t.ID, &t.Title, &desc, &t.Status, &t.Priority,
		&t.ProjectID, &assigneeID, &t.CreatedBy, &dueDate,
		&t.CreatedAt, &t.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("updating task: %w", err)
	}
	if desc.Valid {
		t.Description = &desc.String
	}
	if assigneeID.Valid {
		parsed, _ := uuid.Parse(assigneeID.String)
		t.AssigneeID = &parsed
	}
	if dueDate.Valid {
		t.DueDate = &dueDate.Time
	}
	return &t, nil
}

// Delete removes a task by ID.
func (r *Repository) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM tasks WHERE id = $1`, id)
	return err
}

// GetProjectOwner returns the owner_id of the project a task belongs to.
func (r *Repository) GetProjectOwner(ctx context.Context, taskID uuid.UUID) (uuid.UUID, error) {
	var ownerID uuid.UUID
	err := r.db.QueryRowContext(ctx, `
		SELECT p.owner_id
		FROM tasks t
		JOIN projects p ON p.id = t.project_id
		WHERE t.id = $1
	`, taskID).Scan(&ownerID)
	if err != nil {
		return uuid.Nil, err
	}
	return ownerID, nil
}

// Stats returns aggregated task counts by status and by assignee for a project.
func (r *Repository) Stats(ctx context.Context, projectID uuid.UUID) (*models.TaskStats, error) {
	stats := &models.TaskStats{
		ByStatus:   map[string]int{},
		ByAssignee: map[string]models.AssigneeStat{},
	}

	// Count by status.
	rows, err := r.db.QueryContext(ctx, `
		SELECT status, COUNT(*) FROM tasks
		WHERE project_id = $1
		GROUP BY status
	`, projectID)
	if err != nil {
		return nil, fmt.Errorf("querying status stats: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, err
		}
		stats.ByStatus[status] = count
		stats.Total += count
	}
	rows.Close()

	// Count by assignee.
	assigneeRows, err := r.db.QueryContext(ctx, `
		SELECT u.id, u.name, COUNT(t.id)
		FROM tasks t
		JOIN users u ON u.id = t.assignee_id
		WHERE t.project_id = $1 AND t.assignee_id IS NOT NULL
		GROUP BY u.id, u.name
	`, projectID)
	if err != nil {
		return nil, fmt.Errorf("querying assignee stats: %w", err)
	}
	defer assigneeRows.Close()
	for assigneeRows.Next() {
		var uid uuid.UUID
		var name string
		var count int
		if err := assigneeRows.Scan(&uid, &name, &count); err != nil {
			return nil, err
		}
		stats.ByAssignee[uid.String()] = models.AssigneeStat{Name: name, Count: count}
	}

	return stats, assigneeRows.Err()
}

// scanTasks is a shared helper that scans task rows into a slice.
func scanTasks(rows *sql.Rows) ([]models.Task, error) {
	var tasks []models.Task
	for rows.Next() {
		var t models.Task
		var desc sql.NullString
		var assigneeID sql.NullString
		var dueDate sql.NullTime
		if err := rows.Scan(
			&t.ID, &t.Title, &desc, &t.Status, &t.Priority,
			&t.ProjectID, &assigneeID, &t.CreatedBy, &dueDate,
			&t.CreatedAt, &t.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning task: %w", err)
		}
		if desc.Valid {
			t.Description = &desc.String
		}
		if assigneeID.Valid {
			id, _ := uuid.Parse(assigneeID.String)
			t.AssigneeID = &id
		}
		if dueDate.Valid {
			t.DueDate = &dueDate.Time
		}
		tasks = append(tasks, t)
	}
	if tasks == nil {
		tasks = []models.Task{}
	}
	return tasks, rows.Err()
}
