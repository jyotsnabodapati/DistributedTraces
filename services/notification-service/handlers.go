package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"todo-otel/pkg/telemetry"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// NotifyRequest is the payload sent by Task Service (or Postman) to record a notification.
type NotifyRequest struct {
	TaskID      int    `json:"task_id"`
	EventType   string `json:"event_type"`
	Message     string `json:"message"`
	SlowService bool   `json:"slow_service"`
	SlowDB      bool   `json:"slow_db"`
	Fail        bool   `json:"fail"`
}

// Handler holds HTTP handlers for the Notification Service.
type Handler struct {
	repo   *Repository
	tracer trace.Tracer
}

// NewHandler creates a Handler wired with an OpenTelemetry tracer.
func NewHandler(repo *Repository) *Handler {
	return &Handler{
		repo:   repo,
		tracer: otel.Tracer("notification-service"),
	}
}

// HandleHealth returns 200 OK for readiness checks.
func (h *Handler) HandleHealth(w http.ResponseWriter, r *http.Request) {
	telemetry.WriteJSON(w, r, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "notification-service",
	})
}

// HandleNotify simulates notification processing and persists a record to PostgreSQL.
func (h *Handler) HandleNotify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		telemetry.WriteJSON(w, r, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}

	ctx := r.Context()
	var req NotifyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		span := trace.SpanFromContext(ctx)
		span.RecordError(err)
		span.SetStatus(codes.Error, "invalid request body")
		telemetry.WriteJSON(w, r, http.StatusBadRequest, map[string]string{"error": "invalid JSON payload"})
		return
	}

	if req.EventType == "" {
		req.EventType = "TASK_EVENT"
	}
	if req.Message == "" {
		req.Message = "Simulated notification processed"
	}

	// Query params also override flags so Postman can trigger scenarios directly.
	q := r.URL.Query()
	slowService := req.SlowService || q.Get("slow_service") == "true"
	slowDB := req.SlowDB || q.Get("slow_db") == "true"
	fail := req.Fail || q.Get("fail") == "true"

	// Manual child span inside Notification Service (linked to the incoming W3C Trace Context).
	ctx, span := h.tracer.Start(
		ctx,
		"notification.process",
		trace.WithAttributes(
			attribute.Int("task.id", req.TaskID),
			attribute.String("notification.event_type", req.EventType),
			attribute.Bool("simulation.slow_service", slowService),
			attribute.Bool("simulation.slow_db", slowDB),
			attribute.Bool("simulation.fail", fail),
		),
	)
	defer span.End()

	tid := telemetry.TraceID(ctx)

	if slowService {
		span.AddEvent("simulating slow notification service processing")
		select {
		case <-time.After(1200 * time.Millisecond):
		case <-ctx.Done():
			span.RecordError(ctx.Err())
			span.SetStatus(codes.Error, ctx.Err().Error())
			telemetry.WriteJSON(w, r, http.StatusRequestTimeout, map[string]string{"error": "request cancelled"})
			return
		}
	}

	if fail {
		err := errors.New("simulated notification service failure")
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		log.Printf("[notification-service] trace_id=%s simulated error: %v", tid, err)
		telemetry.WriteJSON(w, r, http.StatusInternalServerError, map[string]string{
			"error":    err.Error(),
			"trace_id": tid,
		})
		return
	}

	notification, err := h.repo.Create(ctx, req.TaskID, req.Message, "SENT", slowDB)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		log.Printf("[notification-service] trace_id=%s db error: %v", tid, err)
		telemetry.WriteJSON(w, r, http.StatusInternalServerError, map[string]string{
			"error":    "failed to save notification",
			"trace_id": tid,
		})
		return
	}

	span.SetAttributes(
		attribute.Int("notification.id", notification.ID),
		attribute.String("notification.status", notification.Status),
	)
	log.Printf("[notification-service] trace_id=%s stored notification id=%d task_id=%d status=%s",
		tid, notification.ID, notification.TaskID, notification.Status)

	telemetry.WriteJSON(w, r, http.StatusCreated, map[string]any{
		"notification": notification,
		"trace_id":     tid,
	})
}

// HandleListNotifications returns recent notification records from PostgreSQL.
func (h *Handler) HandleListNotifications(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		telemetry.WriteJSON(w, r, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}

	ctx := r.Context()
	notifications, err := h.repo.ListRecent(ctx)
	if err != nil {
		span := trace.SpanFromContext(ctx)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		telemetry.WriteJSON(w, r, http.StatusInternalServerError, map[string]string{"error": "failed to list notifications"})
		return
	}

	telemetry.WriteJSON(w, r, http.StatusOK, map[string]any{
		"notifications": notifications,
		"trace_id":      telemetry.TraceID(ctx),
	})
}
