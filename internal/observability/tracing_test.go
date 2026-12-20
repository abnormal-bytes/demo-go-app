package observability

import (
	"context"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
)

func TestSetupTracingNoneInstallsNothing(t *testing.T) {
	before := otel.GetTracerProvider()
	shutdown, err := SetupTracing(context.Background(), TracingOptions{Exporter: "none"})
	if err != nil {
		t.Fatalf("SetupTracing() error = %v", err)
	}
	if otel.GetTracerProvider() != before {
		t.Fatal("exporter none replaced the global tracer provider")
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown() error = %v", err)
	}
}

func TestSetupTracingConsoleInstallsAProvider(t *testing.T) {
	before := otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTracerProvider(before) })

	shutdown, err := SetupTracing(context.Background(), TracingOptions{
		Exporter: "console", SampleRatio: 1, ServiceName: "svc", Version: "1.2.3", Environment: "test",
	})
	if err != nil {
		t.Fatalf("SetupTracing() error = %v", err)
	}
	defer func() { _ = shutdown(context.Background()) }()

	_, span := otel.Tracer("test").Start(context.Background(), "op")
	defer span.End()
	if !span.SpanContext().IsValid() || !span.SpanContext().IsSampled() {
		t.Fatalf("span context = %+v; want a valid, sampled span", span.SpanContext())
	}
}

func TestSetupTracingRejectsUnknownExporter(t *testing.T) {
	_, err := SetupTracing(context.Background(), TracingOptions{Exporter: "jaeger"})
	if err == nil || !strings.Contains(err.Error(), "unknown trace exporter") {
		t.Fatalf("SetupTracing() error = %v", err)
	}
}

func TestSetupTracingZeroRatioSamplesNothing(t *testing.T) {
	before := otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTracerProvider(before) })

	shutdown, err := SetupTracing(context.Background(), TracingOptions{Exporter: "console", SampleRatio: 0, ServiceName: "svc"})
	if err != nil {
		t.Fatalf("SetupTracing() error = %v", err)
	}
	defer func() { _ = shutdown(context.Background()) }()

	_, span := otel.Tracer("test").Start(context.Background(), "op")
	defer span.End()
	if span.SpanContext().IsSampled() {
		t.Fatal("span sampled with ratio 0")
	}
}
