package commands

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

func NewLogsCmd() *cobra.Command {
	var follow bool
	var tail int
	var since string
	var asJSON bool
	var level string
	var grep string
	var region string
	var from string
	cmd := &cobra.Command{
		Use:   "logs [author/name]",
		Short: "Stream live execution logs",
		Long: `Fetch or stream execution logs for a function.

Filters:
  --level    info|warn|error      (server-side)
  --region   <region>             (server-side)
  --since    <duration>            (server-side, e.g. 1h, 30m)
  --from     <RFC3339 timestamp>  (server-side, takes precedence over --since when both set)
  --grep     <regex>              (client-side filter applied to each log line)
  --tail     N                    (server-side, default 50)`,
		Example: "  ff logs\n  ff logs alice/my-fn\n  ff logs --follow\n  ff logs --tail 100\n  ff logs --level error\n  ff logs --region iad --grep 'panic|error'\n  ff logs --from 2026-09-01T00:00:00Z\n  ff logs --json",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var fromTime time.Time
			if from != "" {
				t, err := time.Parse(time.RFC3339, from)
				if err != nil {
					return fmt.Errorf("--from %q is not a valid RFC3339 timestamp (e.g. 2026-09-01T00:00:00Z): %w", from, err)
				}
				fromTime = t
			}
			var grepRE *regexp.Regexp
			if grep != "" {
				re, err := regexp.Compile(grep)
				if err != nil {
					return fmt.Errorf("--grep %q is not a valid regular expression: %w", grep, err)
				}
				grepRE = re
			}
			return runLogs(args, follow, tail, since, level, region, fromTime, grepRE, asJSON)
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Stream logs in real-time")
	cmd.Flags().IntVar(&tail, "tail", 50, "Number of recent log lines to show")
	cmd.Flags().StringVar(&since, "since", "", "Show logs since duration (e.g. 1h, 30m)")
	cmd.Flags().StringVar(&level, "level", "", "Filter by log level (info, warn, error)")
	cmd.Flags().StringVar(&grep, "grep", "", "Client-side regex filter applied to log message text")
	cmd.Flags().StringVar(&region, "region", "", "Server-side region filter (e.g. iad, sjc, fra)")
	cmd.Flags().StringVar(&from, "from", "", "Server-side RFC3339 start timestamp (e.g. 2026-09-01T00:00:00Z)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output logs as JSON")
	return cmd
}

type LogEntry struct {
	Timestamp  time.Time `json:"timestamp"`
	Level      string    `json:"level"`
	Message    string    `json:"message"`
	RequestID  string    `json:"request_id,omitempty"`
	LatencyMs  int64     `json:"latency_ms,omitempty"`
	StatusCode int       `json:"status_code,omitempty"`
	Region     string    `json:"region,omitempty"`
	Cached     bool      `json:"cached,omitempty"`
}

func runLogs(args []string, follow bool, tail int, since, level, region string, from time.Time, grepRE *regexp.Regexp, asJSON bool) error {
	author, name, err := resolveAuthorName(args)
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	if !asJSON && !WantJSON() {
		fmt.Printf("📋 Logs for %s/%s\n", author, name)
		if follow {
			fmt.Printf("   Streaming... (Ctrl+C to stop)\n")
		}
		if grepRE != nil {
			fmt.Printf("   Client-side grep: %s\n", grepRE.String())
		}
		fmt.Println()
	}
	params := url.Values{}
	params.Set("tail", fmt.Sprintf("%d", tail))
	if level != "" {
		params.Set("level", level)
	}
	if region != "" {
		params.Set("region", region)
	}
	// --from takes precedence over --since when both are provided.
	if !from.IsZero() {
		params.Set("from", from.UTC().Format(time.RFC3339))
	} else if since != "" {
		params.Set("since", since)
	}
	// The backend mounts logs at GET /v1/functions/{id}/logs — keyed on the
	// function UUID, not author/name (internal/api/routes_platform.go). Resolve
	// the UUID first so the request matches the registered route.
	fn, err := client.GetFunction(author, name)
	if err != nil {
		return fmt.Errorf("function not found: %w", err)
	}
	path := fmt.Sprintf("/v1/functions/%s/logs?%s", url.PathEscape(fn.ID), params.Encode())
	if follow {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		done := make(chan struct{})
		var streamErr error
		go func() {
			defer close(done)
			streamErr = client.StreamLines(path+"&stream=true", func(line string) bool {
				select {
				case <-sigCh:
					return false
				default:
				}
				if line == "" || strings.HasPrefix(line, ":") {
					return true
				}
				data := strings.TrimPrefix(line, "data: ")
				var entry LogEntry
				if jsonErr := json.Unmarshal([]byte(data), &entry); jsonErr != nil {
					if matchesGrep(data, grepRE) {
						fmt.Println(data)
					}
					return true
				}
				if matchesGrep(entry.Message, grepRE) {
					printLogEntry(entry, asJSON)
				}
				return true
			})
		}()
		select {
		case <-sigCh:
		case <-done:
		}
		fmt.Printf("\n🛑 Stopped streaming logs\n")
		return streamErr
	}
	var logs []LogEntry
	if err := client.Get(path, &logs); err != nil {
		return fmt.Errorf("could not fetch logs: %w", err)
	}
	filtered := logs[:0]
	for _, e := range logs {
		if matchesGrep(e.Message, grepRE) {
			filtered = append(filtered, e)
		}
	}
	logs = filtered
	if asJSON {
		data, _ := json.MarshalIndent(logs, "", "  ")
		fmt.Println(string(data))
		return nil
	}
	if len(logs) == 0 {
		fmt.Println("No logs found.")
		fmt.Println("   → Your function may not have been invoked yet")
		return nil
	}
	for _, entry := range logs {
		printLogEntry(entry, false)
	}
	return nil
}

func matchesGrep(message string, re *regexp.Regexp) bool {
	if re == nil {
		return true
	}
	return re.MatchString(message)
}

func printLogEntry(entry LogEntry, asJSON bool) {
	if asJSON {
		data, _ := json.Marshal(entry)
		fmt.Println(string(data))
		return
	}
	ts := entry.Timestamp.Format("15:04:05")
	level := strings.ToUpper(entry.Level)
	useColor := IsColorTerminal()
	levelColor := ""
	reset := ""
	if useColor {
		reset = "\033[0m"
		switch strings.ToLower(entry.Level) {
		case "error":
			levelColor = "\033[31m"
		case "warn", "warning":
			levelColor = "\033[33m"
		case "info":
			levelColor = "\033[36m"
		}
	}
	extras := ""
	if entry.LatencyMs > 0 {
		extras += fmt.Sprintf(" %dms", entry.LatencyMs)
	}
	if entry.StatusCode > 0 {
		extras += fmt.Sprintf(" HTTP/%d", entry.StatusCode)
	}
	if entry.Region != "" {
		extras += fmt.Sprintf(" [%s]", entry.Region)
	}
	if entry.Cached {
		extras += " (cached)"
	}
	fmt.Printf("%s %s%-5s%s %s%s\n", ts, levelColor, level, reset, entry.Message, extras)
}
