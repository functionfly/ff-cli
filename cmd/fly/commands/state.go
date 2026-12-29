package commands

import (
	"github.com/spf13/cobra"
)

var stateCmd = &cobra.Command{
	Use:     "state",
	Aliases: []string{"kv", "store"},
	Short:   "Manage tenant state containers and values",
	Long: `Manage FunctionFly State Fabric containers and their values.

The platform state API is tenant-scoped, not function-scoped:
  GET    /v1/state                     list state containers
  POST   /v1/state                     create a state container
  GET    /v1/state/{path}              get a container
  PUT    /v1/state/{path}              update a container
  DELETE /v1/state/{path}              delete a container
  GET    /v1/state/{path}/value?key=   get a value
  PUT    /v1/state/{path}/value?key=   set a value (JSON object)
  DELETE /v1/state/{path}/value?key=   delete a value

{path} is the container's full_path (tenant UUID + "/" + name), percent-encoded
by the CLI. You address a container by its name with --state <name> (defaults
to the functionfly.jsonc name when present).

Values are stored as JSON objects. A scalar you pass to "state set" is wrapped
as {"value": <scalar>}; a JSON object is stored as-is.`,
	Example: `  ff state list
  ff state create my-state
  ff state set my-key '{"count": 42}' --state my-state
  ff state set greeting hello --state my-state --expires-in-days 7
  ff state get my-key --state my-state
  ff state get my-key --state my-state --raw
  ff state delete my-key --state my-state
  ff state remove my-state`,
	SilenceUsage: true,
}

func init() {
	stateCmd.AddCommand(newStateListCmd())
	stateCmd.AddCommand(newStateCreateCmd())
	stateCmd.AddCommand(newStateGetCmd())
	stateCmd.AddCommand(newStateSetCmd())
	stateCmd.AddCommand(newStateDeleteCmd())
	stateCmd.AddCommand(newStateRemoveCmd())
}

func StateCmd() *cobra.Command {
	return stateCmd
}
