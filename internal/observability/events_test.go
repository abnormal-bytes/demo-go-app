package observability

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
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

func TestAppMetricsRegister(t *testing.T) {
	reg := prometheus.NewRegistry()
	RegisterBuildInfo(reg, "1.2.3", "abc123")
	RegisterReadiness(reg, func() bool { return true })

	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}
	got := map[string]float64{}
	for _, family := range families {
		got[family.GetName()] = family.GetMetric()[0].GetGauge().GetValue()
	}
	if got["app_build_info"] != 1 || got["app_ready"] != 1 {
		t.Fatalf("metrics = %v; want app_build_info 1 and app_ready 1", got)
	}
}
