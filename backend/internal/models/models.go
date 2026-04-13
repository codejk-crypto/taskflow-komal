package models

import (
	"time"

	"github.com/google/uuid"
)

// User represents a registered user of the system.
type User struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

// Project represents a container for tasks, owned by a user.
type Project struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description *string   `json:"description,omitempty"`
	OwnerID     uuid.UUID `json:"owner_id"`
	CreatedAt   time.Time `json:"created_at"`
}

// ProjectWithTasks embeds Project and includes its associated tasks.
type ProjectWithTasks struct {
	Project
	Tasks []Task `json:"tasks"`
}

// Task represents a unit of work within a project.
type Task struct {
	ID          uuid.UUID  `json:"id"`
	Title       string     `json:"title"`
	Description *string    `json:"description,omitempty"`
	Status      string     `json:"status"`
	Priority    string     `json:"priority"`
	ProjectID   uuid.UUID  `json:"project_id"`
	AssigneeID  *uuid.UUID `json:"assignee_id,omitempty"`
	CreatedBy   uuid.UUID  `json:"created_by"`
	DueDate     *time.Time `json:"due_date,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// TaskStats holds aggregated task counts for a project.
type TaskStats struct {
	Total      int                    `json:"total"`
	ByStatus   map[string]int         `json:"by_status"`
	ByAssignee map[string]AssigneeStat `json:"by_assignee"`
}

// AssigneeStat holds per-assignee task counts.
type AssigneeStat struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}
