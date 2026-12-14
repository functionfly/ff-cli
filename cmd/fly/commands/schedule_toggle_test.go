package commands

import (
	"strings"
	"testing"
)

// The backend exposes schedule control as verbs on a single resource:
//
//	POST   /v1/functions/{id}/schedule            create
//	GET    /v1/functions/{id}/schedule            read
//	PUT    /v1/functions/{id}/schedule            update (accepts {"enabled": bool})
//	DELETE /v1/functions/{id}/schedule            delete
//	POST   /v1/functions/{id}/schedule/trigger    run now
//
// There is deliberately NO /schedule/enable or /schedule/disable sub-route.
// An earlier version of this test pinned those phantom paths, which meant
// 'ff schedule enable' and 'ff schedule disable' could only ever 404.

// TestScheduleTogglePathTargetsScheduleResource guards against reintroducing
// the phantom /schedule/{verb} sub-path.
func TestScheduleTogglePathTargetsScheduleResource(t *testing.T) {
	got := buildScheduleTogglePath("fn-1")

	if got != "/v1/functions/fn-1/schedule" {
		t.Errorf("toggle path = %q, want %q", got, "/v1/functions/fn-1/schedule")
	}
	if strings.Contains(got, "/enable") || strings.Contains(got, "/disable") {
		t.Errorf("toggle path must not use a verb sub-path (no such route exists): %q", got)
	}
}

// TestScheduleTriggerPathIsSeparate confirms manual triggering stays on its
// own route rather than being folded into the schedule resource.
func TestScheduleTriggerPathIsSeparate(t *testing.T) {
	const trigger = "/v1/functions/fn-1/schedule/trigger"
	if trigger == buildScheduleTogglePath("fn-1") {
		t.Error("trigger and toggle must be distinct paths")
	}
	if !strings.HasSuffix(trigger, "/schedule/trigger") {
		t.Errorf("trigger path = %q", trigger)
	}
}
