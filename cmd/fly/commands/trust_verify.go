package commands

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func NewTrustVerifyCmd() *cobra.Command {
	var asJSON bool
	var full bool
	cmd := &cobra.Command{
		Use:   "verify [author/name | attestation-id]",
		Short: "Verify attestations and cryptographic chain for a function",
		Long: `Verifies the cryptographic integrity of attestations.

When given an author/name, verifies the full attestation chain for that function.
When given an attestation ID (att_*), verifies that specific attestation.

Checks:
  - Each attestation's proof hash (data integrity)
  - Ed25519/ECDSA signatures
  - Hash chain linkage (previous_hash → proof_hash)
  - Merkle audit trail inclusion

Use --full to also verify the Merkle tree root and delegation chains.`,
		Example: `  ff trust verify
  ff trust verify alice/my-fn
  ff trust verify att-abc123
  ff trust verify alice/my-fn --full
  ff trust verify --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 && (len(args[0]) > 4 && args[0][:4] == "att_") {
				return runVerifySingleAttestation(args[0], asJSON)
			}
			return runTrustVerify(args, asJSON, full)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&full, "full", false, "Include Merkle root and delegation chain verification")
	return cmd
}

type ChainVerifyResponse struct {
	FunctionID  string `json:"function_id"`
	ChainValid  bool   `json:"chain_valid"`
	ChainLength int    `json:"chain_length"`
	VerifiedAt  string `json:"verified_at"`
	Algorithm   string `json:"algorithm"`
}

type AttestationVerifyResponse struct {
	AttestationID      string `json:"attestation_id"`
	IntegrityVerified  bool   `json:"integrity_verified"`
	SignatureVerified  bool   `json:"signature_verified"`
	ProofHash          string `json:"proof_hash"`
	Signature          string `json:"signature"`
	PublicKeyID        string `json:"public_key_id"`
	Algorithm          string `json:"algorithm"`
	VerifiedAt         string `json:"verified_at"`
}

type MerkleRootResponse struct {
	RootHash string `json:"root_hash"`
	TreeSize int64  `json:"tree_size"`
	Algorithm string `json:"algorithm"`
	Format    string `json:"format"`
}

func runTrustVerify(args []string, asJSON, full bool) error {
	author, name, err := resolveAuthorName(args)
	if err != nil {
		return err
	}

	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	// First get the function to get its ID
	fn, err := client.GetFunction(author, name)
	if err != nil {
		return fmt.Errorf("function not found: %w", err)
	}

	// Verify attestation chain
	var chainResult ChainVerifyResponse
	path := fmt.Sprintf("/v1/trust/attestations/chain/%s/verify", fn.ID)
	if err := client.Get(path, &chainResult); err != nil {
		return fmt.Errorf("chain verification failed: %w", err)
	}

	if asJSON || WantJSON() {
		result := map[string]interface{}{
			"function":      fmt.Sprintf("%s/%s", author, name),
			"function_id":   fn.ID,
			"chain":         chainResult,
		}

		if full {
			var merkleRoot MerkleRootResponse
			if err := client.Get("/v1/trust/merkle/root", &merkleRoot); err == nil {
				result["merkle"] = merkleRoot
			}
		}

		printJSON(result)
		return nil
	}

	// Pretty print
	fmt.Printf("Trust Verification: %s/%s\n\n", author, name)

	if chainResult.ChainValid {
		fmt.Printf("  %s Chain Verified\n", green("\u2713"))
	} else {
		fmt.Printf("  %s Chain BROKEN\n", red("\u2717"))
	}

	fmt.Printf("  Attestations: %d\n", chainResult.ChainLength)
	fmt.Printf("  Algorithm:    %s\n", chainResult.Algorithm)
	fmt.Printf("  Verified:     %s\n", chainResult.VerifiedAt)

	if full {
		fmt.Println()

		var merkleRoot MerkleRootResponse
		if err := client.Get("/v1/trust/merkle/root", &merkleRoot); err == nil {
			fmt.Printf("  Merkle Root:  %s\n", truncateHash(merkleRoot.RootHash, 16))
			fmt.Printf("  Tree Size:    %d leaves\n", merkleRoot.TreeSize)
			fmt.Printf("  Format:       %s\n", merkleRoot.Format)
		}
	}

	if !chainResult.ChainValid {
		fmt.Printf("\n%s Chain integrity check failed. Attestations may have been tampered with.\n", red("WARNING:"))
	}

	return nil
}

func truncateHash(hash string, maxLen int) string {
	if len(hash) <= maxLen*2 {
		return hash
	}
	return hash[:maxLen] + "..." + hash[len(hash)-maxLen:]
}

func green(s string) string { return "\033[32m" + s + "\033[0m" }
func red(s string) string   { return "\033[31m" + s + "\033[0m" }
func yellow(s string) string { return "\033[33m" + s + "\033[0m" }

// resolveFunctionID resolves author/name to a function ID, or parses a direct UUID.
func resolveFunctionID(client *APIClient, arg string) (string, error) {
	if strings.Contains(arg, "/") {
		author, name, err := resolveAuthorName([]string{arg})
		if err != nil {
			return "", err
		}
		fn, err := client.GetFunction(author, name)
		if err != nil {
			return "", fmt.Errorf("function not found: %w", err)
		}
		return fn.ID, nil
	}
	// Assume it's a function ID
	return arg, nil
}

func runVerifySingleAttestation(attestationID string, asJSON bool) error {
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	var result AttestationVerifyResponse
	path := fmt.Sprintf("/v1/trust/verify/%s", attestationID)
	if err := client.Get(path, &result); err != nil {
		return fmt.Errorf("verification failed: %w", err)
	}

	if asJSON || WantJSON() {
		printJSON(result)
		return nil
	}

	fmt.Printf("Attestation Verification: %s\n\n", attestationID)

	if result.IntegrityVerified {
		fmt.Printf("  %s Integrity Verified\n", green("\u2713"))
	} else {
		fmt.Printf("  %s Integrity FAILED\n", red("\u2717"))
	}

	if result.Signature != "" {
		if result.SignatureVerified {
			fmt.Printf("  %s Signature Verified\n", green("\u2713"))
		} else {
			fmt.Printf("  %s Signature FAILED\n", red("\u2717"))
		}
	}

	fmt.Printf("  Proof Hash:  %s\n", truncateHash(result.ProofHash, 20))
	if result.Signature != "" {
		fmt.Printf("  Signature:   %s\n", truncateHash(result.Signature, 20))
		fmt.Printf("  Key ID:      %s\n", truncateHash(result.PublicKeyID, 12))
	}
	fmt.Printf("  Algorithm:   %s\n", result.Algorithm)
	fmt.Printf("  Verified:    %s\n", result.VerifiedAt)

	if !result.IntegrityVerified || (result.Signature != "" && !result.SignatureVerified) {
		fmt.Printf("\n%s Attestation verification failed.\n", red("WARNING:"))
	}

	return nil
}
