package commands

import (
	"github.com/spf13/cobra"
)

func NewFCICmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "fci",
		Short:   "Manage capability implants",
		Aliases: []string{"implant"},
		Long: `Manage FunctionFly Capability Implants (FCI).

Capability implants extend the platform with new actions, integrations, and
intents. Use ff fci to scaffold, build, test, sign, and publish implants.

Examples:
  ff fci init my-crm            # Scaffold a new implant
  ff fci import openapi spec.yaml
  ff fci build                  # Compile TypeScript → dist/<slug>.fci
  ff fci test                   # Run tests in tests/
  ff fci sign                   # Sign the built artifact
  ff fci publish                # Upload signed artifact to /api/capabilities
  ff fci generate               # AI-generate an implant from a description
  ff fci validate               # Validate implant.yaml
  ff fci doctor                 # Diagnose installed implants
  ff fci status                 # List installed implants`,
		SilenceUsage: true,
	}
	cmd.AddCommand(
		NewFCIInitCmd(),
		NewFCIImportCmd(),
		NewFCIBuildCmd(),
		NewFCITestCmd(),
		NewFCISignCmd(),
		NewFCIPublishCmd(),
		NewFCIGenerateCmd(),
		NewFCIValidateCmd(),
		NewFCIDoctorCmd(),
		NewFCIStatusCmd(),
		NewFCIRemoveCmd(),
		NewFCIUpdateCmd(),
		NewImplantListCmd(),
		NewImplantDiffCmd(),
	)
	return cmd
}
