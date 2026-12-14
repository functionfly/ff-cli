package commands

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// ── API types ────────────────────────────────────────────────────────────────

// StatusFunction is one row in `ff status`. Sourced from
// GET /v2/functions/mine (HandleListMyFunctions), which returns the registry
// function-info payload for the authenticated user.
type StatusFunction struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Author          string            `json:"author,omitempty"`
	LatestVersion   string            `json:"latest_version"`
	Version         string            `json:"version,omitempty"`
	Environments    []string          `json:"environments,omitempty"`
	EnvironmentMap  map[string]string `json:"environment_versions,omitempty"`
	LastInvocation  time.Time         `json:"last_invocation,omitempty"`
	SuccessRate     float64           `json:"success_rate"`
	TrafficPercent  int               `json:"traffic_percent"`
	DeployedRegions []string          `json:"deployed_regions,omitempty"`
	Visibility      string            `json:"visibility,omitempty"`
}

type StatusResponse struct {
	Username  string           `json:"username"`
	Functions []StatusFunction `json:"functions"`
	Total     int              `json:"total"`
}

// ── Command ──────────────────────────────────────────────────────────────────

// NewStatusCmd creates `ff status` — a kubectl-style overview of every
// function the authenticated user owns.
func NewStatusCmd() *cobra.Command {
	var envFilter string
	cmd := &cobra.Command{
		Use:     "status",
		Aliases: []string{"ls-functions"},
		Short:   "List every deployed function for the current user",
		Long: `List every deployed function for the authenticated user, along with the
version tagged per environment, last invocation, success rate, and traffic
share. Inspired by kubectl get all.

  ff status
  ff status --env production
  ff status --format json
  ff --format json status`,
		Example: "  ff status\n  ff status --env production\n  ff status --format json",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStatus(envFilter)
		},
	}
	cmd.Flags().StringVar(&envFilter, "env", "", "Filter rows by environment (e.g. production)")
	return cmd
}

func runStatus(envFilter string) error {
	creds, err := requireAuth()
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	resp, err := fetchStatus(client, creds.User.Username)
	if err != nil {
		return err
	}
	if envFilter != "" {
		resp.Functions = filterStatusByEnv(resp.Functions, envFilter)
	}
	if WantJSON() {
		printJSON(resp)
		return nil
	}
	printStatusTable(resp, envFilter)
	return nil
}

// fetchStatus lists the authenticated user's functions via
// GET /v2/functions/mine. That endpoint is owner-scoped from the JWT, so no
// username is interpolated into the path (the previous
// /v1/registry/users/{username}/functions shape does not exist on the backend).
// It is paginated, so we follow `total` until every row is collected.
func fetchStatus(client *APIClient, username string) (*StatusResponse, error) {
	if username == "" {
		username = "me"
	}

	const pageSize = 100
	var all []StatusFunction
	total := 0

	for offset := 0; ; offset += pageSize {
		var page struct {
			Functions []StatusFunction `json:"functions"`
			Total     int              `json:"total"`
		}
		path := fmt.Sprintf("/v2/functions/mine?limit=%d&offset=%d", pageSize, offset)
		if err := client.Get(path, &page); err != nil {
			if offset == 0 {
				return nil, err
			}
			// A later page failing should not discard what we already have.
			break
		}
		all = append(all, page.Functions...)
		if page.Total > 0 {
			total = page.Total
		}
		if len(page.Functions) < pageSize || (total > 0 && len(all) >= total) {
			break
		}
		// Defensive stop so a backend that ignores `offset` can't spin forever.
		if len(page.Functions) == 0 {
			break
		}
	}

	if total == 0 {
		total = len(all)
	}
	// The endpoint omits latest_version on some responses; fall back to version.
	for i := range all {
		if all[i].LatestVersion == "" {
			all[i].LatestVersion = all[i].Version
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })

	return &StatusResponse{Username: username, Functions: all, Total: total}, nil
}

func printStatusTable(resp *StatusResponse, envFilter string) {
	header := []string{"NAME", "VERSION", "ENV", "LAST INVOCATION", "SUCCESS RATE", "TRAFFIC %"}
	fmt.Printf("%s\n", strings.Join(header, " | "))
	if len(resp.Functions) == 0 {
		fmt.Println("(no functions deployed)")
		return
	}
	for _, fn := range resp.Functions {
		env := strings.Join(fn.Environments, ",")
		if envFilter != "" {
			env = envFilter
		}
		last := "—"
		if !fn.LastInvocation.IsZero() {
			last = fn.LastInvocation.Format(time.RFC3339)
		}
		success := fmt.Sprintf("%.1f%%", successRatePercent(fn.SuccessRate))
		traffic := fmt.Sprintf("%d%%", fn.TrafficPercent)
		fmt.Printf("%s | %s | %s | %s | %s | %s\n",
			fn.Name, orDefault(fn.LatestVersion, "—"), env, last, success, traffic)
	}
}

// filterStatusByEnv returns the subset of functions that have the given
// environment in their Environments list. An empty filter returns the
// input unchanged.
func filterStatusByEnv(fns []StatusFunction, env string) []StatusFunction {
	if env == "" {
		return fns
	}
	out := make([]StatusFunction, 0, len(fns))
	for _, fn := range fns {
		for _, e := range fn.Environments {
			if e == env {
				out = append(out, fn)
				break
			}
		}
	}
	return out
}
