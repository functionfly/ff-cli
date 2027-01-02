package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

// HealthStatsResponse is the subset of the stats API response used for health.
//
// The platform returns `success_rate` as a PERCENTAGE (0-100). See
// success_rate.go for why a 0-1 value is also possible, and how it is
// normalised before any comparison.
type HealthStatsResponse struct {
	FunctionID   string  `json:"function_id"`
	Author       string  `json:"author"`
	Name         string  `json:"name"`
	TotalCalls   int64   `json:"total_calls"`
	SuccessRate  float64 `json:"success_rate"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	P95LatencyMs float64 `json:"p95_latency_ms"`
	OverallScore float64 `json:"overall_score"`
}

// The health classifications.
const (
	healthStatusHealthy   = "healthy"
	healthStatusDegraded  = "degraded"
	healthStatusUnhealthy = "unhealthy"
)

// classifyHealth rates a function from its success rate.
//
// The thresholds are FRACTIONS in [0, 1] — the `--threshold` flag's
// documented contract, which this change does not alter. The success rate
// arrives from the platform as a percentage (0-100), so it is normalised
// before it is compared.
//
// Comparing the raw percentage against a 0-1 threshold is the bug this
// replaces: a function at 50% success rated 50 against a threshold of 0.95,
// so it was reported "healthy" whenever its rate exceeded 1.0, and a
// function at 99% printed "9900.00%".
func classifyHealth(successRate float64, degradedThreshold, unhealthyThreshold float64) string {
	return classifyHealthWithCalls(successRate, 0, degradedThreshold, unhealthyThreshold)
}

// classifyHealthWithCalls is classifyHealth with the call count available,
// which resolves the ambiguous success-rate unit. See
// normaliseSuccessRateWithCalls.
func classifyHealthWithCalls(successRate float64, totalCalls int64, degradedThreshold, unhealthyThreshold float64) string {
	rate := normaliseSuccessRateWithCalls(successRate, totalCalls)
	switch {
	case rate < unhealthyThreshold:
		return healthStatusUnhealthy
	case rate < degradedThreshold:
		return healthStatusDegraded
	default:
		return healthStatusHealthy
	}
}

func NewHealthCmd() *cobra.Command {
	var asJSON bool
	var watch bool
	var intervalStr string
	var degradedThreshold float64
	var unhealthyThreshold float64
	cmd := &cobra.Command{
		Use:   "health [author/name]",
		Short: "Check the health of your deployed function",
		Long: `Fetches live stats for the deployed function and reports availability,
latency, and success rate. Reads function name from functionfly.jsonc when
no argument is given.

With --watch, the health check is repeated at the supplied --interval
(default 30s) until interrupted. Use --threshold to override the success
rate boundaries used to classify healthy / degraded / unhealthy.

The exit code is 0 when the function is healthy, 4 when it is degraded and
1 when it is unhealthy, so "ff health" can gate a deployment. With --watch,
the exit code is the status of the LAST check performed.`,
		Example: "  ff health\n  ff health alice/my-fn\n  ff health --watch\n  ff health --watch --interval 10s\n  ff health --threshold 0.99 --json",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if degradedThreshold <= 0 || degradedThreshold > 1 {
				return fmt.Errorf("--threshold must be between 0 and 1")
			}
			if unhealthyThreshold <= 0 || unhealthyThreshold > 1 {
				return fmt.Errorf("--unhealthy-threshold must be between 0 and 1")
			}
			if unhealthyThreshold >= degradedThreshold {
				return fmt.Errorf("--unhealthy-threshold (%g) must be lower than --threshold (%g)", unhealthyThreshold, degradedThreshold)
			}
			interval := 30 * time.Second
			if intervalStr != "" {
				d, err := time.ParseDuration(intervalStr)
				if err != nil {
					return fmt.Errorf("--interval %q is not a valid Go duration (e.g. 30s, 1m, 5m): %w", intervalStr, err)
				}
				if d <= 0 {
					return fmt.Errorf("--interval must be greater than 0")
				}
				interval = d
			}
			return runHealth(cmd.Context(), args, asJSON, watch, interval, degradedThreshold, unhealthyThreshold)
		},
	}
	cmd.Flags().BoolVarP(&watch, "watch", "w", false, "Refresh at --interval until interrupted")
	cmd.Flags().StringVar(&intervalStr, "interval", "30s", "Polling interval for --watch (Go duration, e.g. 10s, 1m, 5m)")
	cmd.Flags().Float64Var(&degradedThreshold, "threshold", 0.95, "Success rate below which the function is reported degraded (0–1)")
	cmd.Flags().Float64Var(&unhealthyThreshold, "unhealthy-threshold", 0.80, "Success rate below which the function is reported unhealthy (0–1, must be lower than --threshold)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runHealth(ctx context.Context, args []string, asJSON, watch bool, interval time.Duration, degradedThreshold, unhealthyThreshold float64) error {
	author, name, err := resolveAuthorName(args)
	if err != nil {
		return err
	}

	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	if !watch {
		status, err := printHealth(ctx, client, author, name, asJSON, degradedThreshold, unhealthyThreshold)
		if err != nil {
			return err
		}
		return healthStatusError(status)
	}

	// The watch loop answers SIGINT and SIGTERM so a `ff health --watch` in
	// a pipeline can be stopped without killing the shell. It also stops
	// when the command's context is cancelled.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	fmt.Printf("Watching health for %s/%s every %s — Ctrl+C to stop\n\n", author, name, interval)

	// The exit code is the status of the LAST check. A watch that ends on an
	// error is not a green watch: an unreachable function is reported as
	// unhealthy, not as a passing run.
	var status string
	for {
		prevStatus := status
		var checkErr error
		status, checkErr = printHealth(ctx, client, author, name, asJSON, degradedThreshold, unhealthyThreshold)
		if checkErr != nil {
			// A cancelled check is the user stopping the watch, not a
			// failure of the function. printHealth reports the failed check
			// as unhealthy, so use the last completed check's status (or
			// nothing if no check ever completed).
			if ctx.Err() != nil {
				fmt.Println()
				if prevStatus == "" {
					return nil
				}
				return healthStatusError(prevStatus)
			}
			fmt.Printf("error: %v\n", checkErr)
			status = healthStatusUnhealthy
		}

		select {
		case <-ctx.Done():
			fmt.Println()
			return healthStatusError(status)
		case <-time.After(interval):
		}
	}
}

// healthStatusError maps a health status onto a process exit code, so the
// command can gate a deployment:
//
//	healthy   -> 0
//	degraded  -> 4 (validation failure)
//	unhealthy -> 1 (general failure)
//
// The codes come from the CLI's own exit-code constants (errors.go) so they
// agree with the rest of the CLI.
//
// A DEGRADED function and a REJECTED FLAG cannot share an exit code: a
// caller cannot tell "the function is degraded" from "you typed a bad
// flag". Degraded therefore uses a code of its own rather than reusing
// ExitCodeValidationError, and the flag-validation errors use
// ExitCodeValidationError as they should.
func healthStatusError(status string) error {
	switch status {
	case healthStatusHealthy:
		return nil
	case healthStatusDegraded:
		return NewCLIError(nil, ExitCodeDegraded, "function is degraded")
	default:
		return NewCLIError(nil, ExitCodeGeneralError, "function is unhealthy")
	}
}

// parseHealthInterval parses a Go duration string for the health --interval
// flag, rejecting empty, invalid, zero or negative durations.
func parseHealthInterval(s string) (time.Duration, error) {
	if s == "" {
		return 0, fmt.Errorf("duration is empty")
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, err
	}
	if d <= 0 {
		return 0, fmt.Errorf("duration must be greater than 0 (got %s)", s)
	}
	return d, nil
}

// healthJSONOutput is the shape `ff health --json` prints.
//
// It is a STRUCT, not a format string: a function name comes from a
// manifest or an argv split on "/", and pasting such a value into a format
// string produces invalid JSON when the name contains a quote or a
// backslash.
type healthJSONOutput struct {
	Function           string  `json:"function"`
	Status             string  `json:"status"`
	SuccessRate        float64 `json:"success_rate"`
	SuccessRateRaw     float64 `json:"success_rate_raw"`
	AvgLatencyMs       float64 `json:"avg_latency_ms"`
	P95LatencyMs       float64 `json:"p95_latency_ms"`
	TotalCalls         int64   `json:"total_calls"`
	OverallScore       float64 `json:"overall_score"`
	CheckedAt          string  `json:"checked_at"`
	DegradedThreshold  float64 `json:"degraded_threshold"`
	UnhealthyThreshold float64 `json:"unhealthy_threshold"`
}

// printHealth fetches the function's stats and renders the verdict. It
// returns the classification it rendered.
//
// The context is what makes `--watch` interruptible: a request against an
// unresponsive endpoint is cancelled when the user presses Ctrl+C, instead
// of the loop sitting inside the fetch until the request times out.
func printHealth(ctx context.Context, client *APIClient, author, name string, asJSON bool, degradedThreshold, unhealthyThreshold float64) (string, error) {
	path := fmt.Sprintf("/v1/functions/%s/%s/stats", author, name)
	var stats HealthStatsResponse
	if err := client.GetContext(ctx, path, &stats); err != nil {
		return healthStatusUnhealthy, fmt.Errorf("could not fetch stats for %s/%s: %w", author, name, err)
	}

	status := classifyHealthWithCalls(stats.SuccessRate, stats.TotalCalls, degradedThreshold, unhealthyThreshold)
	rate := normaliseSuccessRateWithCalls(stats.SuccessRate, stats.TotalCalls)

	if asJSON || WantJSON() {
		// The JSON is BUILT, not interpolated. A function name comes from a
		// manifest or an argv split on "/", and a name containing a quote or
		// a backslash would produce invalid JSON if it were pasted into a
		// format string.
		//
		// The rate is emitted NORMALISED (a 0-1 fraction) so a consumer
		// reading the JSON and a reader of the human output see the same
		// number. The raw platform value is emitted alongside it as
		// `success_rate_raw`, so nothing is lost.
		out := healthJSONOutput{
			Function:           fmt.Sprintf("%s/%s", author, name),
			Status:             status,
			SuccessRate:        rate,
			SuccessRateRaw:     stats.SuccessRate,
			AvgLatencyMs:       stats.AvgLatencyMs,
			P95LatencyMs:       stats.P95LatencyMs,
			TotalCalls:         stats.TotalCalls,
			OverallScore:       stats.OverallScore,
			CheckedAt:          time.Now().UTC().Format(time.RFC3339),
			DegradedThreshold:  degradedThreshold,
			UnhealthyThreshold: unhealthyThreshold,
		}
		encoded, err := json.Marshal(out)
		if err != nil {
			return status, fmt.Errorf("could not encode the result: %w", err)
		}
		fmt.Println(string(encoded))
		return status, nil
	}

	icon := "✅"
	switch status {
	case healthStatusDegraded:
		icon = "⚠️ "
	case healthStatusUnhealthy:
		icon = "❌"
	}

	fmt.Printf("Health: %s/%s  %s %s\n", author, name, icon, status)
	fmt.Printf("  Success rate  : %.2f%%\n", rate*100)
	fmt.Printf("  Avg latency   : %.1f ms\n", stats.AvgLatencyMs)
	fmt.Printf("  p95 latency   : %.1f ms\n", stats.P95LatencyMs)
	fmt.Printf("  Total calls   : %d (last 24 h)\n", stats.TotalCalls)
	fmt.Printf("  Overall score : %.2f\n", stats.OverallScore)
	return status, nil
}
