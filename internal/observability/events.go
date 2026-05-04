package observability

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

type Actor struct {
	ID   string
	Role string
	Type string
}

func SecurityEvent(ctx context.Context, logger *slog.Logger, action, outcome string, attrs ...any) {
	if logger == nil {
		return
	}
	logger.InfoContext(ctx, "security event", append([]any{
		"event_kind", "security",
		"action", action,
		"outcome", outcome,
		"trace_id", traceID(ctx),
	}, attrs...)...)
}

func AuditEvent(ctx context.Context, logger *slog.Logger, action string, actor Actor, target string, attrs ...any) {
	if logger == nil {
		return
	}
	logger.InfoContext(ctx, "audit event", append([]any{
		"event_kind", "audit",
		"action", action,
		"actor_id", actor.ID,
		"actor_role", actor.Role,
		"actor_type", actor.Type,
		"target", target,
		"trace_id", traceID(ctx),
	}, attrs...)...)
}

func traceID(ctx context.Context) string {
	spanCtx := trace.SpanContextFromContext(ctx)
	if !spanCtx.IsValid() {
		return ""
	}
	return spanCtx.TraceID().String()
}
