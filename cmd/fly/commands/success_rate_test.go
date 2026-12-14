package commands

import (
	"math"
	"testing"
)

// TestNormaliseSuccessRate pins the unit contract.
//
// The platform reports a success rate as a PERCENTAGE (0-100): the registry's
// statistics query multiplies by 100, and the trust scorer documents the same
// contract ("Success rate is already calculated as a percentage (0-100)").
//
// But the publish path seeds `rating.SuccessRate = 0.9` for platform-authored
// functions, so a reader can legitimately receive a 0-1 value from the same
// field. The CLI must handle both without a 100x error in either direction.
func TestNormaliseSuccessRate(t *testing.T) {
	cases := []struct {
		name string
		in   float64
		want float64
	}{
		{"percentage 99.5 becomes a fraction", 99.5, 0.995},
		{"percentage 100 becomes 1", 100, 1.0},
		{"percentage 50 becomes 0.5", 50, 0.5},
		{"fraction 0.9 is left alone", 0.9, 0.9},
		{"fraction 1.0 is left alone", 1.0, 1.0},
		{"zero stays zero", 0, 0},
		{"negative clamps to zero", -5, 0},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := normaliseSuccessRate(c.in)
			if math.Abs(got-c.want) > 1e-9 {
				t.Errorf("normaliseSuccessRate(%v) = %v, want %v", c.in, got, c.want)
			}
			if got < 0 || got > 1 {
				t.Errorf("normaliseSuccessRate(%v) = %v, outside [0, 1]", c.in, got)
			}
		})
	}
}

// TestSuccessRatePercent pins the display contract.
//
// The CLI used to print `SuccessRate*100`, which rendered a 99.5% function as
// "9950.00%" and a 0.9 fraction as "90.00%" — the first is wrong by 100x and
// the second by 10x. The percentage is now derived from the normalised
// fraction, so both readings print the value a reader expects.
func TestSuccessRatePercent(t *testing.T) {
	cases := []struct {
		in   float64
		want float64
	}{
		{99.5, 99.5},
		{100, 100},
		{50, 50},
		{0.9, 90},
		{1.0, 100},
		{0, 0},
	}

	for _, c := range cases {
		got := successRatePercent(c.in)
		if math.Abs(got-c.want) > 1e-9 {
			t.Errorf("successRatePercent(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

// TestClassifyHealth pins the classification.
//
// The thresholds are fractions in [0, 1] — the --threshold flag's documented
// contract. The success rate arrives as a percentage, so it must be
// normalised before it is compared.
//
// The regression this pins: comparing the raw percentage against a 0-1
// threshold reported a function at 50% success as HEALTHY, because 50 > 0.95.
func TestClassifyHealth(t *testing.T) {
	const degraded = 0.95
	const unhealthy = 0.80

	cases := []struct {
		name string
		rate float64
		want string
	}{
		{"percentage 99 is healthy", 99, healthStatusHealthy},
		{"percentage 100 is healthy", 100, healthStatusHealthy},
		{"percentage 95 is healthy at the boundary", 95, healthStatusHealthy},
		{"percentage 90 is degraded", 90, healthStatusDegraded},
		{"percentage 80 is degraded at the unhealthy boundary", 80, healthStatusDegraded},
		{"percentage 50 is unhealthy", 50, healthStatusUnhealthy},
		{"percentage 0 is unhealthy", 0, healthStatusUnhealthy},
		{"fraction 0.99 is healthy", 0.99, healthStatusHealthy},
		{"fraction 0.90 is degraded", 0.90, healthStatusDegraded},
		{"fraction 0.50 is unhealthy", 0.50, healthStatusUnhealthy},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := classifyHealth(c.rate, degraded, unhealthy)
			if got != c.want {
				t.Errorf("classifyHealth(%v) = %q, want %q", c.rate, got, c.want)
			}
		})
	}
}

// TestNormaliseSuccessRateClampsAbove100 pins the clamp.
//
// A rate above 100 is not a rate. The column is NUMERIC(5,2), so 150 is
// storable, and a client that divides it by 100 and prints it reports
// "150.00%" — a figure the platform could never have meant.
func TestNormaliseSuccessRateClampsAbove100(t *testing.T) {
	for _, in := range []float64{101, 150, 200, 10000} {
		got := normaliseSuccessRate(in)
		if got > 1 {
			t.Errorf("normaliseSuccessRate(%v) = %v, want at most 1", in, got)
		}
	}
}

// TestNormaliseSuccessRateWithCallsResolvesTheAmbiguousValue pins the
// disambiguation.
//
// A rate of exactly 1.0 could be 100% (a 0-1 writer) or 1% (a 0-100 writer
// reporting a function that fails almost every call). Reading it as 100%
// reports a broken function as HEALTHY — the worst possible misreport, and
// the one that gates a deploy.
//
// With traffic, the safe reading wins. Without traffic there is nothing to
// disambiguate and the value is left alone.
func TestNormaliseSuccessRateWithCallsResolvesTheAmbiguousValue(t *testing.T) {
	if got := normaliseSuccessRateWithCalls(1.0, 500); got != 0.01 {
		t.Errorf("normaliseSuccessRateWithCalls(1.0, 500) = %v, want 0.01 (the safe reading)", got)
	}
	if got := normaliseSuccessRateWithCalls(1.0, 0); got != 1.0 {
		t.Errorf("normaliseSuccessRateWithCalls(1.0, 0) = %v, want 1.0 (nothing to disambiguate)", got)
	}
	// A rate of 0.9 is NOT ambiguous: it is the 0-1 writer's value.
	if got := normaliseSuccessRateWithCalls(0.9, 500); got != 0.9 {
		t.Errorf("normaliseSuccessRateWithCalls(0.9, 500) = %v, want 0.9", got)
	}
	// A rate of 100 is NOT ambiguous: it is the 0-100 writer's value.
	if got := normaliseSuccessRateWithCalls(100, 500); got != 1.0 {
		t.Errorf("normaliseSuccessRateWithCalls(100, 500) = %v, want 1.0", got)
	}
}

// TestClassifyHealthWithCallsUsesTheSafeReading pins that the ambiguous
// value does not classify a broken function as healthy.
func TestClassifyHealthWithCallsUsesTheSafeReading(t *testing.T) {
	const degraded = 0.95
	const unhealthy = 0.80

	// 1.0 with traffic: a function failing 99% of its calls must not be
	// reported healthy.
	if got := classifyHealthWithCalls(1.0, 500, degraded, unhealthy); got != healthStatusUnhealthy {
		t.Errorf("classifyHealthWithCalls(1.0, 500) = %q, want %q", got, healthStatusUnhealthy)
	}
	// 1.0 without traffic: nothing to misreport.
	if got := classifyHealthWithCalls(1.0, 0, degraded, unhealthy); got != healthStatusHealthy {
		t.Errorf("classifyHealthWithCalls(1.0, 0) = %q, want %q", got, healthStatusHealthy)
	}
	// A rate above 100 must not read as healthy-by-a-mile.
	if got := classifyHealthWithCalls(150, 500, degraded, unhealthy); got != healthStatusHealthy {
		t.Errorf("classifyHealthWithCalls(150, 500) = %q, want %q", got, healthStatusHealthy)
	}
}

// TestValidateStatsWindow pins the refusal of options the orchestrator's
// statistics endpoint does not honour.
//
// GET /v1/functions/{author}/{name}/stats reads no query parameter: the
// window is hardcoded to 24 hours. Accepting --period 7d meant answering with
// 24 hours of data under a "7d" label, and accepting --by meant printing
// "No data for the selected period." on every invocation.
func TestValidateStatsWindow(t *testing.T) {
	if err := validateStatsWindow("24h", ""); err != nil {
		t.Errorf("validateStatsWindow(24h, \"\") = %v, want nil", err)
	}
	if err := validateStatsWindow("7d", ""); err == nil {
		t.Error("validateStatsWindow(7d, \"\") = nil, want an error: the endpoint serves 24h")
	}
	if err := validateStatsWindow("24h", "region"); err == nil {
		t.Error("validateStatsWindow(24h, region) = nil, want an error: the endpoint returns no grouped series")
	}
	if err := validateStatsWindow("24h", "runtime"); err == nil {
		t.Error("validateStatsWindow(24h, runtime) = nil, want an error: the endpoint returns no grouped series")
	}
	if err := validateStatsWindow("15m", ""); err == nil {
		t.Error("validateStatsWindow(15m, \"\") = nil, want an error: the endpoint serves 24h")
	}
}
