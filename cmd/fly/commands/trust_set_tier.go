package commands

import (
	"fmt"

	"github.com/spf13/cobra"
)

func NewTrustSetTierCmd() *cobra.Command {
	var tier string
	var reason string
	var agent string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "set-tier [author/name]",
		Short: "Show the derived trust tier for a function or agent",
		Long: `Show the derived trust tier for a function or agent.

Trust tiers are DERIVED from execution history by the platform — they are not
client-writable. This command reports the tier, score and component breakdown
from GET /v1/trust/score/{function_id}, and explains how a tier is reached.

Tiers:
  untrusted       No trust history yet
  trusted         Basic operational trust
  verified        Identity and quality verified
  highly_trusted  Full verification with code review

To raise a tier: publish verified versions, keep error rates and latency low,
or request a verification via the dashboard/trust partner API.`,
		Example: `  ff trust set-tier alice/my-fn --tier verified
  ff trust set-tier --agent my-agent --tier verified
  ff trust set-tier alice/my-fn --tier highly_trusted --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTrustSetTier(args, tier, reason, agent, asJSON)
		},
	}
	cmd.Flags().StringVar(&tier, "tier", "", "Expected tier (validated for typos): untrusted, trusted, verified, highly_trusted")
	cmd.Flags().StringVar(&reason, "reason", "", "Context note explaining why this tier is being inspected")
	cmd.Flags().StringVar(&agent, "agent", "", "Agent name to inspect")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	_ = cmd.MarkFlagRequired("tier")
	return cmd
}

// SetTierRequest / SetTierResponse are retained for wire-shape documentation
// of the trust score payload. There is NO backend endpoint that writes a
// function's trust tier: tiers are derived from execution history by
// GET /v1/trust/score/{function_id} (HandleGetTrustScore computes it on demand
// when no history exists). `ff trust set-tier` therefore reads and explains the
// derived tier instead of POSTing to a route that would 404.
type SetTierRequest struct {
	Tier   string `json:"tier"`
	Reason string `json:"reason,omitempty"`
}

// TrustScoreResponse mirrors trustapi.TrustScoreResponse.
type TrustScoreResponse struct {
	FunctionID        string  `json:"function_id"`
	TrustScore        float64 `json:"trust_score"`
	TrustTier         string  `json:"trust_tier"`
	IsVerified        bool    `json:"is_verified"`
	VerificationLevel string  `json:"verification_level,omitempty"`
	LastUpdated       string  `json:"last_updated,omitempty"`
	Components        struct {
		Reliability  float64 `json:"reliability"`
		Latency      float64 `json:"latency"`
		ErrorRate    float64 `json:"error_rate"`
		UserRating   float64 `json:"user_rating"`
		Verification float64 `json:"verification"`
	} `json:"components"`
	Metrics struct {
		TotalCalls   int     `json:"total_calls"`
		SuccessRate  float64 `json:"success_rate"`
		P50LatencyMs int     `json:"p50_latency_ms"`
		P95LatencyMs int     `json:"p95_latency_ms"`
		P99LatencyMs int     `json:"p99_latency_ms"`
		ErrorRate    float64 `json:"error_rate"`
		TimeoutRate  float64 `json:"timeout_rate"`
	} `json:"metrics"`
	Diversity struct {
		Consumers int `json:"consumers"`
		Tenants   int `json:"tenants"`
		Users     int `json:"users"`
	} `json:"diversity"`
	WindowStart string `json:"window_start,omitempty"`
	WindowEnd   string `json:"window_end,omitempty"`
}

// SetTierResponse is kept as an alias so existing callers/tests keep compiling.
type SetTierResponse = TrustScoreResponse

func runTrustSetTier(args []string, tier, reason, agent string, asJSON bool) error {
	// Validate tier so `ff trust set-tier --tier <bogus>` still fails fast.
	validTiers := map[string]bool{
		"untrusted":      true,
		"trusted":        true,
		"verified":       true,
		"highly_trusted": true,
	}
	if !validTiers[tier] {
		return fmt.Errorf("invalid tier %q; must be one of: untrusted, trusted, verified, highly_trusted", tier)
	}

	author, name := "", ""
	var err error

	if agent != "" {
		name = agent
	} else {
		author, name, err = resolveAuthorName(args)
		if err != nil {
			return err
		}
	}

	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	var functionID string
	if agent != "" {
		functionID = agent
	} else {
		fn, err := client.GetFunction(author, name)
		if err != nil {
			return fmt.Errorf("function not found: %w", err)
		}
		functionID = fn.ID
	}

	// Trust tiers are DERIVED from execution history, not written by clients.
	path := fmt.Sprintf("/v1/trust/score/%s", functionID)
	var result TrustScoreResponse
	if err := client.Get(path, &result); err != nil {
		return fmt.Errorf("failed to read trust score: %w", err)
	}

	if asJSON || WantJSON() {
		printJSON(result)
		return nil
	}

	displayName := name
	if agent != "" {
		displayName = agent
	} else if author != "" {
		displayName = author + "/" + name
	}

	fmt.Printf("Trust Tier: %s\n\n", displayName)
	fmt.Printf("  Current tier:   %s\n", tierDisplay(result.TrustTier))
	fmt.Printf("  Score:         %.1f\n", result.TrustScore)
	fmt.Printf("  Verified:      %v\n", result.IsVerified)
	if result.VerificationLevel != "" {
		fmt.Printf("  Level:         %s\n", result.VerificationLevel)
	}
	if reason != "" {
		fmt.Printf("\n  Note: %q is recorded as context only. Trust tiers are computed\n"+
			"  from execution history and cannot be set directly; publish\n"+
			"  verified versions or request verification instead.\n", reason)
	}
	if result.LastUpdated != "" {
		fmt.Printf("  Updated:   %s\n", result.LastUpdated)
	}

	return nil
}

func tierDisplay(tier string) string {
	switch tier {
	case "highly_trusted":
		return green("highly_trusted")
	case "verified":
		return green("verified")
	case "trusted":
		return yellow("trusted")
	case "untrusted":
		return red("untrusted")
	default:
		return tier
	}
}
