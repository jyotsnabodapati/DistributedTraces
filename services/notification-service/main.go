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
	port := getEnv("PORT", "8082")
	serviceName := getEnv("SERVICE_NAME", "notification-service")
	otlpEndpoint := getEnv("OTEL_EXPORTER_OTLP_ENDPOINT", "otel-collector:4317")
	dsn := getEnv("DATABASE_URL", "postgres://todo:todo_password@postgres:5432/todo_db?sslmode=disable")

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

	h := NewHandler(repo)
	mux := http.NewServeMux()
	mux.HandleFunc("/health", h.HandleHealth)
	mux.HandleFunc("/notify", h.HandleNotify)
	mux.HandleFunc("/notifications", h.HandleListNotifications)

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           telemetry.WrapHTTPHandler(mux, serviceName),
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

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

