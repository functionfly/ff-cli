package commands

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strconv"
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
		Short: "Show execution logs for a function",
		Long: `Fetch recent execution logs for a function.

The API returns the most recent N log lines (--tail / limit). All other
filters are applied client-side on the returned rows:
  --level    info|warn|error
  --region   <region/source>      (matched against the row's region/source field)
  --since    <duration>            (e.g. 1h, 30m, 2d)
  --from     <RFC3339 timestamp>  (takes precedence over --since when both set)
  --grep     <regex>              (applied to each log message)
  --tail     N                    (number of rows requested from the API, default 50)

There is no server-sent log stream; --follow polls for new rows every 3 seconds.`,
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
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Poll for new log lines (Ctrl+C to stop)")
	cmd.Flags().IntVar(&tail, "tail", 50, "Number of recent log lines to request from the API")
	cmd.Flags().StringVar(&since, "since", "", "Only show logs newer than this duration (e.g. 1h, 30m, 2d)")
	cmd.Flags().StringVar(&level, "level", "", "Filter by log level (info, warn, error)")
	cmd.Flags().StringVar(&grep, "grep", "", "Client-side regex filter applied to log message text")
	cmd.Flags().StringVar(&region, "region", "", "Filter by region/source (client-side)")
	cmd.Flags().StringVar(&from, "from", "", "Only show logs at or after this RFC3339 timestamp")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output logs as JSON")
	return cmd
}

// LogEntry is the CLI's view of a platform FunctionLog row.
type LogEntry struct {
	ID         string    `json:"id,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
	Level      string    `json:"level"`
	Message    string    `json:"message"`
	Source     string    `json:"source,omitempty"`
	RequestID  string    `json:"request_id,omitempty"`
	LatencyMs  int64     `json:"latency_ms,omitempty"`
	StatusCode int       `json:"status_code,omitempty"`
	Region     string    `json:"region,omitempty"`
	Cached     bool      `json:"cached,omitempty"`
}

type logListResponse struct {
	Logs []LogEntry `json:"logs"`
}

// parseLogSince parses durations like "1h", "30m", "2d", "1w".
func parseLogSince(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty duration")
	}
	if strings.HasSuffix(s, "d") || strings.HasSuffix(s, "w") {
		n, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSuffix(s, "d"), "w"), 64)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("invalid duration %q (use e.g. 1h, 30m, 2d)", s)
		}
		unit := 24 * time.Hour
		if strings.HasSuffix(s, "w") {
			unit = 7 * 24 * time.Hour
		}
		return time.Duration(n * float64(unit)), nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid duration %q (use e.g. 1h, 30m, 2d)", s)
	}
	return d, nil
}

func logEntryMatches(e LogEntry, since time.Time, level, region string, grepRE *regexp.Regexp) bool {
	if !since.IsZero() && e.Timestamp.Before(since) {
		return false
	}
	if level != "" {
		want := strings.ToLower(level)
		got := strings.ToLower(e.Level)
		if want == "warn" || want == "warning" {
			if got != "warn" && got != "warning" {
				return false
			}
		} else if got != want {
			return false
		}
	}
	if region != "" && !strings.EqualFold(e.Region, region) && !strings.EqualFold(e.Source, region) {
		return false
	}
	return matchesGrep(e.Message, grepRE)
}

func runLogs(args []string, follow bool, tail int, since, level, region string, from time.Time, grepRE *regexp.Regexp, asJSON bool) error {
	author, name, err := resolveAuthorName(args)
	if err != nil {
		return err
	}
	var sinceTime time.Time
	if !from.IsZero() {
		sinceTime = from
	} else if since != "" {
		d, err := parseLogSince(since)
		if err != nil {
			return err
		}
		sinceTime = time.Now().Add(-d)
	}
	if tail <= 0 {
		tail = 50
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	if !asJSON && !WantJSON() {
		fmt.Printf("📋 Logs for %s/%s\n", author, name)
		if follow {
			fmt.Printf("   Following (polling every 3s, Ctrl+C to stop)\n")
		}
		if grepRE != nil {
			fmt.Printf("   Client-side grep: %s\n", grepRE.String())
		}
		fmt.Println()
	}
	// The backend mounts logs at GET /v1/functions/{id}/logs — keyed on the
	// function UUID, not author/name — and reads only the `limit` query param.
	fn, err := client.GetFunction(author, name)
	if err != nil {
		return fmt.Errorf("function not found: %w", err)
	}
	if fn == nil || fn.ID == "" {
		return fmt.Errorf("function %s/%s has no id", author, name)
	}
	params := url.Values{}
	params.Set("limit", strconv.Itoa(tail))
	path := fmt.Sprintf("/v1/functions/%s/logs?%s", url.PathEscape(fn.ID), params.Encode())

	fetch := func() ([]LogEntry, error) {
		var resp logListResponse
		if err := client.Get(path, &resp); err != nil {
			return nil, err
		}
		return resp.Logs, nil
	}

	if follow {
		return followLogs(fetch, sinceTime, level, region, grepRE, asJSON)
	}

	logs, err := fetch()
	if err != nil {
		return fmt.Errorf("could not fetch logs: %w", err)
	}
	filtered := make([]LogEntry, 0, len(logs))
	for _, e := range logs {
		if logEntryMatches(e, sinceTime, level, region, grepRE) {
			filtered = append(filtered, e)
		}
	}
	if asJSON || WantJSON() {
		data, _ := json.MarshalIndent(filtered, "", "  ")
		fmt.Println(string(data))
		return nil
	}
	if len(filtered) == 0 {
		fmt.Println("No logs found.")
		fmt.Println("   → Your function may not have been invoked yet")
		return nil
	}
	for _, entry := range filtered {
		printLogEntry(entry, false)
	}
	return nil
}

// followLogs polls the logs endpoint and prints rows it has not seen yet.
func followLogs(fetch func() ([]LogEntry, error), since time.Time, level, region string, grepRE *regexp.Regexp, asJSON bool) error {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	seen := map[string]bool{}
	poll := func() error {
		entries, err := fetch()
		if err != nil {
			return err
		}
		for _, e := range entries {
			key := e.ID
			if key == "" {
				key = e.Timestamp.Format(time.RFC3339Nano) + "|" + e.Level + "|" + e.Message
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			if logEntryMatches(e, since, level, region, grepRE) {
				printLogEntry(e, asJSON || WantJSON())
			}
		}
		return nil
	}
	if err := poll(); err != nil {
		return fmt.Errorf("could not fetch logs: %w", err)
	}
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-sigCh:
			if !asJSON && !WantJSON() {
				fmt.Printf("\n🛑 Stopped following logs\n")
			}
			return nil
		case <-ticker.C:
			if err := poll(); err != nil {
				fmt.Fprintf(os.Stderr, "⚠️  log poll failed: %v\n", err)
			}
		}
	}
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
	if entry.Source != "" {
		extras += fmt.Sprintf(" [%s]", entry.Source)
	}
	if entry.LatencyMs > 0 {
		extras += fmt.Sprintf(" %dms", entry.LatencyMs)
	}
	if entry.StatusCode > 0 {
		extras += fmt.Sprintf(" HTTP/%d", entry.StatusCode)
	}
	if entry.Region != "" && entry.Region != entry.Source {
		extras += fmt.Sprintf(" [%s]", entry.Region)
	}
	if entry.Cached {
		extras += " (cached)"
	}
	fmt.Printf("%s %s%-5s%s %s%s\n", ts, levelColor, level, reset, entry.Message, extras)
}
