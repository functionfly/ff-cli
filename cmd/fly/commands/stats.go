package commands

import (
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func NewStatsCmd() *cobra.Command {
	var period string
	var asJSON bool
	var by string
	cmd := &cobra.Command{
		Use:   "stats [author/name]",
		Short: "View function usage statistics",
		Long: `View function usage statistics.

The orchestrator's statistics endpoint serves a fixed 24-hour window: it reads
no period and no grouping parameter. --period and --by are therefore
REFUSED when they would change the result, rather than answered with data
that does not match the label. A --period other than 24h is an error instead
of 24 hours of data under a "7d" label, and --by is an error because the
endpoint returns no grouped series at all.

The success rate is reported as a percentage. The orchestrator returns it in
the 0-100 range; the CLI normalises a 0-1 value (which some writers produce)
into the same scale before printing it.`,
		Example: "  ff stats\n  ff stats alice/my-fn\n  ff stats --json",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateStatsPeriod(period); err != nil {
				return err
			}
			if err := validateStatsBy(by); err != nil {
				return err
			}
			if err := validateStatsWindow(period, by); err != nil {
				return err
			}
			return runStats(args, period, by, asJSON)
		},
	}
	cmd.Flags().StringVar(&period, "period", "24h", "Time period: only 24h is served by the orchestrator's statistics endpoint")
	cmd.Flags().StringVar(&by, "by", "", "Group by dimension: refused; the orchestrator's statistics endpoint returns no grouped series")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

type StatsResponse struct {
	FunctionID   string  `json:"function_id"`
	Name         string  `json:"name"`
	Author       string  `json:"author"`
	TotalCalls   int64   `json:"total_calls"`
	SuccessRate  float64 `json:"success_rate"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	P95LatencyMs float64 `json:"p95_latency_ms,omitempty"`
	Revenue      float64 `json:"revenue"`
	Period       string  `json:"period"`
	DailyCalls   []int64 `json:"daily_calls,omitempty"`
}

// validateStatsPeriod accepts legacy shorthand (24h, 7d, 30d) and any Go
// duration like "15m", "1h", "48h".
func validateStatsPeriod(period string) error {
	if period == "" {
		return fmt.Errorf("--period must not be empty")
	}
	if d, err := time.ParseDuration(period); err == nil && d > 0 {
		return nil
	}
	switch period {
	case "24h", "7d", "30d":
		return nil
	}
	return fmt.Errorf("--period %q is not a valid Go duration (e.g. 15m, 1h, 24h, 7d, 30d)", period)
}

func validateStatsBy(by string) error {
	switch by {
	case "":
		return nil
	case "region", "runtime":
		return nil
	}
	return fmt.Errorf("--by must be 'region' or 'runtime' (got %q)", by)
}

// validateStatsWindow refuses the options the orchestrator's statistics
// endpoint does not honour.
//
// GET /v1/functions/{author}/{name}/stats reads NO query parameter: the
// window is hardcoded to the last 24 hours (see the platform's
// internal/api/handlers/registry/stats.go). A --period of 7d was therefore
// answered with 24 hours of data under a "7d" label, and --by took a
// grouped branch that unmarshalled a flat payload into a grouped struct, so
// the bucket list was always empty and the command printed "No data for the
// selected period." on every invocation.
//
// Silently returning the wrong window is a correctness bug, so both options
// are refused with an explanation rather than honoured in name only.
func validateStatsWindow(period, by string) error {
	if by != "" {
		return fmt.Errorf("--by %q is not supported: the orchestrator's statistics endpoint serves a single ungrouped 24-hour window and returns no grouped series", by)
	}
	if d, err := time.ParseDuration(period); err == nil && d != 24*time.Hour {
		return fmt.Errorf("--period %q is not supported: the orchestrator's statistics endpoint serves a fixed 24-hour window", period)
	}
	switch period {
	case "24h":
		return nil
	case "7d", "30d":
		return fmt.Errorf("--period %q is not supported: the orchestrator's statistics endpoint serves a fixed 24-hour window", period)
	}
	return nil
}

type StatsBucket struct {
	Dimension string  `json:"dimension"`
	Value     string  `json:"value"`
	Calls     int64   `json:"calls"`
	Revenue   float64 `json:"revenue,omitempty"`
}

type GroupedStatsResponse struct {
	FunctionID string        `json:"function_id"`
	Name       string        `json:"name"`
	Author     string        `json:"author"`
	Period     string        `json:"period"`
	By         string        `json:"by"`
	Buckets    []StatsBucket `json:"buckets"`
}

// statsJSONOutput is the shape `ff stats --json` prints.
//
// The success rate is NORMALISED to a 0-1 fraction, the same scale
// `ff health --json` uses. Two commands that report the same field under
// the same name must report it in the same unit: the human output was
// already normalised, and a JSON consumer reading the raw platform value
// would compute a percentage from it and be wrong by 100x.
//
// The raw platform value is preserved as `success_rate_raw`.
type statsJSONOutput struct {
	FunctionID     string  `json:"function_id"`
	Name           string  `json:"name"`
	Author         string  `json:"author"`
	TotalCalls     int64   `json:"total_calls"`
	SuccessRate    float64 `json:"success_rate"`
	SuccessRateRaw float64 `json:"success_rate_raw"`
	AvgLatencyMs   float64 `json:"avg_latency_ms"`
	Revenue        float64 `json:"revenue"`
	Period         string  `json:"period"`
	DailyCalls     []int64 `json:"daily_calls,omitempty"`
}

func runStats(args []string, period, by string, asJSON bool) error {
	author, name, err := resolveAuthorName(args)
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	params := url.Values{}
	params.Set("period", period)
	if by != "" {
		params.Set("by", by)
	}
	path := fmt.Sprintf("/v1/functions/%s/%s/stats?%s", author, name, params.Encode())

	if by != "" {
		var grouped GroupedStatsResponse
		if err := client.Get(path, &grouped); err != nil {
			return fmt.Errorf("could not fetch stats: %w", err)
		}
		if asJSON || WantJSON() {
			printJSON(grouped)
			return nil
		}
		printGroupedStats(&grouped)
		return nil
	}

	var stats StatsResponse
	if err := client.Get(path, &stats); err != nil {
		return fmt.Errorf("could not fetch stats: %w", err)
	}
	if asJSON || WantJSON() {
		printJSON(statsJSONOutput{
			FunctionID:     stats.FunctionID,
			Name:           stats.Name,
			Author:         stats.Author,
			TotalCalls:     stats.TotalCalls,
			SuccessRate:    normaliseSuccessRate(stats.SuccessRate),
			SuccessRateRaw: stats.SuccessRate,
			AvgLatencyMs:   stats.AvgLatencyMs,
			Revenue:        stats.Revenue,
			Period:         stats.Period,
			DailyCalls:     stats.DailyCalls,
		})
		return nil
	}
	fmt.Printf("📊 %s by %s\n\n", name, author)
	fmt.Printf("Period: %s\n\n", period)
	fmt.Printf("Calls:        %s\n", formatNumber(stats.TotalCalls))
	fmt.Printf("Success rate: %.2f%%\n", successRatePercent(stats.SuccessRate))
	fmt.Printf("Avg latency:  %.0f ms\n", stats.AvgLatencyMs)
	if stats.Revenue > 0 {
		fmt.Printf("Revenue:      $%.2f\n", stats.Revenue)
	}
	if len(stats.DailyCalls) > 0 {
		fmt.Printf("\nLast %d days:\n", len(stats.DailyCalls))
		maxCalls := int64(0)
		for _, c := range stats.DailyCalls {
			if c > maxCalls {
				maxCalls = c
			}
		}
		for _, calls := range stats.DailyCalls {
			barLen := 0
			if maxCalls > 0 {
				barLen = int(math.Round(float64(calls) / float64(maxCalls) * 20))
			}
			bar := strings.Repeat("█", barLen) + strings.Repeat("░", 20-barLen)
			fmt.Printf("  %s %s\n", bar, formatNumber(calls))
		}
	}
	return nil
}

func printGroupedStats(g *GroupedStatsResponse) {
	fmt.Printf("📊 %s by %s\n\n", g.Name, g.Author)
	fmt.Printf("Period: %s\n", g.Period)
	fmt.Printf("Group:  %s\n\n", g.By)
	if len(g.Buckets) == 0 {
		fmt.Println("No data for the selected period.")
		return
	}
	maxCalls := int64(0)
	for _, b := range g.Buckets {
		if b.Calls > maxCalls {
			maxCalls = b.Calls
		}
	}
	fmt.Printf("  %-24s  %12s\n", strings.ToUpper(g.By), "CALLS")
	for _, b := range g.Buckets {
		barLen := 0
		if maxCalls > 0 {
			barLen = int(math.Round(float64(b.Calls) / float64(maxCalls) * 20))
		}
		bar := strings.Repeat("█", barLen) + strings.Repeat("░", 20-barLen)
		fmt.Printf("  %-24s  %s %s\n", b.Value, bar, formatNumber(b.Calls))
		if b.Revenue > 0 {
			fmt.Printf("  %-24s    revenue: $%.2f\n", "", b.Revenue)
		}
	}
}

func formatNumber(n int64) string {
	if n >= 1_000_000 {
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	}
	if n >= 1_000 {
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	}
	return fmt.Sprintf("%d", n)
}
