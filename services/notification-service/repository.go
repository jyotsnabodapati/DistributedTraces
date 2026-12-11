package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"todo-otel/pkg/telemetry"
)

// Notification represents a simulated notification record in the PostgreSQL `notifications` table.
type Notification struct {
	ID        int       `json:"id"`
	TaskID    int       `json:"task_id"`
	Message   string    `json:"message"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// Repository handles PostgreSQL operations for notifications using an OTel-instrumented SQL driver.
type Repository struct {
	db *sql.DB
}

// NewRepository opens a PostgreSQL connection wrapped with otelsql so every query emits a span.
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

// Create inserts a notification record and optionally runs pg_sleep to simulate a slow DB query.
func (r *Repository) Create(ctx context.Context, taskID int, message, status string, slowDB bool) (*Notification, error) {
	if slowDB {
		// pg_sleep executes inside PostgreSQL so the slow duration appears directly on the DB span.
		if _, err := r.db.ExecContext(ctx, "SELECT pg_sleep(1.5)"); err != nil {
			return nil, fmt.Errorf("simulate slow query: %w", err)
		}
	}

	// Enforce varchar(255) / varchar(30) limits cleanly.
	if len(message) > 255 {
		message = message[:255]
	}
	if len(status) > 30 {
		status = status[:30]
	}

	const query = `
		INSERT INTO notifications (task_id, message, status, created_at)
		VALUES ($1, $2, $3, NOW())
		RETURNING notification_id, task_id, message, status, created_at
	`

	var n Notification
	err := r.db.QueryRowContext(ctx, query, taskID, message, status).Scan(
		&n.ID,
		&n.TaskID,
		&n.Message,
		&n.Status,
		&n.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("insert notification: %w", err)
	}

	return &n, nil
}

// ListRecent returns the 50 most recent notification records.
func (r *Repository) ListRecent(ctx context.Context) ([]Notification, error) {
	const query = `
		SELECT notification_id, task_id, message, status, created_at
		FROM notifications
		ORDER BY created_at DESC
		LIMIT 50
	`

	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query notifications: %w", err)
	}
	defer rows.Close()

	notifications := make([]Notification, 0)
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.TaskID, &n.Message, &n.Status, &n.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan notification: %w", err)
		}
		notifications = append(notifications, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate notifications: %w", err)
	}

	return notifications, nil
}
