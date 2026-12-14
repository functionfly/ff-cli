package commands

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestHealthPrintsPlatformPercentageAsPercentage is the end-to-end pin for
// the unit bug.
//
// The platform returns `success_rate` as a PERCENTAGE. The CLI used to print
// `SuccessRate*100`, so a function at 99.5% success printed "9950.00%". The
// rendering now derives the percentage from the normalised fraction.
func TestHealthPrintsPlatformPercentageAsPercentage(t *testing.T) {
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/functions/alice/my-fn/stats" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"function_id":    "11111111-1111-1111-1111-111111111111",
			"author":         "alice",
			"name":           "my-fn",
			"total_calls":    1200,
			"success_rate":   99.5,
			"avg_latency_ms": 42,
			"p95_latency_ms": 180,
			"overall_score":  88,
		})
	}), func(_ string) {
		out := captureStdout(t, func() {
			status, err := printHealth(context.Background(), NewAPIClientWithToken("t"), "alice", "my-fn", false, 0.95, 0.80)
			if err != nil {
				t.Fatalf("printHealth: %v", err)
			}
			if status != healthStatusHealthy {
				t.Errorf("status = %q, want %q", status, healthStatusHealthy)
			}
		})
		if !strings.Contains(out, "99.50%") {
			t.Errorf("output missing \"99.50%%\":\n%s", out)
		}
		if strings.Contains(out, "9950") {
			t.Errorf("output contains the 100x-inflated figure:\n%s", out)
		}
	})
}

// TestHealthClassifiesLowSuccessRateAsUnhealthy is the behavioural pin.
//
// A function at 50% success rated 50 against the 0-1 thresholds, so it was
// reported "healthy" whenever its rate exceeded 1.0.
func TestHealthClassifiesLowSuccessRateAsUnhealthy(t *testing.T) {
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"function_id":    "11111111-1111-1111-1111-111111111111",
			"author":         "alice",
			"name":           "my-fn",
			"total_calls":    1200,
			"success_rate":   50,
			"avg_latency_ms": 42,
			"p95_latency_ms": 180,
			"overall_score":  40,
		})
	}), func(_ string) {
		out := captureStdout(t, func() {
			status, err := printHealth(context.Background(), NewAPIClientWithToken("t"), "alice", "my-fn", false, 0.95, 0.80)
			if err != nil {
				t.Fatalf("printHealth: %v", err)
			}
			if status != healthStatusUnhealthy {
				t.Errorf("status = %q, want %q", status, healthStatusUnhealthy)
			}
		})
		if !strings.Contains(out, "50.00%") {
			t.Errorf("output missing \"50.00%%\":\n%s", out)
		}
		if !strings.Contains(out, "unhealthy") {
			t.Errorf("output missing \"unhealthy\":\n%s", out)
		}
	})
}

// TestHealthJSONEmitsNormalisedRate checks that the JSON output and the
// human output agree, and that the raw platform value is preserved.
func TestHealthJSONEmitsNormalisedRate(t *testing.T) {
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"function_id":  "11111111-1111-1111-1111-111111111111",
			"author":       "alice",
			"name":         "my-fn",
			"total_calls":  1200,
			"success_rate": 99.5,
		})
	}), func(_ string) {
		out := captureStdout(t, func() {
			status, err := printHealth(context.Background(), NewAPIClientWithToken("t"), "alice", "my-fn", true, 0.95, 0.80)
			if err != nil {
				t.Fatalf("printHealth: %v", err)
			}
			if status != healthStatusHealthy {
				t.Errorf("status = %q, want %q", status, healthStatusHealthy)
			}
		})
		// The JSON is built with encoding/json, so the numbers are emitted
		// by the marshaller rather than by a format string. The assertions
		// are on the PARSED document, not on a rendered substring.
		var parsed map[string]interface{}
		if err := json.Unmarshal([]byte(out), &parsed); err != nil {
			t.Fatalf("the output is not valid JSON: %v\n%s", err, out)
		}
		if got := parsed["success_rate"]; got != 0.995 {
			t.Errorf("success_rate = %v, want 0.995", got)
		}
		if got := parsed["success_rate_raw"]; got != 99.5 {
			t.Errorf("success_rate_raw = %v, want 99.5", got)
		}
		if got := parsed["status"]; got != "healthy" {
			t.Errorf("status = %v, want healthy", got)
		}
	})
}

// TestHealthWatchStopsOnContextCancel pins that --watch is interruptible.
//
// The loop used to call time.Sleep with no context, so it could not be
// stopped by anything short of killing the process.
func TestHealthWatchStopsOnContextCancel(t *testing.T) {
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"function_id":  "11111111-1111-1111-1111-111111111111",
			"author":       "alice",
			"name":         "my-fn",
			"total_calls":  10,
			"success_rate": 99.5,
		})
	}), func(_ string) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			done <- runHealth(ctx, []string{"alice/my-fn"}, false, true, 10*time.Millisecond, 0.95, 0.80)
		}()
		time.Sleep(50 * time.Millisecond)
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("runHealth after cancel = %v, want nil (the function was healthy)", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("runHealth did not return after the context was cancelled")
		}
	})
}

// TestHealthStatusErrorExitCodes pins the exit codes that let `ff health`
// gate a deployment.
//
// DEGRADED has a code of its own: sharing ExitCodeValidationError with the
// flag-validation errors would make "the function is degraded" and "you
// typed a bad flag" indistinguishable to a caller.
func TestHealthStatusErrorExitCodes(t *testing.T) {
	if err := healthStatusError(healthStatusHealthy); err != nil {
		t.Errorf("healthy = %v, want nil", err)
	}
	err := healthStatusError(healthStatusDegraded)
	if err == nil {
		t.Fatal("degraded = nil, want an error")
	}
	if got := GetExitCode(err); got != ExitCodeDegraded {
		t.Errorf("degraded exit code = %d, want %d", got, ExitCodeDegraded)
	}
	if got := GetExitCode(err); got == ExitCodeValidationError {
		t.Errorf("degraded shares the validation exit code; a caller cannot tell a degraded function from a rejected flag")
	}
	err = healthStatusError(healthStatusUnhealthy)
	if err == nil {
		t.Fatal("unhealthy = nil, want an error")
	}
	if got := GetExitCode(err); got != ExitCodeGeneralError {
		t.Errorf("unhealthy exit code = %d, want %d", got, ExitCodeGeneralError)
	}
}
