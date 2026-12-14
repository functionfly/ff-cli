package commands

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"
)

// TrustRevokeRequest is the JSON body sent to POST /v1/trust/revoke.
// Field names and the required reason/severity enumerations mirror the
// backend contract (internal/storage/trustapi/revocation_models.go:
//
//	RevocationCreateRequest).
type TrustRevokeRequest struct {
	FunctionID     string   `json:"function_id"`
	Reason         string   `json:"reason"`
	ReasonDetails  string   `json:"reason_details,omitempty"`
	Severity       string   `json:"severity"`
	RevocationType string   `json:"revocation_type,omitempty"`
	EvidenceURLs   []string `json:"evidence_urls,omitempty"`
}

// TrustRevokeResponse is the JSON body returned from the revoke endpoint.
type TrustRevokeResponse struct {
	ID               string `json:"id"`
	RevocationID     string `json:"revocation_id"`
	FunctionID       string `json:"function_id"`
	FunctionAuthor   string `json:"function_author"`
	FunctionName     string `json:"function_name"`
	Reason           string `json:"reason"`
	Severity         string `json:"severity"`
	Status           string `json:"status"`
	RevocationType   string `json:"revocation_type"`
	RevokedAt        string `json:"revoked_at"`
	RevokedByType    string `json:"revoked_by_type"`
}

// revokeReasonCodes is the closed set the backend validates `reason` against
// (binding:"oneof=security malware abuse policy_violation reported deprecated other").
var revokeReasonCodes = map[string]bool{
	"security": true, "malware": true, "abuse": true,
	"policy_violation": true, "reported": true, "deprecated": true, "other": true,
}

// revokeSeverities is the closed set the backend validates `severity` against.
var revokeSeverities = map[string]bool{
	"low": true, "medium": true, "high": true, "critical": true,
}

// NewTrustRevokeCmd creates `ff trust revoke [author/name]`.
func NewTrustRevokeCmd() *cobra.Command {
	var reason string
	var severity string
	var details string
	var yes bool
	cmd := &cobra.Command{
		Use:   "revoke [author/name]",
		Short: "Revoke the trust tier for a function",
		Long: `Revoke trust for a function. This records a trust revocation against the
function's attestation chain and restores the tier recorded at revocation time
when the revocation is lifted or expires.

--reason must be one of the backend's closed enum:
  security | malware | abuse | policy_violation | reported | deprecated | other

--severity defaults to "high". The current tier is read from
GET /v1/trust/score/{function_id} and reported in the output.

Examples:
  ff trust revoke alice/my-fn --reason security --yes
  ff trust revoke alice/my-fn --reason policy_violation --details "DMCA takedown #42" --yes
  ff trust revoke --reason deprecated --severity low --yes`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTrustRevoke(args, reason, "", severity, details, yes)
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "Reason code: security|malware|abuse|policy_violation|reported|deprecated|other (required)")
	cmd.Flags().StringVar(&severity, "severity", "high", "Severity: low|medium|high|critical")
	cmd.Flags().StringVar(&details, "details", "", "Longer explanation (max 2000 chars)")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip the confirmation prompt")
	_ = cmd.MarkFlagRequired("reason")
	return cmd
}

// trustRevokePath returns the API path used by runTrustRevoke. Revocation is a
// trust-namespace resource, not a function-namespace one: the backend mounts it
// at POST /v1/trust/revoke and keys on `function_id` in the body (see
// internal/api/routes_trustapi.go -> revokeRouter).
func trustRevokePath(functionID string) string {
	return "/v1/trust/revoke"
}

// resolveRevokePathFromArgs returns the path used by the cobra caller.
// author/name are resolved to a function UUID via client.GetApp before the
// call, so the path itself is constant.
func resolveRevokePathFromArgs(author, name string) string {
	return "/v1/trust/revoke"
}

func runTrustRevoke(args []string, reason, tier, severity, details string, yes bool) error {
	if reason == "" {
		return fmt.Errorf("--reason is required when revoking trust")
	}
	if !revokeReasonCodes[reason] {
		return fmt.Errorf("invalid --reason %q; must be one of: security, malware, abuse, policy_violation, reported, deprecated, other",
			reason)
	}
	if severity == "" {
		severity = "high"
	}
	if !revokeSeverities[severity] {
		return fmt.Errorf("invalid --severity %q; must be one of: low, medium, high, critical", severity)
	}
	if len(details) > 2000 {
		return fmt.Errorf("--details must be at most 2000 characters (got %d)", len(details))
	}

	author, name, err := resolveAuthorName(args)
	if err != nil {
		return err
	}

	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	// Revocation keys on the function UUID, not author/name — resolve it first.
	fn, err := client.GetFunction(author, name)
	if err != nil {
		return fmt.Errorf("function not found: %w", err)
	}

	// Read the current tier so the output is informative. The revoke endpoint
	// restores `original_trust_tier` on lift/expiry, so this is advisory only.
	var current struct {
		Tier string `json:"tier"`
	}
	_ = client.Get(fmt.Sprintf("/v1/trust/score/%s", fn.ID), &current)
	previousTier := current.Tier

	if !yes && !NoInputMode {
		question := fmt.Sprintf("Revoke trust for %s/%s (severity %s)?\n  Reason: %s",
			author, name, severity, reason)
		if !PromptConfirm(question, false) {
			fmt.Println("aborted.")
			return nil
		}
	}

	req := TrustRevokeRequest{
		FunctionID:    fn.ID,
		Reason:        reason,
		ReasonDetails: details,
		Severity:      severity,
	}
	var resp TrustRevokeResponse
	if err := client.Post(trustRevokePath(fn.ID), req, &resp); err != nil {
		return fmt.Errorf("revoke failed: %w", err)
	}

	revokedAt := resp.RevokedAt
	if revokedAt == "" {
		revokedAt = time.Now().UTC().Format(time.RFC3339)
	}

	if WantJSON() {
		printJSON(map[string]any{
			"function":       fmt.Sprintf("%s/%s", author, name),
			"function_id":    fn.ID,
			"revocation_id":  resp.RevocationID,
			"previous_tier":  previousTier,
			"reason":         reason,
			"severity":       severity,
			"status":         resp.Status,
			"revoked_at":     revokedAt,
		})
		return nil
	}

	fmt.Printf("Trust Revoked: %s/%s\n\n", author, name)
	if previousTier != "" {
		fmt.Printf("  Previous:  %s\n", tierDisplay(previousTier))
	}
	fmt.Printf("  Reason:    %s\n", reason)
	if details != "" {
		fmt.Printf("  Details:   %s\n", details)
	}
	fmt.Printf("  Severity:  %s\n", severity)
	if resp.RevocationID != "" {
		fmt.Printf("  Revocation: %s\n", resp.RevocationID)
	}
	fmt.Printf("  Revoked:   %s\n", revokedAt)
	return nil
}
