package commands

import (
	"github.com/spf13/cobra"
)

func NewSecCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sec",
		Short: "Security manifest commands",
		Long: `Security manifest commands for managing .ffsec and .ffbin files.

A layered security manifest system for FunctionFly artifacts:
  .ffsec  - Human-readable YAML security manifest
  .ffbin  - Compiled signed security binary
  .ffpolicy - Organizational security policy rules

Examples:
  ff sec build security.ffsec              Build .ffsec to .ffbin
  ff sec verify security.ffbin --key key.pem  Verify signature on .ffbin
  ff sec inspect security.ffbin            Inspect .ffbin metadata
  ff sec sign security.ffsec --key key.pem  Sign a security manifest
  ff sec policy evaluate security.ffbin --policy policy.ffpolicy  Evaluate against policy`,
	}

	cmd.AddCommand(
		NewSecBuildCmd(),
		NewSecVerifyCmd(),
		NewSecInspectCmd(),
		NewSecSignCmd(),
		NewSecPolicyCmd(),
		NewSecGenerateKeyCmd(),
	)

	return cmd
}
