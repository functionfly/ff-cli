package commands

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/spf13/cobra"
)

func NewAnalyticsCmd() *cobra.Command {
	var asJSON bool
	var series bool
	var period string
	cmd := &cobra.Command{
		Use:     "analytics [author/name]",
		Aliases: []string{"metrics", "insights"},
		Short:   "Show function metrics and latency series",
		Long: `Show resource and reliability metrics for a function.

The platform serves two endpoints, both keyed on the function UUID and
restricted to the owning tenant:
  GET /v1/functions/{id}/metrics             aggregate metrics
  GET /v1/functions/{id}/metrics/latency     latency time series (--series)

The aggregate endpoint returns requests, latency percentiles, error rate,
uptime, retries, cost, CPU and memory. There is no comparison or breakdown
dimension parameter, so those options do not exist.`,
		Example: `  ff analytics
  ff analytics alice/my-fn
  ff analytics alice/my-fn --series --period 24h
  ff analytics alice/my-fn --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAnalytics(args, period, series, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&series, "series", false, "Show the latency time series instead of aggregate metrics")
	cmd.Flags().StringVar(&period, "period", "24h", "Latency series period (used with --series; e.g. 1h, 24h, 7d)")
	return cmd
}

type LatencyMetrics struct {
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
	P99 float64 `json:"p99"`
	Avg float64 `json:"avg"`
}

type RetryMetrics struct {
	Count int     `json:"count"`
	Rate  float64 `json:"rate"`
}

type CostMetrics struct {
	TotalUSD float64 `json:"total_usd"`
}

// FunctionMetrics mirrors the platform's types.FunctionMetricsResponse.
type FunctionMetrics struct {
	Requests      int            `json:"requests"`
	LatencyMs     LatencyMetrics `json:"latency_ms"`
	ErrorRate     float64        `json:"error_rate"`
	UptimePercent float64        `json:"uptime_percent"`
	Retries       RetryMetrics   `json:"retries"`
	Costs         CostMetrics    `json:"costs_usd"`
	CPUAvg        float64        `json:"cpu_avg_seconds"`
	MemoryPeakAvg float64        `json:"memory_peak_avg_bytes"`
}

type LatencyPoint struct {
	Timestamp string  `json:"timestamp"`
	P50       float64 `json:"p50_ms"`
	P95       float64 `json:"p95_ms"`
	P99       float64 `json:"p99_ms"`
	Avg       float64 `json:"avg_ms"`
	Count     int     `json:"count"`
}

type LatencySeries struct {
	FunctionID     string         `json:"function_id"`
	Period         string         `json:"period"`
	Resolution     string         `json:"resolution"`
	Series         []LatencyPoint `json:"series"`
	DataSufficient bool           `json:"data_sufficient"`
	SampleSize     int            `json:"sample_size"`
}

type AnalyticsPayload struct {
	Function string          `json:"function"`
	Metrics  FunctionMetrics `json:"metrics"`
}

func runAnalytics(args []string, period string, series, asJSON bool) error {
	author, name, err := resolveAuthorName(args)
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	functionID, err := client.GetFunctionID(author, name)
	if err != nil {
		return fmt.Errorf("function not found: %w", err)
	}

	if series {
		q := url.Values{}
		if period != "" {
			q.Set("period", period)
		}
		path := fmt.Sprintf("/v1/functions/%s/metrics/latency", url.PathEscape(functionID))
		if len(q) > 0 {
			path += "?" + q.Encode()
		}
		var resp LatencySeries
		if err := client.Get(path, &resp); err != nil {
			return fmt.Errorf("could not fetch latency series: %w", err)
		}
		if asJSON || WantJSON() {
			printJSON(resp)
			return nil
		}
		printLatencySeries(author, name, resp)
		return nil
	}

	var metrics FunctionMetrics
	path := fmt.Sprintf("/v1/functions/%s/metrics", url.PathEscape(functionID))
	if err := client.Get(path, &metrics); err != nil {
		return fmt.Errorf("could not fetch metrics: %w", err)
	}

	payload := AnalyticsPayload{Function: author + "/" + name, Metrics: metrics}
	if asJSON || WantJSON() {
		printJSON(payload)
		return nil
	}
	printAnalytics(payload)
	return nil
}

func printAnalytics(a AnalyticsPayload) {
	m := a.Metrics
	fmt.Printf("\n📊 Analytics: %s\n", a.Function)
	fmt.Println(strings.Repeat("─", 60))
	fmt.Printf("\n  Requests:      %s\n", formatNumber(int64(m.Requests)))
	fmt.Printf("  Error rate:    %.2f%%\n", m.ErrorRate*100)
	fmt.Printf("  Uptime:        %.2f%%\n", m.UptimePercent)
	fmt.Printf("  Retries:       %d (%.2f%%)\n", m.Retries.Count, m.Retries.Rate*100)

	fmt.Printf("\n  ⏱️  Latency\n")
	fmt.Printf("    Avg:  %.1f ms\n", m.LatencyMs.Avg)
	fmt.Printf("    P50:  %.1f ms\n", m.LatencyMs.P50)
	fmt.Printf("    P95:  %.1f ms\n", m.LatencyMs.P95)
	fmt.Printf("    P99:  %.1f ms\n", m.LatencyMs.P99)

	fmt.Printf("\n  💰 Cost & Resources\n")
	fmt.Printf("    Cost:    $%.6f\n", m.Costs.TotalUSD)
	fmt.Printf("    CPU avg: %.4f s\n", m.CPUAvg)
	fmt.Printf("    Memory:  %.0f bytes peak avg\n", m.MemoryPeakAvg)
	fmt.Println()
}

func printLatencySeries(author, name string, s LatencySeries) {
	fmt.Printf("\n📈 Latency Series: %s/%s (%s, resolution %s)\n", author, name, s.Period, s.Resolution)
	fmt.Println(strings.Repeat("─", 70))
	if !s.DataSufficient {
		fmt.Printf("  ⚠️  Insufficient data (sample size: %d)\n", s.SampleSize)
	}
	if len(s.Series) == 0 {
		fmt.Println("  No latency points in this window.")
		fmt.Println()
		return
	}
	fmt.Printf("  %-20s  %-8s  %-8s  %-8s  %-8s  %s\n", "TIME", "AVG", "P50", "P95", "P99", "COUNT")
	for _, p := range s.Series {
		ts := shortTime(p.Timestamp)
		fmt.Printf("  %-20s  %-8.1f  %-8.1f  %-8.1f  %-8.1f  %d\n", ts, p.Avg, p.P50, p.P95, p.P99, p.Count)
	}
	fmt.Println()
}
