package commands

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/spf13/cobra"
)

func NewTimeMachineCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "time-machine",
		Aliases: []string{"timemachine", "tm"},
		Short:   "Inspect, compare, and roll back function versions",
		Long: `Travel back in time to inspect, compare, and restore past function
versions.

Commands map to the platform versioning API:
  list     GET  /v1/functions/{author}/{name}/versions
  inspect  GET  /v1/functions/{id}/versions/{version}
  diff     GET  /v1/functions/{id}/versions/compare?v1=&v2=
  replay   POST /v1/functions/{id}/versions/{version}/rollback`,
		Example: `  ff time-machine list
  ff time-machine list alice/my-fn
  ff time-machine inspect 1.0.0 alice/my-fn
  ff time-machine diff 1.0.0 1.1.0 alice/my-fn
  ff time-machine replay 1.0.0 alice/my-fn
  ff time-machine list --json`,
	}
	cmd.AddCommand(newTimeMachineListCmd())
	cmd.AddCommand(newTimeMachineReplayCmd())
	cmd.AddCommand(newTimeMachineDiffCmd())
	cmd.AddCommand(newTimeMachineInspectCmd())
	return cmd
}

func TimeMachineCmd() *cobra.Command {
	return NewTimeMachineCmd()
}

type TimeSnapshot struct {
	Version   string `json:"version"`
	Hash      string `json:"hash"`
	Env       string `json:"env,omitempty"`
	State     string `json:"version_state,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
	Message   string `json:"message,omitempty"`
	Size      int    `json:"size,omitempty"`
	Active    bool   `json:"active,omitempty"`
}

type TimeListResponse struct {
	Function  string         `json:"function,omitempty"`
	Snapshots []TimeSnapshot `json:"snapshots"`
	Total     int            `json:"total,omitempty"`
}

// VersionDetail mirrors versioning.FunctionVersionResponse (camelCase JSON).
type VersionDeprecation struct {
	DeprecatedAt   string `json:"deprecatedAt,omitempty"`
	SunsetAt       string `json:"sunsetAt,omitempty"`
	Reason         string `json:"reason,omitempty"`
	MigrationGuide string `json:"migrationGuide,omitempty"`
	ReplacedBy     string `json:"replacedBy,omitempty"`
}

type VersionDetail struct {
	ID          string              `json:"id"`
	FunctionID  string              `json:"functionId"`
	Version     string              `json:"version"`
	Status      string              `json:"status"`
	PublishedAt string              `json:"publishedAt,omitempty"`
	IsLatest    bool                `json:"isLatest"`
	IsStable    bool                `json:"isStable"`
	Deprecation *VersionDeprecation `json:"deprecation,omitempty"`
}

// VersionCompareResult mirrors versioning.VersionDiffResponse.
type VersionDiffEntry struct {
	Field      string `json:"field"`
	FromValue  string `json:"fromValue"`
	ToValue    string `json:"toValue"`
	ChangeType string `json:"changeType"`
}

type VersionDiffSummary struct {
	TotalChanges    int      `json:"totalChanges"`
	Added           int      `json:"added"`
	Removed         int      `json:"removed"`
	Modified        int      `json:"modified"`
	Breaking        bool     `json:"breaking"`
	BreakingChanges []string `json:"breakingChanges"`
}

type VersionCompareResult struct {
	FunctionID string             `json:"functionId"`
	Version1   string             `json:"version1"`
	Version2   string             `json:"version2"`
	Changes    []VersionDiffEntry `json:"changes"`
	Summary    VersionDiffSummary `json:"summary"`
}

// RollbackResult mirrors versioning.RollbackVersionResponse.
type RollbackResult struct {
	RollbackID  string `json:"rollbackId"`
	FunctionID  string `json:"functionId"`
	FromVersion string `json:"fromVersion"`
	ToVersion   string `json:"toVersion"`
	Strategy    string `json:"strategy"`
	Status      string `json:"status"`
	InitiatedAt string `json:"initiatedAt"`
	CompletedAt string `json:"completedAt,omitempty"`
}

// --- list ---

func newTimeMachineListCmd() *cobra.Command {
	var asJSON bool
	var limit int
	cmd := &cobra.Command{
		Use:     "list [author/name]",
		Aliases: []string{"ls", "log"},
		Short:   "List function versions",
		Long:    `List all published versions of a function.`,
		Example: `  ff time-machine list
  ff time-machine list alice/my-fn
  ff time-machine list --limit 20
  ff time-machine list --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTimeMachineList(args, limit, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().IntVar(&limit, "limit", 50, "Maximum snapshots to show")
	return cmd
}

func runTimeMachineList(args []string, limit int, asJSON bool) error {
	author, name, err := resolveAuthorName(args)
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	var versions []FunctionVersion
	path := fmt.Sprintf("/v1/functions/%s/%s/versions", url.PathEscape(author), url.PathEscape(name))
	if err := client.Get(path, &versions); err != nil {
		return fmt.Errorf("could not fetch versions: %w", err)
	}

	resp := TimeListResponse{Function: author + "/" + name, Total: len(versions)}
	for _, v := range versions {
		hash := v.ContentHash
		if hash == "" {
			hash = v.SourceHash
		}
		resp.Snapshots = append(resp.Snapshots, TimeSnapshot{
			Version:   v.Version,
			Hash:      hash,
			Env:       v.Runtime,
			State:     v.VersionState,
			CreatedAt: v.PublishedAt,
			Message:   v.DeprecationReason,
			Size:      int(v.BundleSize),
			Active:    v.IsActive,
		})
	}
	if limit > 0 && len(resp.Snapshots) > limit {
		resp.Snapshots = resp.Snapshots[:limit]
	}

	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}

	if len(resp.Snapshots) == 0 {
		fmt.Printf("No versions for %s/%s.\n", author, name)
		return nil
	}

	fmt.Printf("\n⏰ Time Machine: %s/%s (%d versions)\n\n", author, name, len(resp.Snapshots))

	for _, s := range resp.Snapshots {
		hash := s.Hash
		if len(hash) > 10 {
			hash = hash[:10]
		}
		if hash == "" {
			hash = "-"
		}
		ts := s.CreatedAt
		if len(ts) > 19 {
			ts = ts[:19]
		}
		if ts == "" {
			ts = "-"
		}
		active := ""
		if s.Active {
			active = " ← active"
		}
		state := ""
		if s.State != "" {
			state = fmt.Sprintf(" [%s]", s.State)
		}
		msg := ""
		if s.Message != "" {
			msg = fmt.Sprintf("  %s", s.Message)
		}
		fmt.Printf("  v%-12s  %s  %s%s%s%s\n", s.Version, hash, ts, state, active, msg)
	}

	fmt.Println()
	return nil
}

// --- replay ---

func newTimeMachineReplayCmd() *cobra.Command {
	var asJSON bool
	var force bool
	cmd := &cobra.Command{
		Use:   "replay <version> [author/name]",
		Short: "Roll back to a previous version",
		Long: `Roll back the function to a previous version (equivalent to:
POST /v1/functions/{id}/versions/{version}/rollback with strategy=immediate).
The target version becomes the live version again.`,
		Example: `  ff time-machine replay 1.0.0
  ff time-machine replay 1.0.0 alice/my-fn
  ff time-machine replay 1.0.0 --force --json`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTimeMachineReplay(args[0], args[1:], force, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "Skip confirmation")
	return cmd
}

func runTimeMachineReplay(version string, tail []string, force, asJSON bool) error {
	author, name, err := resolveAuthorName(tail)
	if err != nil {
		return err
	}

	if !force && !YesMode && IsInteractive() {
		confirmed := PromptConfirm(
			fmt.Sprintf("Roll back %s/%s to v%s? The old version becomes the live version.", author, name, version),
			false,
		)
		if !confirmed {
			fmt.Println("Replay cancelled.")
			return nil
		}
	}

	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	functionID, err := client.GetFunctionID(author, name)
	if err != nil {
		return fmt.Errorf("function not found: %w", err)
	}

	path := fmt.Sprintf("/v1/functions/%s/versions/%s/rollback", url.PathEscape(functionID), url.PathEscape(version))
	body := map[string]any{"toVersion": version, "strategy": "immediate"}
	var result RollbackResult
	if err := client.Post(path, body, &result); err != nil {
		return fmt.Errorf("could not replay v%s: %w", version, err)
	}

	if asJSON || WantJSON() {
		printJSON(map[string]any{
			"function": author + "/" + name,
			"replayed": version,
			"result":   result,
		})
		return nil
	}

	fmt.Printf("✅ Rolled back %s/%s to v%s\n", author, name, result.ToVersion)
	if result.FromVersion != "" {
		fmt.Printf("   From: v%s → v%s (%s)\n", result.FromVersion, result.ToVersion, result.Status)
	}
	fmt.Printf("   Run 'ff test' to verify.\n")
	return nil
}

// --- diff ---

func newTimeMachineDiffCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "diff <from> <to> [author/name]",
		Short: "Diff two function versions",
		Long: `Compare two versions of a function and show what changed
(GET /v1/functions/{id}/versions/compare?v1=&v2=).`,
		Example: `  ff time-machine diff 1.0.0 1.1.0
  ff time-machine diff 1.0.0 1.1.0 alice/my-fn
  ff time-machine diff v1.0.0 v1.1.0 --json`,
		Args: cobra.RangeArgs(2, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTimeMachineDiff(args[0], args[1], args[2:], asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runTimeMachineDiff(from, to string, tail []string, asJSON bool) error {
	author, name, err := resolveAuthorName(tail)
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

	q := url.Values{}
	q.Set("v1", from)
	q.Set("v2", to)
	var diff VersionCompareResult
	path := fmt.Sprintf("/v1/functions/%s/versions/compare?%s", url.PathEscape(functionID), q.Encode())
	if err := client.Get(path, &diff); err != nil {
		return fmt.Errorf("could not diff versions: %w", err)
	}

	if asJSON || WantJSON() {
		printJSON(diff)
		return nil
	}

	fmt.Printf("\n⏪ Time Machine Diff: %s/%s\n", author, name)
	fmt.Println(strings.Repeat("─", 60))
	fmt.Printf("  From: v%s\n", from)
	fmt.Printf("  To:   v%s\n", to)

	if len(diff.Changes) == 0 {
		fmt.Printf("\n  ✅ No differences — versions are identical.\n\n")
		return nil
	}

	s := diff.Summary
	fmt.Printf("\n  Summary: %d change(s) — %d added, %d removed, %d modified",
		s.TotalChanges, s.Added, s.Removed, s.Modified)
	if s.Breaking {
		fmt.Printf(", BREAKING")
	}
	fmt.Println()

	fmt.Printf("\n  %-20s  %-20s  %s\n", "FIELD", "FROM", "TO")
	fmt.Println("  " + strings.Repeat("─", 56))

	for _, c := range diff.Changes {
		before := formatDiffValue(c.FromValue)
		after := formatDiffValue(c.ToValue)
		kindIcon := ""
		switch c.ChangeType {
		case "added":
			kindIcon = "+"
		case "removed":
			kindIcon = "-"
		case "modified", "changed":
			kindIcon = "~"
		}
		fmt.Printf("  %s %-19s  %-20s  %s\n", kindIcon, c.Field, before, after)
	}
	if len(s.BreakingChanges) > 0 {
		fmt.Printf("\n  Breaking changes:\n")
		for _, b := range s.BreakingChanges {
			fmt.Printf("    • %s\n", b)
		}
	}

	fmt.Printf("\n  %d change(s) between v%s and v%s\n\n", len(diff.Changes), from, to)
	return nil
}

// --- inspect ---

func newTimeMachineInspectCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "inspect <version> [author/name]",
		Short: "Inspect a specific version",
		Long:  `View details of a specific function version.`,
		Example: `  ff time-machine inspect 1.0.0
  ff time-machine inspect 1.0.0 alice/my-fn
  ff time-machine inspect 1.0.0 --json`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTimeMachineInspect(args[0], args[1:], asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runTimeMachineInspect(version string, tail []string, asJSON bool) error {
	author, name, err := resolveAuthorName(tail)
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

	var detail VersionDetail
	path := fmt.Sprintf("/v1/functions/%s/versions/%s", url.PathEscape(functionID), url.PathEscape(version))
	if err := client.Get(path, &detail); err != nil {
		return fmt.Errorf("could not inspect v%s: %w", version, err)
	}

	if asJSON || WantJSON() {
		printJSON(detail)
		return nil
	}

	fmt.Printf("\n🔍 Version: %s/%s v%s\n", author, name, version)
	fmt.Println(strings.Repeat("─", 55))
	fmt.Printf("  ID:        %s\n", detail.ID)
	fmt.Printf("  Version:   %s\n", detail.Version)
	fmt.Printf("  Status:    %s\n", detail.Status)
	if detail.PublishedAt != "" {
		fmt.Printf("  Published: %s\n", detail.PublishedAt)
	}
	if detail.IsLatest {
		fmt.Printf("  Latest:    yes\n")
	}
	if detail.IsStable {
		fmt.Printf("  Stable:    yes\n")
	}
	if d := detail.Deprecation; d != nil {
		fmt.Printf("  Deprecated: %s", d.Reason)
		if d.ReplacedBy != "" {
			fmt.Printf(" (replaced by %s)", d.ReplacedBy)
		}
		fmt.Println()
		if d.MigrationGuide != "" {
			fmt.Printf("  Migration: %s\n", d.MigrationGuide)
		}
	}
	fmt.Println()
	return nil
}

func formatDiffValue(v string) string {
	if v == "" {
		return "-"
	}
	if len(v) > 18 {
		return v[:15] + "..."
	}
	return v
}
