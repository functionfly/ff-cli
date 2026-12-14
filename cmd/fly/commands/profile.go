package commands

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/tui"
)

// NewProfileCmd creates `ff profile` and its subcommands.
func NewProfileCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "profile",
		Short: "Manage FunctionFly auth profiles (multi-tenant)",
		Long: `Manage multiple FunctionFly auth profiles. Each profile bundles an
API URL, namespace, and access token so you can switch between, e.g., prod
and a customer's tenant without re-logging-in.

  ff profile create staging --api-url https://api.staging.functionfly.com --token ff_xxx
  ff profile list
  ff profile show staging
  ff use staging          # marks 'staging' as active for subsequent commands
  ff --profile prod deploy --env production
  ff profile rm staging`,
		Example: "  ff profile list\n  ff profile create prod --api-url https://api.functionfly.com --token ff_xxx\n  ff use prod",
	}
	cmd.AddCommand(
		newProfileListCmd(),
		newProfileShowCmd(),
		newProfileCreateCmd(),
		newProfileRmCmd(),
	)
	return cmd
}

// ── profile list ─────────────────────────────────────────────────────────────

func newProfileListCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List all configured profiles",
		Example: "  ff profile list\n  ff profile ls --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProfileList(asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runProfileList(asJSON bool) error {
	names, profiles, current, err := ListProfiles()
	if err != nil {
		return err
	}
	sort.Strings(names)
	if asJSON {
		out := struct {
			Current  string                  `json:"current"`
			Profiles map[string]ProfileEntry `json:"profiles"`
		}{
			Current:  current,
			Profiles: map[string]ProfileEntry{},
		}
		for k, v := range profiles {
			v.Token = redactToken(v.Token)
			out.Profiles[k] = v
		}
		printJSON(out)
		return nil
	}
	if len(names) == 0 {
		fmt.Println(tui.Dim("no profiles configured"))
		fmt.Println(tui.Dim("  → ff profile create <name> --api-url <url> --token <token>"))
		return nil
	}
	fmt.Printf("%-20s %-8s %s\n", tui.Dim("NAME"), tui.Dim("ACTIVE"), tui.Dim("API URL"))
	for _, n := range names {
		active := ""
		if n == current {
			active = "*"
		}
		fmt.Printf("%-20s %-8s %s\n", tui.Neon(n), tui.Text(active), tui.Text(profiles[n].APIURL))
	}
	return nil
}

// ── profile show ─────────────────────────────────────────────────────────────

func newProfileShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "show [name]",
		Short:   "Show details for a profile (defaults to the active one)",
		Args:    cobra.MaximumNArgs(1),
		Example: "  ff profile show staging\n  ff profile show           # shows active profile",
		RunE: func(cmd *cobra.Command, args []string) error {
			name := ""
			if len(args) > 0 {
				name = args[0]
			}
			return runProfileShow(name)
		},
	}
	return cmd
}

func runProfileShow(name string) error {
	if name == "" {
		name = CurrentProfileName()
	}
	if name == "" {
		return fmt.Errorf("no profile specified and no active profile set\n   → Use: ff profile show <name> or ff use <name>")
	}
	entry, err := GetProfile(name)
	if err != nil {
		return err
	}
	if entry == nil {
		return fmt.Errorf("profile %q does not exist", name)
	}
	fmt.Println(tui.Neon(name))
	fmt.Println("  " + tui.Dim("api_url   ") + tui.Text(entry.APIURL))
	fmt.Println("  " + tui.Dim("namespace ") + tui.Text(orDefault(entry.Namespace, "fx://"+entry.Username+"/*")))
	fmt.Println("  " + tui.Dim("username  ") + tui.Text(orDefault(entry.Username, "<unknown>")))
	fmt.Println("  " + tui.Dim("token     ") + tui.Text(redactToken(entry.Token)))
	return nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func redactToken(t string) string {
	if t == "" {
		return "<unset>"
	}
	if len(t) <= 8 {
		return "***"
	}
	return t[:4] + "…" + t[len(t)-4:]
}

// ── profile create ───────────────────────────────────────────────────────────

func newProfileCreateCmd() *cobra.Command {
	var apiURL, token, namespace, username string
	cmd := &cobra.Command{
		Use:     "create <name>",
		Short:   "Create or update a profile",
		Example: "  ff profile create prod --api-url https://api.functionfly.com --token ff_xxx",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProfileCreate(args[0], ProfileEntry{
				APIURL:    apiURL,
				Token:     token,
				Namespace: namespace,
				Username:  username,
			})
		},
	}
	cmd.Flags().StringVar(&apiURL, "api-url", "", "API base URL (e.g. https://api.functionfly.com)")
	cmd.Flags().StringVar(&token, "token", "", "Access token (or set FF_TOKEN)")
	cmd.Flags().StringVar(&namespace, "namespace", "", "Default namespace for this profile (e.g. fx://alice/*)")
	cmd.Flags().StringVar(&username, "username", "", "Username hint (used to build the namespace)")
	return cmd
}

func runProfileCreate(name string, entry ProfileEntry) error {
	if entry.APIURL == "" {
		return fmt.Errorf("--api-url is required")
	}
	if entry.Token == "" {
		entry.Token = strings.TrimSpace(os.Getenv("FF_TOKEN"))
	}
	if entry.Token == "" {
		return fmt.Errorf("--token is required (or set FF_TOKEN)")
	}
	if err := SetProfile(name, entry); err != nil {
		return err
	}
	fmt.Println(tui.Neon("✓") + " saved profile " + tui.Text(name))
	return nil
}

// ── profile rm ───────────────────────────────────────────────────────────────

func newProfileRmCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "rm <name>",
		Aliases: []string{"remove", "delete"},
		Short:   "Remove a profile",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProfileRm(args[0])
		},
	}
	return cmd
}

func runProfileRm(name string) error {
	if err := RemoveProfile(name); err != nil {
		return err
	}
	fmt.Println(tui.Neon("✓") + " removed profile " + tui.Text(name))
	return nil
}

// ── ff use <profile> ─────────────────────────────────────────────────────────

// NewUseCmd implements `ff use <profile>` as a top-level alias for
// `ff profile use <name>`.
func NewUseCmd() *cobra.Command {
	var printOnly bool
	cmd := &cobra.Command{
		Use:   "use <profile>",
		Short: "Switch the active profile",
		Long: `Mark <profile> as the active one. Subsequent ff commands will use its
API URL + token until you switch again or unset the active profile.`,
		Example: "  ff use prod\n  ff use --print",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if printOnly {
				active := CurrentProfileName()
				if active == "" {
					fmt.Println(tui.Dim("(no active profile)"))
					return nil
				}
				fmt.Println(tui.Text(active))
				return nil
			}
			return runUse(args[0])
		},
	}
	cmd.Flags().BoolVar(&printOnly, "print", false, "Print the active profile without changing it")
	return cmd
}

func runUse(name string) error {
	if err := SetCurrentProfile(name); err != nil {
		return err
	}
	ApplyProfileToCredentials()
	fmt.Println(tui.Neon("✓") + " active profile is now " + tui.Text(name))
	return nil
}
