package commands

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func NewTrustAttestationsCmd() *cobra.Command {
	var asJSON bool
	var attType string
	var status string
	var includeRevoked bool
	cmd := &cobra.Command{
		Use:   "attestations [author/name]",
		Short: "List attestations for a function",
		Long:  `Lists all cryptographic attestations for a function, with optional type and status filters.`,
		Example: `  ff trust attestations
  ff trust attestations alice/my-fn
  ff trust attestations alice/my-fn --type verification
  ff trust attestations alice/my-fn --type delegation
  ff trust attestations alice/my-fn --include-revoked
  ff trust attestations --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTrustAttestations(args, attType, status, includeRevoked, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVar(&attType, "type", "", "Filter by type: verification, security_scan, code_review, execution, compliance, signature, delegation")
	cmd.Flags().StringVar(&status, "status", "", "Filter by status: valid, revoked, expired")
	cmd.Flags().BoolVar(&includeRevoked, "include-revoked", false, "Include revoked attestations")
	return cmd
}

type AttestationEntry struct {
	AttestationID     string  `json:"attestation_id"`
	Type              string  `json:"type"`
	Status            string  `json:"status"`
	Title             string  `json:"title"`
	AttesterName      string  `json:"attester_name"`
	ProofHash         string  `json:"proof_hash"`
	Signature         string  `json:"signature"`
	CodeHash          string  `json:"code_hash"`
	InputHash         string  `json:"input_hash"`
	OutputHash        string  `json:"output_hash"`
	DelegationChainID string  `json:"delegation_chain_id"`
	DelegationDepth   int     `json:"delegation_depth"`
	DelegatorAgentID  string  `json:"delegator_agent_id"`
	IsValid           bool    `json:"is_valid"`
	SignatureValid    bool    `json:"signature_valid"`
	AttestedAt        string  `json:"attested_at"`
}

type AttestationListResponse struct {
	Attestations []AttestationEntry `json:"attestations"`
	TotalCount   int                `json:"total_count"`
	Page         int                `json:"page"`
	PageSize     int                `json:"page_size"`
}

func runTrustAttestations(args []string, attType, status string, includeRevoked, asJSON bool) error {
	author, name, err := resolveAuthorName(args)
	if err != nil {
		return err
	}

	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	fn, err := client.GetApp(author + "/" + name)
	if err != nil {
		return fmt.Errorf("function not found: %w", err)
	}

	path := fmt.Sprintf("/v1/trust/attestations?function_id=%s&page_size=50", fn.ID)
	if attType != "" {
		path += "&type=" + attType
	}
	if status != "" {
		path += "&status=" + status
	}
	if includeRevoked {
		path += "&include_revoked=true"
	}

	var result AttestationListResponse
	if err := client.Get(path, &result); err != nil {
		return fmt.Errorf("failed to list attestations: %w", err)
	}

	if asJSON || WantJSON() {
		printJSON(result)
		return nil
	}

	fmt.Printf("Attestations for %s/%s (%d total)\n\n", author, name, result.TotalCount)

	if len(result.Attestations) == 0 {
		fmt.Println("  No attestations found.")
		return nil
	}

	// Table header
	fmt.Printf("  %-14s %-12s %-8s %-30s %-16s\n", "ID", "TYPE", "STATUS", "TITLE", "ATTESTED")
	fmt.Printf("  %s\n", strings.Repeat("-", 82))

	for _, att := range result.Attestations {
		statusIcon := green("\u2713")
		if att.Status == "revoked" {
			statusIcon = red("\u2717")
		} else if att.Status == "expired" {
			statusIcon = yellow("!")
		}

		sigIcon := "  "
		if att.Signature != "" {
			if att.SignatureValid {
				sigIcon = green("\u2713 ")
			} else {
				sigIcon = red("\u2717 ")
			}
		}

		chainIcon := ""
		if att.DelegationChainID != "" {
			chainIcon = fmt.Sprintf(" [chain:%s depth:%d]", truncateHash(att.DelegationChainID, 6), att.DelegationDepth)
		}

		title := att.Title
		if len(title) > 28 {
			title = title[:25] + "..."
		}

		fmt.Printf("  %-14s %-12s %s%-6s %s%-30s %s%s\n",
			truncateHash(att.AttestationID, 12),
			att.Type,
			statusIcon,
			att.Status,
			sigIcon,
			title+chainIcon,
			att.AttestedAt[:10],
			"",
		)

		// Show per-step hashes if present
		hashes := []string{}
		if att.CodeHash != "" {
			hashes = append(hashes, fmt.Sprintf("code:%s", truncateHash(att.CodeHash, 6)))
		}
		if att.InputHash != "" {
			hashes = append(hashes, fmt.Sprintf("input:%s", truncateHash(att.InputHash, 6)))
		}
		if att.OutputHash != "" {
			hashes = append(hashes, fmt.Sprintf("output:%s", truncateHash(att.OutputHash, 6)))
		}
		if len(hashes) > 0 {
			fmt.Printf("               %s\n", strings.Join(hashes, "  "))
		}
	}

	return nil
}
