package commands

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/securitymanifest"
)

func NewSecGenerateKeyCmd() *cobra.Command {
	var outputPath string

	cmd := &cobra.Command{
		Use:   "generate-key",
		Short: "Generate Ed25519 signing keypair",
		Long: `Generate a new Ed25519 keypair for signing security manifests.

Outputs two files:
  <output>.pem   - Private key (keep secret!)
  <output>.pub   - Public key (for verification)

Examples:
  ff sec generate-key --output signing-key
  ff sec generate-key --output /path/to/keys/signing-key`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if outputPath == "" {
				return fmt.Errorf("output path required (--output)")
			}

			privKeyPath := outputPath + ".pem"
			pubKeyPath := outputPath + ".pub"

			fmt.Println("Generating Ed25519 keypair...")

			privKey, pubKey, err := securitymanifest.GenerateKey()
			if err != nil {
				return fmt.Errorf("failed to generate key: %w", err)
			}

			if err := securitymanifest.SavePrivateKeyToPEM(privKeyPath, privKey); err != nil {
				return fmt.Errorf("failed to save private key: %w", err)
			}

			if err := securitymanifest.SavePublicKeyToPEM(pubKeyPath, pubKey); err != nil {
				return fmt.Errorf("failed to save public key: %w", err)
			}

			fmt.Printf("\nPrivate key: %s\n", privKeyPath)
			fmt.Printf("Public key:  %s\n", pubKeyPath)

			// Compute fingerprint for reference
			fingerprint := securitymanifest.ComputeArtifactHash(pubKey)
			if len(fingerprint) > 16 {
				fingerprint = fingerprint[:16]
			}
			fmt.Printf("\nPublic key fingerprint (SHA256): %s...\n", fingerprint)

			divider := strings.Repeat("=", 60)
			fmt.Println("\n" + divider)
			fmt.Println("SECURITY WARNING: Keep your private key secret!")
			fmt.Println(divider)
			fmt.Println("Anyone with the private key can:")
			fmt.Println("  - Sign security manifests on your behalf")
			fmt.Println("  - Impersonate your organization's artifacts")
			fmt.Println()
			fmt.Println("Store your private key securely and never commit it to")
			fmt.Println("version control or share it with untrusted parties.")
			fmt.Println(divider)

			return nil
		},
	}

	cmd.Flags().StringVarP(&outputPath, "output", "O", "", "Output base path (will create <path>.pem and <path>.pub)")
	_ = cmd.MarkFlagRequired("output")

	return cmd
}
