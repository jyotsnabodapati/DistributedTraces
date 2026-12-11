package telemetry

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/XSAM/otelsql"
	_ "github.com/lib/pq"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// OpenInstrumentedDB opens a PostgreSQL connection wrapped with otelsql so every SQL query emits a span.
func OpenInstrumentedDB(ctx context.Context, dsn string) (*sql.DB, error) {
	db, err := otelsql.Open(
		"postgres",
		dsn,
		otelsql.WithAttributes(semconv.DBSystemPostgreSQL),
	)
	if err != nil {
		return nil, fmt.Errorf("open instrumented postgres: %w", err)
	}

	// Retry briefly while PostgreSQL finishes initializing in Docker Compose.
	for attempt := 1; attempt <= 10; attempt++ {
		if err = db.PingContext(ctx); err == nil {
			return db, nil
		}
		select {
		case <-ctx.Done():
			_ = db.Close()
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}

	_ = db.Close()
	return nil, fmt.Errorf("connect to postgres after retries: %w", err)
}

