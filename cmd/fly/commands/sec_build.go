package commands

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/securitymanifest"
)

func NewSecBuildCmd() *cobra.Command {
	var outputPath string
	var signingKeyPath string

	cmd := &cobra.Command{
		Use:   "build <source.ffsec>",
		Short: "Build .ffsec to .ffbin",
		Long: `Compile a human-readable .ffsec YAML manifest into a signed .ffbin binary.

The .ffbin format is optimized for fast verification by clients.
It contains CBOR-encoded header and payload with an Ed25519 signature.

Examples:
  ff sec build security.ffsec
  ff sec build security.ffsec --output security.ffbin
  ff sec build security.ffsec --key private.pem --output signed.ffbin`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sourcePath := args[0]

			// Parse the source manifest
			manifest, err := securitymanifest.ParseFromFile(sourcePath)
			if err != nil {
				return fmt.Errorf("failed to parse manifest: %w", err)
			}

			// Determine output path
			if outputPath == "" {
				outputPath = stripExt(sourcePath) + securitymanifest.FFBinExtension
			}

			// Convert to binary
			binary, err := securitymanifest.ManifestToBinary(manifest)
			if err != nil {
				return fmt.Errorf("failed to convert to binary: %w", err)
			}

			// Sign if key provided
			if signingKeyPath != "" {
				privKey, err := securitymanifest.LoadPrivateKeyFromPEM(signingKeyPath)
				if err != nil {
					return fmt.Errorf("failed to load signing key: %w", err)
				}

				if err := securitymanifest.SignBinary(binary, privKey); err != nil {
					return fmt.Errorf("failed to sign binary: %w", err)
				}
			}

			// Write the binary
			if err := securitymanifest.WriteBinary(outputPath, binary); err != nil {
				return fmt.Errorf("failed to write binary: %w", err)
			}

			fmt.Printf("Built %s -> %s\n", sourcePath, outputPath)

			if signingKeyPath != "" && binary.Signature != [64]byte{} {
				fmt.Println("Signed with Ed25519")
			}

			return nil
		},
	}

	cmd.Flags().StringVarP(&outputPath, "output", "O", "", "Output path for .ffbin (default: <source>.ffbin)")
	cmd.Flags().StringVar(&signingKeyPath, "key", "", "Private key for signing (PEM format)")

	return cmd
}

func stripExt(path string) string {
	if ext := filepath.Ext(path); ext != "" {
		return path[:len(path)-len(ext)]
	}
	return path
}
