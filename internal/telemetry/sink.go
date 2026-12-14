package telemetry

import (
	"context"
	"sync/atomic"
)

// Sink receives telemetry events.
type Sink interface {
	Emit(ctx context.Context, event Event)
}

// noopSink is the default and drops every event.
type noopSink struct{}

func (noopSink) Emit(_ context.Context, _ Event) {}

// defaultSink holds a sinkHolder so that atomic.Value never sees two
// different concrete types (a direct Sink store would panic on the first
// SetSink call with a user-provided implementation).
var defaultSink atomic.Value

type sinkHolder struct{ s Sink }

func init() {
	defaultSink.Store(sinkHolder{noopSink{}})
}

// SetSink replaces the global sink. Safe for concurrent use.
func SetSink(s Sink) {
	if s == nil {
		s = noopSink{}
	}
	defaultSink.Store(sinkHolder{s})
}

// Emit sends an event to the configured sink without blocking callers for
// long. The no-op sink returns immediately.
func Emit(ctx context.Context, event Event) {
	defaultSink.Load().(sinkHolder).s.Emit(ctx, event)
}
