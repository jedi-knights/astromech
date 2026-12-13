package observability

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jedi-knights/astromech/pkg/cron"
	"go.opentelemetry.io/otel"
)

func TestHook_Lifecycle(t *testing.T) {
	t.Parallel()
	// Default global TracerProvider/MeterProvider — both no-op by
	// default, which is exactly what we want here. The point of the
	// test is that OnStart/OnDone complete without panicking and
	// propagate an error through RecordError on the span.
	h, err := New(otel.GetTracerProvider(), otel.GetMeterProvider())
	if err != nil {
		t.Fatalf("New err = %v", err)
	}
	entry := cron.Entry{ID: 42, Name: "test"}
	ctx := h.OnStart(context.Background(), entry)
	h.OnDone(ctx, entry, nil, 15*time.Millisecond)
	h.OnDone(ctx, entry, errors.New("boom"), 15*time.Millisecond)
}
