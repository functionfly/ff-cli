package commands

import (
	"fmt"

	"github.com/spf13/cobra"
)

func NewTrustMerkleCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "merkle",
		Short: "View the Merkle audit trail tree head",
		Long: `Displays the current Merkle tree head — the signed root hash of the
append-only attestation log. This provides tamper-evident proof that
no attestations have been altered.`,
		Example: `  ff trust merkle
  ff trust merkle --json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTrustMerkle(asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

type MerkleTreeHeadResponse struct {
	TreeSize    int64  `json:"tree_size"`
	RootHash    string `json:"root_hash"`
	Timestamp   string `json:"timestamp"`
	Signature   string `json:"signature"`
	PublicKeyID string `json:"public_key_id"`
}

func runTrustMerkle(asJSON bool) error {
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	var head MerkleTreeHeadResponse
	if err := client.Get("/v1/trust/merkle/head", &head); err != nil {
		return fmt.Errorf("failed to get Merkle tree head: %w", err)
	}

	if asJSON || WantJSON() {
		printJSON(head)
		return nil
	}

	fmt.Println("Merkle Audit Trail")
	fmt.Println()
	fmt.Printf("  Root Hash:    %s\n", truncateHash(head.RootHash, 20))
	fmt.Printf("  Tree Size:    %d leaves\n", head.TreeSize)
	fmt.Printf("  Timestamp:    %s\n", head.Timestamp)

	if head.Signature != "" {
		fmt.Printf("  Signed:       %s\n", green("\u2713"))
		fmt.Printf("  Key ID:       %s\n", truncateHash(head.PublicKeyID, 12))
	} else {
		fmt.Printf("  Signed:       %s\n", red("\u2717"))
	}

	return nil
}

func NewTrustPublicKeyCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "public-key",
		Short: "Get the attestation signing public key",
		Long: `Returns the public key used to sign attestations. Use this to verify
attestation signatures externally.`,
		Example: `  ff trust public-key
  ff trust public-key --json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTrustPublicKey(asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

type PublicKeyResponse struct {
	PublicKey   string `json:"public_key"`
	KeyID       string `json:"key_id"`
	Algorithm   string `json:"algorithm"`
	KeyEncoding string `json:"key_encoding"`
}

func runTrustPublicKey(asJSON bool) error {
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	var pk PublicKeyResponse
	if err := client.Get("/v1/trust/attestations/public-key", &pk); err != nil {
		return fmt.Errorf("failed to get public key: %w", err)
	}

	if asJSON || WantJSON() {
		printJSON(pk)
		return nil
	}

	fmt.Println("Attestation Signing Key")
	fmt.Println()
	fmt.Printf("  Algorithm:    %s\n", pk.Algorithm)
	fmt.Printf("  Key ID:       %s\n", pk.KeyID)
	fmt.Printf("  Encoding:     %s\n", pk.KeyEncoding)
	fmt.Printf("  Public Key:   %s\n", truncateHash(pk.PublicKey, 24))

	return nil
}
