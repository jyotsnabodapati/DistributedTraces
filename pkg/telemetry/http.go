package telemetry

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/trace"
)

// WrapHTTPHandler instruments an http.Handler with incoming OTel tracing and readable span names.
func WrapHTTPHandler(handler http.Handler, serviceName string) http.Handler {
	return otelhttp.NewHandler(
		handler,
		serviceName,
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
			return fmt.Sprintf("%s %s", r.Method, r.URL.Path)
		}),
	)
}

// TraceID returns the active OpenTelemetry Trace ID from ctx, or an empty string if none is active.
func TraceID(ctx context.Context) string {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return ""
	}
	return sc.TraceID().String()
}

// WriteJSON writes a JSON response and attaches the active X-Trace-ID header for easy lookup in Grafana.
func WriteJSON(w http.ResponseWriter, r *http.Request, status int, payload any) {
	if tid := TraceID(r.Context()); tid != "" {
		w.Header().Set("X-Trace-ID", tid)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

