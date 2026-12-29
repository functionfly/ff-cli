package commands

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func NewTrustChainCmd() *cobra.Command {
	var asJSON bool
	var verify bool
	cmd := &cobra.Command{
		Use:   "chain [chain-id]",
		Short: "View a delegation chain of custody",
		Long: `Displays the full chain of custody for a delegation sequence.
Each entry shows which agent delegated to which function, at what trust level.

A delegation chain is created when Agent A calls ctx.delegate() to invoke Agent B,
which may in turn delegate to Agent C, forming a verifiable audit trail.`,
		Example: `  ff trust chain chain_abc123def456
  ff trust chain chain_abc123def456 --verify
  ff trust chain --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTrustChain(args[0], verify, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVarP(&verify, "verify", "V", false, "Verify chain cryptographic integrity")
	return cmd
}

type DelegationChainEntry struct {
	AttestationID       string  `json:"attestation_id"`
	Depth               int     `json:"depth"`
	FunctionID          string  `json:"function_id"`
	FunctionName        string  `json:"function_name"`
	FunctionAuthor      string  `json:"function_author"`
	DelegatorFunctionID string  `json:"delegator_function_id"`
	DelegatorAgentID    string  `json:"delegator_agent_id"`
	DelegatorTrustScore float64 `json:"delegator_trust_score"`
	DelegationInputHash string  `json:"delegation_input_hash"`
	ProofHash           string  `json:"proof_hash"`
	Signature           string  `json:"signature"`
	ParentAttestationID string  `json:"parent_attestation_id"`
	AttestedAt          string  `json:"attested_at"`
	IntegrityVerified   bool    `json:"integrity_verified"`
}

type DelegationChainResponse struct {
	ChainID      string                 `json:"chain_id"`
	ChainValid   bool                   `json:"chain_valid"`
	ChainLength  int                    `json:"chain_length"`
	Attestations []DelegationChainEntry `json:"attestations"`
}

type ChainVerifyResponse2 struct {
	ChainID      string `json:"chain_id"`
	ChainValid   bool   `json:"chain_valid"`
	ChainLength  int    `json:"chain_length"`
	SigningKeyID string `json:"signing_key_id"`
	Algorithm    string `json:"algorithm"`
	VerifiedAt   string `json:"verified_at"`
}

func runTrustChain(chainID string, doVerify, asJSON bool) error {
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	var chain DelegationChainResponse
	path := fmt.Sprintf("/v1/trust/delegation/chain/%s", chainID)
	if err := client.Get(path, &chain); err != nil {
		return fmt.Errorf("failed to get delegation chain: %w", err)
	}

	if asJSON || WantJSON() {
		result := map[string]interface{}{
			"chain": chain,
		}
		if doVerify {
			var verifyResult ChainVerifyResponse2
			verifyPath := fmt.Sprintf("/v1/trust/delegation/chain/%s/verify", chainID)
			if err := client.Get(verifyPath, &verifyResult); err == nil {
				result["verification"] = verifyResult
			}
		}
		printJSON(result)
		return nil
	}

	// Pretty print
	fmt.Printf("Delegation Chain: %s\n\n", chainID)

	if chain.ChainValid {
		fmt.Printf("  %s Chain Valid (%d attestations)\n", green("\u2713"), chain.ChainLength)
	} else {
		fmt.Printf("  %s Chain BROKEN (%d attestations)\n", red("\u2717"), chain.ChainLength)
	}

	if doVerify {
		var verifyResult ChainVerifyResponse2
		verifyPath := fmt.Sprintf("/v1/trust/delegation/chain/%s/verify", chainID)
		if err := client.Get(verifyPath, &verifyResult); err == nil {
			fmt.Printf("  Signing Key: %s\n", truncateHash(verifyResult.SigningKeyID, 12))
			fmt.Printf("  Algorithm:   %s\n", verifyResult.Algorithm)
			fmt.Printf("  Verified:    %s\n", verifyResult.VerifiedAt)
		}
	}

	fmt.Println()
	fmt.Printf("  %-4s %-14s %-20s %-20s %-8s %s\n", "DEP", "ATTESTATION", "DELEGATOR", "TARGET", "TRUST", "TIME")
	fmt.Printf("  %s\n", strings.Repeat("-", 90))

	for _, entry := range chain.Attestations {
		integrityIcon := green("\u2713")
		if !entry.IntegrityVerified {
			integrityIcon = red("\u2717")
		}

		delegator := entry.DelegatorAgentID
		if delegator == "" {
			delegator = truncateHash(entry.DelegatorFunctionID, 10)
		}
		if delegator == "" {
			delegator = "(origin)"
		}

		target := entry.FunctionName
		if target == "" {
			target = truncateHash(entry.FunctionID, 10)
		}
		if entry.FunctionAuthor != "" {
			target = entry.FunctionAuthor + "/" + target
		}

		fmt.Printf("  %s %-2d %-14s %-20s %-20s %-8.1f %s\n",
			integrityIcon,
			entry.Depth,
			truncateHash(entry.AttestationID, 12),
			truncateString(delegator, 18),
			truncateString(target, 18),
			entry.DelegatorTrustScore,
			entry.AttestedAt[:10],
		)
	}

	return nil
}

func truncateString(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 2 {
		return s[:maxLen]
	}
	return s[:maxLen-2] + ".."
}
