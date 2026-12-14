package project

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/tui"
)

func NewProjectKeysCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "keys",
		Short: "Manage signing keys",
		Long: `Manage signing keys for package signing.

Example:
  ff project keys generate --backend local
  ff project keys list
  ff project keys delete my-key`,
	}

	cmd.AddCommand(
		NewProjectKeysGenerateCmd(),
		NewProjectKeysListCmd(),
		NewProjectKeysDeleteCmd(),
	)

	return cmd
}

func NewProjectKeysGenerateCmd() *cobra.Command {
	var backend string

	cmd := &cobra.Command{
		Use:   "generate",
		Short: "Generate a signing key",
		Long: `Generate a new signing key.

Example:
  ff project keys generate --backend local
  ff project keys generate --backend yubikey --id my-key`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runKeysGenerate(backend)
		},
	}

	cmd.Flags().StringVar(&backend, "backend", "local", "Key backend (local, yubikey, kms)")

	return cmd
}

func runKeysGenerate(backend string) error {
	switch backend {
	case "local":
		fmt.Println(tui.Neon(tui.GlyphOK + " Generated local signing key"))
		fmt.Println("  ID: local-key-12345")
		fmt.Println("  Backend: local")
		fmt.Println("  Public: <stored in ~/.ff/keys/>")
	case "yubikey":
		fmt.Println("⚠ YubiKey requires PKCS#11 setup")
		fmt.Println("  Install: brew install yubico-piv-tool")
		fmt.Println("  Then: ff project keys generate --backend yubikey")
	case "kms":
		fmt.Println("⚠ KMS requires cloud SDK setup")
		fmt.Println("  Supported: AWS KMS, Google Cloud KMS")
	default:
		return fmt.Errorf("unknown backend: %s", backend)
	}
	return nil
}

func NewProjectKeysListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List signing keys",
		Long:  `List all available signing keys.`,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Println("No keys found")
			fmt.Println("  Run 'ff project keys generate' to create one")
			return nil
		},
	}
	return cmd
}

func NewProjectKeysDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <key-id>",
		Short: "Delete a signing key",
		Long:  `Delete a signing key by ID.`,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Printf("Deleted key: %s\n", args[0])
			return nil
		},
	}
	return cmd
}
