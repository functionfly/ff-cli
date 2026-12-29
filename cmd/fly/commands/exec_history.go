package commands

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func NewExecHistoryCmd() *cobra.Command {
	var asJSON bool
	var function string
	var limit int
	var status string
	var runtimeFilter string
	cmd := &cobra.Command{
		Use:     "exec-history [id]",
		Aliases: []string{"exec", "history"},
		Short:   "View past function executions",
		Long: `View execution history for your functions.

Without an argument, lists recent executions across all functions from
GET /v1/dev/executions. Pass an execution ID to fetch a single run from
GET /v1/dev/executions/{id}.

Filters (function_name, status) are passed to the API; runtime is also sent
as a query parameter when provided.`,
		Example: `  ff exec-history
  ff exec-history <execution-id>
  ff exec-history --function my-fn
  ff exec-history --function my-fn --limit 10
  ff exec-history --status error
  ff exec-history <id> --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				return runExecHistoryGet(args[0], asJSON)
			}
			return runExecHistoryList(function, status, runtimeFilter, limit, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVarP(&function, "function", "f", "", "Filter by function name")
	cmd.Flags().IntVarP(&limit, "limit", "n", 25, "Number of executions to show (1-100)")
	cmd.Flags().StringVar(&status, "status", "", "Filter by status (success, error, timeout)")
	cmd.Flags().StringVar(&runtimeFilter, "runtime", "", "Filter by runtime")
	return cmd
}

// Execution matches the platform's devexecutions.ExecutionRecord.
type Execution struct {
	ID           string `json:"id"`
	FunctionID   string `json:"function_id,omitempty"`
	FunctionName string `json:"function_name,omitempty"`
	Runtime      string `json:"runtime,omitempty"`
	Status       string `json:"status"`
	DurationMs   int64  `json:"duration_ms,omitempty"`
	CreatedAt    string `json:"created_at,omitempty"`
}

type ExecutionListResponse struct {
	Data       []Execution `json:"data"`
	NextCursor string      `json:"next_cursor,omitempty"`
}

type ExecutionDetailResponse struct {
	Data Execution `json:"data"`
}

func runExecHistoryList(function, status, runtimeFilter string, limit int, asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	if limit < 1 {
		limit = 1
	}
	if limit > 100 {
		limit = 100
	}

	params := url.Values{}
	params.Set("limit", strconv.Itoa(limit))
	if function != "" {
		params.Set("function_name", function)
	}
	if status != "" {
		params.Set("status", status)
	}
	if runtimeFilter != "" {
		params.Set("runtime", runtimeFilter)
	}

	var resp ExecutionListResponse
	if err := client.Get("/v1/dev/executions?"+params.Encode(), &resp); err != nil {
		return fmt.Errorf("could not fetch execution history: %w", err)
	}

	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}

	if len(resp.Data) == 0 {
		fmt.Println("No executions found.")
		if function != "" {
			fmt.Printf("\nThe function %s may not have been invoked yet.\n", function)
		}
		return nil
	}

	fmt.Printf("\nExecutions (%d)\n\n", len(resp.Data))
	fmt.Printf("  %-12s  %-28s  %-12s  %-8s  %-10s  %s\n",
		"ID", "FUNCTION", "RUNTIME", "STATUS", "DURATION", "TIME")
	fmt.Println("  " + strings.Repeat("-", 96))

	for _, ex := range resp.Data {
		id := ex.ID
		if len(id) > 10 {
			id = id[:10]
		}
		fn := ex.FunctionName
		if fn == "" {
			fn = ex.FunctionID
		}
		if len(fn) > 26 {
			fn = fn[:26] + ".."
		}
		rt := ex.Runtime
		if rt == "" {
			rt = "-"
		}
		statusIcon := statusEmoji(ex.Status)
		duration := "-"
		if ex.DurationMs > 0 {
			duration = fmt.Sprintf("%dms", ex.DurationMs)
		}
		ts := formatExecTime(ex.CreatedAt)

		fmt.Printf("  %-12s  %-28s  %-12s  %s%-6s  %-10s  %s\n",
			id, fn, rt, statusIcon, ex.Status, duration, ts)
	}

	if resp.NextCursor != "" {
		fmt.Printf("\nMore results available (next_cursor: %s)\n", resp.NextCursor)
	}
	fmt.Println()
	return nil
}

func runExecHistoryGet(id string, asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	var resp ExecutionDetailResponse
	if err := client.Get("/v1/dev/executions/"+url.PathEscape(id), &resp); err != nil {
		return fmt.Errorf("could not fetch execution %s: %w", id, err)
	}

	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}

	detail := resp.Data
	fn := detail.FunctionName
	if fn == "" {
		fn = detail.FunctionID
	}
	statusIcon := statusEmoji(detail.Status)

	fmt.Printf("\nExecution %s\n\n", detail.ID)
	fmt.Printf("  Status:     %s %s\n", statusIcon, detail.Status)
	if fn != "" {
		fmt.Printf("  Function:   %s\n", fn)
	}
	if detail.FunctionID != "" && detail.FunctionID != fn {
		fmt.Printf("  FunctionID: %s\n", detail.FunctionID)
	}
	if detail.Runtime != "" {
		fmt.Printf("  Runtime:    %s\n", detail.Runtime)
	}
	if detail.DurationMs > 0 {
		fmt.Printf("  Duration:   %dms\n", detail.DurationMs)
	}
	if detail.CreatedAt != "" {
		fmt.Printf("  Created:    %s\n", detail.CreatedAt)
	}
	fmt.Println()
	return nil
}

func statusEmoji(s string) string {
	switch strings.ToLower(s) {
	case "success", "ok", "succeeded", "completed":
		return "✅"
	case "error", "failed", "failure":
		return "❌"
	case "timeout":
		return "⏱️"
	case "running":
		return "🔄"
	default:
		return "⚪"
	}
}

func formatExecTime(ts string) string {
	if ts == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		if len(ts) > 19 {
			return ts[:19]
		}
		return ts
	}
	if time.Since(t) < 24*time.Hour {
		return t.Format("15:04:05")
	}
	return t.Format("Jan 02 15:04")
}

func printIndented(v interface{}) {
	data, ok := v.([]byte)
	if !ok {
		printJSON(v)
		return
	}
	fmt.Printf("    %s\n", string(data))
}
