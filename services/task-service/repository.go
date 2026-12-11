package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"todo-otel/pkg/telemetry"
)

// ErrTaskNotFound is returned when a requested task ID does not exist.
var ErrTaskNotFound = errors.New("task not found")

// Task represents a To-Do item mapped to the PostgreSQL `tasks` table.
type Task struct {
	ID          int       `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Completed   bool      `json:"completed"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Repository manages PostgreSQL queries for tasks using an OTel-instrumented SQL driver.
type Repository struct {
	db *sql.DB
}

// NewRepository opens an instrumented PostgreSQL connection.
func NewRepository(ctx context.Context, dsn string) (*Repository, error) {
	db, err := telemetry.OpenInstrumentedDB(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return &Repository{db: db}, nil
}

// Close closes the underlying database connection pool.
func (r *Repository) Close() error {
	return r.db.Close()
}

func (r *Repository) maybeSlowDB(ctx context.Context, slowDB bool) error {
	if !slowDB {
		return nil
	}
	// pg_sleep runs inside PostgreSQL so the slow DB span is directly visible in Grafana.
	if _, err := r.db.ExecContext(ctx, "SELECT pg_sleep(1.5)"); err != nil {
		return fmt.Errorf("simulate slow db query: %w", err)
	}
	return nil
}

// Create inserts a new task and returns the created record.
func (r *Repository) Create(ctx context.Context, title, description string, slowDB bool) (*Task, error) {
	if err := r.maybeSlowDB(ctx, slowDB); err != nil {
		return nil, err
	}

	const query = `
		INSERT INTO tasks (title, description, is_completed, created_at, updated_at)
		VALUES ($1, $2, FALSE, NOW(), NOW())
		RETURNING task_id, title, COALESCE(description, ''), is_completed, created_at, updated_at
	`
	var t Task
	err := r.db.QueryRowContext(ctx, query, title, description).Scan(
		&t.ID, &t.Title, &t.Description, &t.Completed, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("insert task: %w", err)
	}
	return &t, nil
}

// List returns all tasks ordered newest first.
func (r *Repository) List(ctx context.Context, slowDB bool) ([]Task, error) {
	if err := r.maybeSlowDB(ctx, slowDB); err != nil {
		return nil, err
	}

	const query = `
		SELECT task_id, title, COALESCE(description, ''), is_completed, created_at, updated_at
		FROM tasks
		ORDER BY created_at DESC
	`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	defer rows.Close()

	tasks := make([]Task, 0)
	for rows.Next() {
		var t Task
		if err := rows.Scan(&t.ID, &t.Title, &t.Description, &t.Completed, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan task: %w", err)
		}
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tasks: %w", err)
	}
	return tasks, nil
}

// GetByID fetches a single task by task_id.
func (r *Repository) GetByID(ctx context.Context, id int, slowDB bool) (*Task, error) {
	if err := r.maybeSlowDB(ctx, slowDB); err != nil {
		return nil, err
	}

	const query = `
		SELECT task_id, title, COALESCE(description, ''), is_completed, created_at, updated_at
		FROM tasks
		WHERE task_id = $1
	`
	var t Task
	err := r.db.QueryRowContext(ctx, query, id).Scan(
		&t.ID, &t.Title, &t.Description, &t.Completed, &t.CreatedAt, &t.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get task %d: %w", id, err)
	}
	return &t, nil
}

// Update modifies a task's title, description, and is_completed status.
func (r *Repository) Update(ctx context.Context, id int, title, description string, completed bool, slowDB bool) (*Task, error) {
	if err := r.maybeSlowDB(ctx, slowDB); err != nil {
		return nil, err
	}

	const query = `
		UPDATE tasks
		SET title = $2, description = $3, is_completed = $4, updated_at = NOW()
		WHERE task_id = $1
		RETURNING task_id, title, COALESCE(description, ''), is_completed, created_at, updated_at
	`
	var t Task
	err := r.db.QueryRowContext(ctx, query, id, title, description, completed).Scan(
		&t.ID, &t.Title, &t.Description, &t.Completed, &t.CreatedAt, &t.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("update task %d: %w", id, err)
	}
	return &t, nil
}

// MarkCompleted marks an existing task as completed.
func (r *Repository) MarkCompleted(ctx context.Context, id int, slowDB bool) (*Task, error) {
	if err := r.maybeSlowDB(ctx, slowDB); err != nil {
		return nil, err
	}

	const query = `
		UPDATE tasks
		SET is_completed = TRUE, updated_at = NOW()
		WHERE task_id = $1
		RETURNING task_id, title, COALESCE(description, ''), is_completed, created_at, updated_at
	`
	var t Task
	err := r.db.QueryRowContext(ctx, query, id).Scan(
		&t.ID, &t.Title, &t.Description, &t.Completed, &t.CreatedAt, &t.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("complete task %d: %w", id, err)
	}
	return &t, nil
}

// Delete removes a task by task_id.
func (r *Repository) Delete(ctx context.Context, id int, slowDB bool) error {
	if err := r.maybeSlowDB(ctx, slowDB); err != nil {
		return err
	}

	res, err := r.db.ExecContext(ctx, `DELETE FROM tasks WHERE task_id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete task %d: %w", id, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("check deleted rows: %w", err)
	}
	if rows == 0 {
		return ErrTaskNotFound
	}
	return nil
}
