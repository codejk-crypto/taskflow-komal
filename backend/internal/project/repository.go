package project

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"
	"github.com/komalj/taskflow/internal/models"
)

// Repository handles all database operations for projects.
type Repository struct {
	db *sql.DB
}

// NewRepository creates a new project Repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// List returns all projects that the user owns or has tasks assigned to them in.
func (r *Repository) List(ctx context.Context, userID uuid.UUID) ([]models.Project, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT p.id, p.name, p.description, p.owner_id, p.created_at
		FROM projects p
		LEFT JOIN tasks t ON t.project_id = p.id
		WHERE p.owner_id = $1 OR t.assignee_id = $1
		ORDER BY p.created_at DESC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("querying projects: %w", err)
	}
	defer rows.Close()

	var projects []models.Project
	for rows.Next() {
		var p models.Project
		var desc sql.NullString
		if err := rows.Scan(&p.ID, &p.Name, &desc, &p.OwnerID, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning project: %w", err)
		}
		if desc.Valid {
			p.Description = &desc.String
		}
		projects = append(projects, p)
	}
	if projects == nil {
		projects = []models.Project{}
	}
	return projects, rows.Err()
}

// Create inserts a new project and populates the created_at timestamp.
func (r *Repository) Create(ctx context.Context, p *models.Project) error {
	var desc sql.NullString
	if p.Description != nil {
		desc = sql.NullString{String: *p.Description, Valid: true}
	}
	return r.db.QueryRowContext(ctx, `
		INSERT INTO projects (id, name, description, owner_id, created_at)
		VALUES ($1, $2, $3, $4, NOW())
		RETURNING created_at
	`, p.ID, p.Name, desc, p.OwnerID).Scan(&p.CreatedAt)
}

// GetByID retrieves a single project by its UUID. Returns nil if not found.
func (r *Repository) GetByID(ctx context.Context, id uuid.UUID) (*models.Project, error) {
	var p models.Project
	var desc sql.NullString
	err := r.db.QueryRowContext(ctx, `
		SELECT id, name, description, owner_id, created_at
		FROM projects WHERE id = $1
	`, id).Scan(&p.ID, &p.Name, &desc, &p.OwnerID, &p.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("getting project: %w", err)
	}
	if desc.Valid {
		p.Description = &desc.String
	}
	return &p, nil
}

// Update modifies name and/or description of a project. COALESCE keeps existing
// values when the caller passes nil for a field.
func (r *Repository) Update(ctx context.Context, id uuid.UUID, name, description *string) (*models.Project, error) {
	var sqlDesc sql.NullString
	if description != nil {
		sqlDesc = sql.NullString{String: *description, Valid: true}
	}

	var p models.Project
	var desc sql.NullString
	err := r.db.QueryRowContext(ctx, `
		UPDATE projects
		SET name        = COALESCE($2, name),
		    description = CASE WHEN $3::boolean THEN $4 ELSE description END
		WHERE id = $1
		RETURNING id, name, description, owner_id, created_at
	`, id, name, description != nil, sqlDesc).
		Scan(&p.ID, &p.Name, &desc, &p.OwnerID, &p.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("updating project: %w", err)
	}
	if desc.Valid {
		p.Description = &desc.String
	}
	return &p, nil
}

// Delete removes a project (cascades to tasks via FK constraint).
func (r *Repository) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM projects WHERE id = $1`, id)
	return err
}

// GetTasks returns all tasks belonging to a project.
func (r *Repository) GetTasks(ctx context.Context, projectID uuid.UUID) ([]models.Task, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, title, description, status, priority,
		       project_id, assignee_id, created_by, due_date, created_at, updated_at
		FROM tasks
		WHERE project_id = $1
		ORDER BY created_at DESC
	`, projectID)
	if err != nil {
		return nil, fmt.Errorf("querying tasks: %w", err)
	}
	defer rows.Close()
	return scanTasks(rows)
}

// scanTasks is a helper that scans task rows into a slice.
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
