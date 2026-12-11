package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"todo-otel/pkg/telemetry"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

type taskPayload struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Completed   bool   `json:"completed"`
}

// Handler holds HTTP handlers for Task Service CRUD operations.
type Handler struct {
	repo     *Repository
	notifier *NotifierClient
	tracer   trace.Tracer
}

// NewHandler creates a Handler with an OpenTelemetry tracer.
func NewHandler(repo *Repository, notifier *NotifierClient) *Handler {
	return &Handler{
		repo:     repo,
		notifier: notifier,
		tracer:   otel.Tracer("task-service"),
	}
}

// HandleHealth returns 200 OK for readiness checks.
func (h *Handler) HandleHealth(w http.ResponseWriter, r *http.Request) {
	telemetry.WriteJSON(w, r, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "task-service",
	})
}

// HandleListTasks returns all tasks. Supports ?slow_db=true and ?fail=true simulations.
func (h *Handler) HandleListTasks(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sim := parseSimulationFlags(r)

	ctx, span := h.tracer.Start(ctx, "task.list", simulationSpanOpt(sim))
	defer span.End()

	if err := h.maybeFailTaskService(ctx, span, sim); err != nil {
		telemetry.WriteJSON(w, r, http.StatusInternalServerError, errorBody(ctx, err.Error()))
		return
	}

	tasks, err := h.repo.List(ctx, sim.SlowDB)
	if err != nil {
		recordAndLogError(ctx, span, "list tasks", err)
		telemetry.WriteJSON(w, r, http.StatusInternalServerError, errorBody(ctx, "failed to list tasks"))
		return
	}

	span.SetAttributes(attribute.Int("task.count", len(tasks)))
	telemetry.WriteJSON(w, r, http.StatusOK, map[string]any{
		"tasks":    tasks,
		"trace_id": telemetry.TraceID(ctx),
	})
}

// HandleGetTask returns a single task by ID.
func (h *Handler) HandleGetTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sim := parseSimulationFlags(r)

	id, err := parseTaskID(r)
	if err != nil {
		span := trace.SpanFromContext(ctx)
		recordAndLogError(ctx, span, "parse task id", err)
		telemetry.WriteJSON(w, r, http.StatusBadRequest, errorBody(ctx, err.Error()))
		return
	}

	ctx, span := h.tracer.Start(ctx, "task.get", simulationSpanOpt(sim, attribute.Int("task.id", id)))
	defer span.End()

	task, err := h.repo.GetByID(ctx, id, sim.SlowDB)
	if err != nil {
		handleRepoError(ctx, w, r, span, "get task", err)
		return
	}

	telemetry.WriteJSON(w, r, http.StatusOK, map[string]any{
		"task":     task,
		"trace_id": telemetry.TraceID(ctx),
	})
}

// HandleCreateTask validates input, persists the task, and notifies Notification Service.
func (h *Handler) HandleCreateTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sim := parseSimulationFlags(r)

	var req taskPayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		span := trace.SpanFromContext(ctx)
		recordAndLogError(ctx, span, "decode create payload", err)
		telemetry.WriteJSON(w, r, http.StatusBadRequest, errorBody(ctx, "invalid JSON payload"))
		return
	}

	// Manual child span 1: input validation.
	if err := h.validateTitle(ctx, req.Title); err != nil {
		telemetry.WriteJSON(w, r, http.StatusBadRequest, errorBody(ctx, err.Error()))
		return
	}

	// Manual child span 2: create task workflow.
	ctx, span := h.tracer.Start(ctx, "task.create", simulationSpanOpt(sim))
	defer span.End()

	if err := h.maybeFailTaskService(ctx, span, sim); err != nil {
		telemetry.WriteJSON(w, r, http.StatusInternalServerError, errorBody(ctx, err.Error()))
		return
	}

	task, err := h.repo.Create(ctx, strings.TrimSpace(req.Title), strings.TrimSpace(req.Description), sim.SlowDB)
	if err != nil {
		recordAndLogError(ctx, span, "create task", err)
		telemetry.WriteJSON(w, r, http.StatusInternalServerError, errorBody(ctx, "failed to create task"))
		return
	}
	span.SetAttributes(attribute.Int("task.id", task.ID))

	if err := h.notifyEvent(ctx, span, task.ID, "TASK_CREATED", fmt.Sprintf("Task '%s' created", task.Title), sim); err != nil {
		telemetry.WriteJSON(w, r, http.StatusBadGateway, map[string]any{
			"error":    err.Error(),
			"task":     task,
			"trace_id": telemetry.TraceID(ctx),
		})
		return
	}

	telemetry.WriteJSON(w, r, http.StatusCreated, map[string]any{
		"task":     task,
		"trace_id": telemetry.TraceID(ctx),
	})
}

// HandleUpdateTask updates an existing task and notifies Notification Service.
func (h *Handler) HandleUpdateTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sim := parseSimulationFlags(r)

	id, err := parseTaskID(r)
	if err != nil {
		span := trace.SpanFromContext(ctx)
		recordAndLogError(ctx, span, "parse task id", err)
		telemetry.WriteJSON(w, r, http.StatusBadRequest, errorBody(ctx, err.Error()))
		return
	}

	var req taskPayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		span := trace.SpanFromContext(ctx)
		recordAndLogError(ctx, span, "decode update payload", err)
		telemetry.WriteJSON(w, r, http.StatusBadRequest, errorBody(ctx, "invalid JSON payload"))
		return
	}

	if err := h.validateTitle(ctx, req.Title); err != nil {
		telemetry.WriteJSON(w, r, http.StatusBadRequest, errorBody(ctx, err.Error()))
		return
	}

	ctx, span := h.tracer.Start(ctx, "task.update", simulationSpanOpt(sim, attribute.Int("task.id", id)))
	defer span.End()

	if err := h.maybeFailTaskService(ctx, span, sim); err != nil {
		telemetry.WriteJSON(w, r, http.StatusInternalServerError, errorBody(ctx, err.Error()))
		return
	}

	task, err := h.repo.Update(ctx, id, strings.TrimSpace(req.Title), strings.TrimSpace(req.Description), req.Completed, sim.SlowDB)
	if err != nil {
		handleRepoError(ctx, w, r, span, "update task", err)
		return
	}

	if err := h.notifyEvent(ctx, span, task.ID, "TASK_UPDATED", fmt.Sprintf("Task '%s' updated", task.Title), sim); err != nil {
		telemetry.WriteJSON(w, r, http.StatusBadGateway, map[string]any{
			"error":    err.Error(),
			"task":     task,
			"trace_id": telemetry.TraceID(ctx),
		})
		return
	}

	telemetry.WriteJSON(w, r, http.StatusOK, map[string]any{
		"task":     task,
		"trace_id": telemetry.TraceID(ctx),
	})
}

// HandleCompleteTask marks a task as completed and notifies Notification Service.
func (h *Handler) HandleCompleteTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sim := parseSimulationFlags(r)

	id, err := parseTaskID(r)
	if err != nil {
		span := trace.SpanFromContext(ctx)
		recordAndLogError(ctx, span, "parse task id", err)
		telemetry.WriteJSON(w, r, http.StatusBadRequest, errorBody(ctx, err.Error()))
		return
	}

	ctx, span := h.tracer.Start(ctx, "task.complete", simulationSpanOpt(sim, attribute.Int("task.id", id)))
	defer span.End()

	if err := h.maybeFailTaskService(ctx, span, sim); err != nil {
		telemetry.WriteJSON(w, r, http.StatusInternalServerError, errorBody(ctx, err.Error()))
		return
	}

	task, err := h.repo.MarkCompleted(ctx, id, sim.SlowDB)
	if err != nil {
		handleRepoError(ctx, w, r, span, "complete task", err)
		return
	}

	if err := h.notifyEvent(ctx, span, task.ID, "TASK_COMPLETED", fmt.Sprintf("Task '%s' marked completed", task.Title), sim); err != nil {
		telemetry.WriteJSON(w, r, http.StatusBadGateway, map[string]any{
			"error":    err.Error(),
			"task":     task,
			"trace_id": telemetry.TraceID(ctx),
		})
		return
	}

	telemetry.WriteJSON(w, r, http.StatusOK, map[string]any{
		"task":     task,
		"trace_id": telemetry.TraceID(ctx),
	})
}

// HandleDeleteTask deletes a task and notifies Notification Service.
func (h *Handler) HandleDeleteTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sim := parseSimulationFlags(r)

	id, err := parseTaskID(r)
	if err != nil {
		span := trace.SpanFromContext(ctx)
		recordAndLogError(ctx, span, "parse task id", err)
		telemetry.WriteJSON(w, r, http.StatusBadRequest, errorBody(ctx, err.Error()))
		return
	}

	ctx, span := h.tracer.Start(ctx, "task.delete", simulationSpanOpt(sim, attribute.Int("task.id", id)))
	defer span.End()

	if err := h.maybeFailTaskService(ctx, span, sim); err != nil {
		telemetry.WriteJSON(w, r, http.StatusInternalServerError, errorBody(ctx, err.Error()))
		return
	}

	if err := h.repo.Delete(ctx, id, sim.SlowDB); err != nil {
		handleRepoError(ctx, w, r, span, "delete task", err)
		return
	}

	if err := h.notifyEvent(ctx, span, id, "TASK_DELETED", fmt.Sprintf("Task #%d deleted", id), sim); err != nil {
		telemetry.WriteJSON(w, r, http.StatusBadGateway, errorBody(ctx, err.Error()))
		return
	}

	telemetry.WriteJSON(w, r, http.StatusOK, map[string]any{
		"deleted":  true,
		"id":       id,
		"trace_id": telemetry.TraceID(ctx),
	})
}

func (h *Handler) validateTitle(ctx context.Context, title string) error {
	_, span := h.tracer.Start(ctx, "task.validate")
	defer span.End()

	if strings.TrimSpace(title) == "" {
		err := errors.New("title is required")
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	span.SetAttributes(attribute.Int("task.title_length", len(strings.TrimSpace(title))))
	return nil
}

func (h *Handler) maybeFailTaskService(ctx context.Context, span trace.Span, sim SimulationFlags) error {
	if sim.SlowService {
		// Short local processing delay on Task Service only when testing slow downstream separately?
		// Keep SlowService focused on Notification Service so Grafana highlights cross-service latency,
		// while recording the simulation flag on the parent span.
		span.AddEvent("downstream slow_service simulation requested")
	}
	if !sim.Fail {
		return nil
	}
	// Small pause before failing makes the error span clearly visible on the timeline.
	select {
	case <-time.After(80 * time.Millisecond):
	case <-ctx.Done():
	}
	err := errors.New("simulated task service failure")
	recordAndLogError(ctx, span, "simulated failure", err)
	return err
}

func (h *Handler) notifyEvent(ctx context.Context, parentSpan trace.Span, taskID int, eventType, message string, sim SimulationFlags) error {
	err := h.notifier.SendNotification(ctx, taskID, eventType, message, sim)
	if err != nil {
		recordAndLogError(ctx, parentSpan, "notify downstream", err)
		return err
	}
	return nil
}

func parseTaskID(r *http.Request) (int, error) {
	raw := r.PathValue("id")
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid task id")
	}
	return id, nil
}

func parseSimulationFlags(r *http.Request) SimulationFlags {
	q := r.URL.Query()
	return SimulationFlags{
		SlowDB:       q.Get("slow_db") == "true" || r.Header.Get("X-Simulate-Slow-DB") == "true",
		SlowService:  q.Get("slow_service") == "true" || r.Header.Get("X-Simulate-Slow-Service") == "true",
		SlowNotifyDB: q.Get("slow_notify_db") == "true",
		Fail:         q.Get("fail") == "true" || r.Header.Get("X-Simulate-Error") == "true",
		FailNotify:   q.Get("fail_notify") == "true",
	}
}

func simulationSpanOpt(sim SimulationFlags, extra ...attribute.KeyValue) trace.SpanStartOption {
	attrs := append([]attribute.KeyValue{
		attribute.Bool("simulation.slow_db", sim.SlowDB),
		attribute.Bool("simulation.slow_service", sim.SlowService),
		attribute.Bool("simulation.slow_notify_db", sim.SlowNotifyDB),
		attribute.Bool("simulation.fail", sim.Fail),
		attribute.Bool("simulation.fail_notify", sim.FailNotify),
	}, extra...)
	return trace.WithAttributes(attrs...)
}

func handleRepoError(ctx context.Context, w http.ResponseWriter, r *http.Request, span trace.Span, op string, err error) {
	recordAndLogError(ctx, span, op, err)
	if errors.Is(err, ErrTaskNotFound) {
		telemetry.WriteJSON(w, r, http.StatusNotFound, errorBody(ctx, "task not found"))
		return
	}
	telemetry.WriteJSON(w, r, http.StatusInternalServerError, errorBody(ctx, "database operation failed"))
}

func recordAndLogError(ctx context.Context, span trace.Span, op string, err error) {
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
	log.Printf("[task-service] trace_id=%s op=%s err=%v", telemetry.TraceID(ctx), op, err)
}

func errorBody(ctx context.Context, msg string) map[string]string {
	return map[string]string{
		"error":    msg,
		"trace_id": telemetry.TraceID(ctx),
	}
}

