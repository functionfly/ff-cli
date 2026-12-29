package commands

import (
	"github.com/spf13/cobra"
)

func NewAgentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "agent",
		Short:   "Manage Cloud Agents",
		Aliases: []string{"agt"},
		Long: `Manage FunctionFly Cloud Agents.

Cloud Agents are agt://-addressable autonomous agents that sleep until
woken by events. Each agent is packaged as a .ffpkg (zip of agent.fn +
manifests + knowledge + memory snapshots), deployed to the orchestrator,
and exposed over HTTP/webhooks/schedules/NATS.

Examples:
  ff agent init my-agent          # Scaffold a new agent project
  ff agent validate               # Validate agent.fn
  ff agent build                  # Produce my-agent.ffpkg
  ff agent deploy                 # Upload + deploy to orchestrator
  ff agent logs agt://u/@me/my-agent
  ff agent publish                # Push to marketplace
  ff agent install support        # Install from marketplace`,
		SilenceUsage: true,
	}
	cmd.AddCommand(
		NewAgentInitCmd(),
		NewAgentValidateCmd(),
		NewAgentBuildCmd(),
		NewAgentDeployCmd(),
		NewAgentLogsCmd(),
		NewAgentStatusCmd(),
		NewAgentListCmd(),
		NewAgentMessageCmd(),
		NewAgentInvokeCmd(),
		NewAgentPublishCmd(),
		NewAgentInstallCmd(),
		NewAgentUninstallCmd(),
		NewAgentRollbackCmd(),
		NewAgentMetricsCmd(),
	)
	return cmd
}
