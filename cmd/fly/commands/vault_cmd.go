package commands

import (
	"github.com/spf13/cobra"
)

func newVaultSecretsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "vault",
		Short:   "Vault BYOK secrets management",
		Long:    "Manage Vault BYOK (Bring Your Own Key) secrets, AI provider connections, and runtime injection",
		Example: "  ff secrets vault list\n  ff secrets vault ai-connections\n  ff secrets vault providers",
	}
	cmd.AddCommand(
		newVaultListCmd(),
		newVaultAICmd(),
		newVaultProvidersCmd(),
	)
	return cmd
}
