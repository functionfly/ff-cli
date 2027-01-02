package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/securitymanifest"
)

func NewSecSignCmd() *cobra.Command {
	var signingKeyPath string
	var outputPath string
	var build bool

	cmd := &cobra.Command{
		Use:   "sign <source.ffsec>",
		Short: "Sign a security manifest",
		Long: `Sign a .ffsec YAML manifest and optionally compile to .ffbin.

Signs the manifest using Ed25519 and updates the signing fields
in the manifest (fingerprint, algorithm, key_id, timestamps).

With --build flag, also compiles to signed .ffbin.

Examples:
  ff sec sign security.ffsec --key private.pem
  ff sec sign security.ffsec --key private.pem --output signed.ffsec
  ff sec sign security.ffsec --key private.pem --build --output signed.ffbin`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sourcePath := args[0]

			// Load the signing key
			privKey, err := securitymanifest.LoadPrivateKeyFromPEM(signingKeyPath)
			if err != nil {
				return fmt.Errorf("failed to load signing key: %w", err)
			}

			// Parse the manifest
			manifest, err := securitymanifest.ParseFromFile(sourcePath)
			if err != nil {
				return fmt.Errorf("failed to parse manifest: %w", err)
			}

			// Sign the manifest (updates identity with fingerprint, algorithm, timestamps)
			if err := securitymanifest.SignManifest(manifest, privKey); err != nil {
				return fmt.Errorf("failed to sign manifest: %w", err)
			}

			// Determine output path
			if outputPath == "" {
				outputPath = sourcePath
			}

			// Write the signed manifest
			if err := securitymanifest.WriteYAML(outputPath, manifest); err != nil {
				return fmt.Errorf("failed to write signed manifest: %w", err)
			}

			fmt.Printf("Signed %s -> %s\n", sourcePath, outputPath)
			fmt.Printf("  Algorithm:   %s\n", manifest.Identity.Signing.Algorithm)
			fmt.Printf("  Key ID:      %s\n", manifest.Identity.Signing.KeyID)
			fmt.Printf("  Fingerprint: %s\n", manifest.Identity.Signing.Fingerprint)
			fmt.Printf("  Signed At:   %s\n", manifest.Identity.Signing.CreatedAt)

			// Optionally build .ffbin
			if build {
				binPath := outputPath[:len(outputPath)-len(".ffsec")] + ".ffbin"

				binary, err := securitymanifest.ManifestToBinary(manifest)
				if err != nil {
					return fmt.Errorf("failed to convert to binary: %w", err)
				}

				if err := securitymanifest.SignBinary(binary, privKey); err != nil {
					return fmt.Errorf("failed to sign binary: %w", err)
				}

				if err := securitymanifest.WriteBinary(binPath, binary); err != nil {
					return fmt.Errorf("failed to write binary: %w", err)
				}

				fmt.Printf("\nBuilt signed .ffbin: %s\n", binPath)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&signingKeyPath, "key", "", "Private key for signing (PEM format, required)")
	cmd.Flags().StringVarP(&outputPath, "output", "O", "", "Output path (default: overwrite source)")
	cmd.Flags().BoolVar(&build, "build", false, "Also build signed .ffbin")

	_ = cmd.MarkFlagRequired("key")

	return cmd
}
