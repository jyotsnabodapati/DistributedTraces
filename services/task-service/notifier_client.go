package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// SimulationFlags controls latency and error injection across services and databases.
type SimulationFlags struct {
	SlowDB       bool `json:"slow_db"`
	SlowService  bool `json:"slow_service"`
	SlowNotifyDB bool `json:"slow_notify_db"`
	Fail         bool `json:"fail"`
	FailNotify   bool `json:"fail_notify"`
}

// NotifierClient sends HTTP requests to Notification Service using otelhttp.NewTransport.
// This automatically creates an outgoing HTTP span and injects the W3C traceparent header.
type NotifierClient struct {
	baseURL string
	client  *http.Client
}

// NewNotifierClient creates an OTel-instrumented HTTP client targeting Notification Service.
func NewNotifierClient(baseURL string) *NotifierClient {
	return &NotifierClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		client: &http.Client{
			Timeout:   6 * time.Second,
			Transport: otelhttp.NewTransport(http.DefaultTransport),
		},
	}
}

type notifyPayload struct {
	TaskID      int    `json:"task_id"`
	EventType   string `json:"event_type"`
	Message     string `json:"message"`
	SlowService bool   `json:"slow_service"`
	SlowDB      bool   `json:"slow_db"`
	Fail        bool   `json:"fail"`
}

// SendNotification dispatches a task event to Notification Service, propagating the active trace context.
func (c *NotifierClient) SendNotification(ctx context.Context, taskID int, eventType, message string, sim SimulationFlags) error {
	payload := notifyPayload{
		TaskID:      taskID,
		EventType:   eventType,
		Message:     message,
		SlowService: sim.SlowService,
		SlowDB:      sim.SlowNotifyDB,
		Fail:        sim.FailNotify,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal notification payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/notify", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create notification request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("call notification service: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusBadRequest {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("notification service returned %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	return nil
}

