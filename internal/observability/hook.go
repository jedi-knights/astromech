// Package observability wires OTEL spans and metrics around every
// cron fire. Keeping this in internal/ means pkg/cron stays
// OTEL-free (its only observability seam is cron.Hook). Users who
// want a different observability stack provide their own cron.Hook
// without touching the library.
package observability

import (
	"context"
	"time"

	"github.com/jedi-knights/astromech/pkg/cron"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

// InstrumentName groups every astromech metric under one scope so a
// Grafana query can filter the whole subsystem with one predicate.
const InstrumentName = "github.com/jedi-knights/astromech"

// Hook is the [cron.Hook] implementation. Build once per Scheduler
// at startup and pass via [cron.WithHook].
type Hook struct {
	tracer     trace.Tracer
	started    metric.Int64Counter
	completed  metric.Int64Counter
	failed     metric.Int64Counter
	durationMs metric.Float64Histogram
}

// New constructs the hook from an OTEL TracerProvider and
// MeterProvider. Errors from the metric constructors mean the OTEL
// SDK is misconfigured — propagate rather than silently drop
// observability.
func New(tp trace.TracerProvider, mp metric.MeterProvider) (*Hook, error) {
	tracer := tp.Tracer(InstrumentName)
	meter := mp.Meter(InstrumentName)

	started, err := meter.Int64Counter(
		"astromech.jobs.started",
		metric.WithDescription("Count of cron job fires started."),
	)
	if err != nil {
		return nil, err
	}
	completed, err := meter.Int64Counter(
		"astromech.jobs.completed",
		metric.WithDescription("Count of cron job fires that returned without error."),
	)
	if err != nil {
		return nil, err
	}
	failed, err := meter.Int64Counter(
		"astromech.jobs.failed",
		metric.WithDescription("Count of cron job fires that returned an error."),
	)
	if err != nil {
		return nil, err
	}
	durationMs, err := meter.Float64Histogram(
		"astromech.jobs.duration_ms",
		metric.WithDescription("Wall-clock duration of each cron job fire, in milliseconds."),
		metric.WithUnit("ms"),
	)
	if err != nil {
		return nil, err
	}
	return &Hook{
		tracer:     tracer,
		started:    started,
		completed:  completed,
		failed:     failed,
		durationMs: durationMs,
	}, nil
}

// OnStart opens a span around the job and emits the started counter.
// The returned context carries the span so a job's own OTEL work
// nests under the fire span.
func (h *Hook) OnStart(ctx context.Context, e cron.Entry) context.Context {
	ctx, _ = h.tracer.Start(ctx, "astromech.job.run",
		trace.WithAttributes(jobAttrs(e)...),
	)
	h.started.Add(ctx, 1, metric.WithAttributes(attribute.String("job", e.Name)))
	return ctx
}

// OnDone closes the span, records duration, and increments the
// completed-or-failed counter.
func (h *Hook) OnDone(ctx context.Context, e cron.Entry, err error, elapsed time.Duration) {
	span := trace.SpanFromContext(ctx)
	attrs := []attribute.KeyValue{attribute.String("job", e.Name)}
	if err != nil {
		h.failed.Add(ctx, 1, metric.WithAttributes(attrs...))
		span.RecordError(err)
	} else {
		h.completed.Add(ctx, 1, metric.WithAttributes(attrs...))
	}
	h.durationMs.Record(ctx,
		float64(elapsed)/float64(time.Millisecond),
		metric.WithAttributes(attrs...),
	)
	span.End()
}

func jobAttrs(e cron.Entry) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.String("job", e.Name),
		attribute.Int64("entry_id", int64(e.ID)),
	}
}
