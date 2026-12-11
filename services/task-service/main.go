package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"todo-otel/pkg/telemetry"
)

func main() {
	port := getEnv("PORT", "8081")
	serviceName := getEnv("SERVICE_NAME", "task-service")
	otlpEndpoint := getEnv("OTEL_EXPORTER_OTLP_ENDPOINT", "otel-collector:4317")
	dsn := getEnv("DATABASE_URL", "postgres://todo:todo_password@postgres:5432/todo_db?sslmode=disable")
	notificationURL := getEnv("NOTIFICATION_SERVICE_URL", "http://notification-service:8082")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownTracer, err := telemetry.InitTracer(ctx, serviceName, otlpEndpoint)
	if err != nil {
		log.Fatalf("[%s] init tracer: %v", serviceName, err)
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdownTracer(flushCtx); err != nil {
			log.Printf("[%s] shutdown tracer: %v", serviceName, err)
		}
	}()

	repo, err := NewRepository(ctx, dsn)
	if err != nil {
		log.Fatalf("[%s] init repository: %v", serviceName, err)
	}
	defer repo.Close()

	notifier := NewNotifierClient(notificationURL)
	h := NewHandler(repo, notifier)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.HandleHealth)
	mux.HandleFunc("GET /tasks", h.HandleListTasks)
	mux.HandleFunc("POST /tasks", h.HandleCreateTask)
	mux.HandleFunc("GET /tasks/{id}", h.HandleGetTask)
	mux.HandleFunc("PUT /tasks/{id}", h.HandleUpdateTask)
	mux.HandleFunc("PATCH /tasks/{id}/complete", h.HandleCompleteTask)
	mux.HandleFunc("DELETE /tasks/{id}", h.HandleDeleteTask)

	// CORS wraps the OTel HTTP handler so browser OPTIONS preflights succeed without noisy traces.
	handler := corsMiddleware(telemetry.WrapHTTPHandler(mux, serviceName))

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("[%s] listening on :%s", serviceName, port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[%s] server error: %v", serviceName, err)
		}
	}()

	<-ctx.Done()
	log.Printf("[%s] shutting down gracefully...", serviceName)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[%s] http shutdown: %v", serviceName, err)
	}
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Simulate-Slow-DB, X-Simulate-Slow-Service, X-Simulate-Error")
		w.Header().Set("Access-Control-Expose-Headers", "X-Trace-ID")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

