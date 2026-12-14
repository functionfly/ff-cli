package telemetry

import (
	"context"
	"sync"
	"testing"
	"time"
)

type captureSink struct {
	mu     sync.Mutex
	events []Event
	block  time.Duration
}

func (s *captureSink) Emit(_ context.Context, e Event) {
	if s.block > 0 {
		time.Sleep(s.block)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, e)
}

func (s *captureSink) snapshot() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Event(nil), s.events...)
}

func TestDefaultSinkIsNoop(t *testing.T) {
	// Must not panic and must not block.
	done := make(chan struct{})
	go func() {
		Emit(context.Background(), Event{Kind: EventDeployStart})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("no-op emit blocked")
	}
}

func TestSetSinkNilFallsBackToNoop(t *testing.T) {
	SetSink(nil)
	done := make(chan struct{})
	go func() {
		Emit(context.Background(), Event{Kind: EventBuildEnd})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("emit after SetSink(nil) blocked")
	}
}

func TestSetSinkRoutesEvents(t *testing.T) {
	sink := &captureSink{}
	SetSink(sink)
	t.Cleanup(func() { SetSink(nil) })

	start := time.Now()
	Emit(context.Background(), Event{Kind: EventDeployStart, Status: "ok", Start: start})
	Emit(context.Background(), Event{Kind: EventDeployEnd, Status: "error", Error: "boom", Start: start})

	got := sink.snapshot()
	if len(got) != 2 {
		t.Fatalf("expected 2 events, got %d", len(got))
	}
	if got[0].Kind != EventDeployStart || got[1].Kind != EventDeployEnd {
		t.Errorf("event kinds wrong: %+v", got)
	}
	if got[1].Status != "error" || got[1].Error != "boom" {
		t.Errorf("end event fields wrong: %+v", got[1])
	}
}

func TestConcurrentEmitIsSafe(t *testing.T) {
	sink := &captureSink{}
	SetSink(sink)
	t.Cleanup(func() { SetSink(nil) })

	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			Emit(context.Background(), Event{Kind: EventLocalExecStart})
		}()
	}
	wg.Wait()

	if got := len(sink.snapshot()); got != 32 {
		t.Errorf("expected 32 events, got %d", got)
	}
}

func TestDurationMs(t *testing.T) {
	if d := (Event{}).DurationMs(); d != 0 {
		t.Errorf("zero Start should give 0ms, got %d", d)
	}

	e := Event{Start: time.Now().Add(-250 * time.Millisecond)}
	if d := e.DurationMs(); d < 200 || d > 2000 {
		t.Errorf("duration = %dms, want ~250ms", d)
	}
}
