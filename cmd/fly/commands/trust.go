package commands

import (
	"github.com/spf13/cobra"
)

func NewTrustCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "trust",
		Short: "Manage trust, attestations, and verification",
		Long: `Trust commands for managing function attestations, verifying cryptographic
chains, and setting trust tiers.

Attestations are immutable cryptographic records that prove function properties.
Each attestation is signed (Ed25519/ECDSA), hash-chained, and included in a
Merkle audit trail for tamper-evident verification.

Examples:
  ff trust verify alice/my-fn              Verify attestations for a function
  ff trust attestations alice/my-fn        List attestations for a function
  ff trust set-tier alice/my-fn --tier verified  Set trust tier
  ff trust chain <chain-id>                View delegation chain of custody
  ff trust merkle                          View Merkle tree head
  ff trust public-key                      Get attestation signing public key`,
	}

	cmd.AddCommand(
		NewTrustVerifyCmd(),
		NewTrustAttestationsCmd(),
		NewTrustSetTierCmd(),
		NewTrustChainCmd(),
		NewTrustMerkleCmd(),
		NewTrustPublicKeyCmd(),
		NewTrustRevokeCmd(),
	)

	return cmd
}
