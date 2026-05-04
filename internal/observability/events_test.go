package observability

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/trace"
)

func TestSecurityEvent(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	traceID := trace.TraceID{1, 2, 3}
	spanID := trace.SpanID{4, 5, 6}
	ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: traceID,
		SpanID:  spanID,
		Remote:  true,
	}))

	SecurityEvent(ctx, logger, "login_failed", "denied", "username", "demo")

	output := buf.String()
	for _, want := range []string{"security event", "event_kind=security", "action=login_failed", "outcome=denied", "username=demo", "trace_id=" + traceID.String()} {
		if !strings.Contains(output, want) {
			t.Fatalf("output %q does not contain %q", output, want)
		}
	}
}

func TestAuditEvent(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))

	AuditEvent(context.Background(), logger, "role_granted", Actor{
		ID:   "user-123",
		Role: "admin",
		Type: "user",
	}, "project-456", "granted_role", "editor")

	output := buf.String()
	for _, want := range []string{"audit event", "event_kind=audit", "action=role_granted", "actor_id=user-123", "actor_role=admin", "actor_type=user", "target=project-456", "granted_role=editor"} {
		if !strings.Contains(output, want) {
			t.Fatalf("output %q does not contain %q", output, want)
		}
	}
}
