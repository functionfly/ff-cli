package commands

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// AliasEntry stores a user-defined shorthand for a long ff command.
// The `Command` field is the literal argv ff would have run, e.g.
// "deploy --env production --message 'ship it'".
type AliasEntry struct {
	Command   string `yaml:"command"    json:"command"`
	CreatedAt string `yaml:"created_at,omitempty" json:"created_at,omitempty"`
}

// AliasesFile is the on-disk shape of ~/.ff/aliases.yaml.
type AliasesFile struct {
	Version string                `yaml:"version" json:"version"`
	Aliases map[string]AliasEntry `yaml:"aliases" json:"aliases"`
}

var (
	aliasesMu       sync.Mutex
	aliasesCache    AliasesFile
	aliasesPathFn   = defaultAliasesPath
	aliasesLoaded   bool
)

func defaultAliasesPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".ff", "aliases.yaml"), nil
}

// AliasesPath returns the on-disk path to aliases.yaml. Exposed for
// diagnostics / tests.
func AliasesPath() (string, error) {
	return aliasesPathFn()
}

// loadAliases reads ~/.ff/aliases.yaml, populating the package cache.
func loadAliases() (*AliasesFile, error) {
	aliasesMu.Lock()
	defer aliasesMu.Unlock()
	path, err := AliasesPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			aliasesCache = AliasesFile{
				Version: "1.0.0",
				Aliases: map[string]AliasEntry{},
			}
			aliasesLoaded = true
			return &aliasesCache, nil
		}
		return nil, fmt.Errorf("could not read aliases: %w", err)
	}
	af := AliasesFile{Aliases: map[string]AliasEntry{}}
	if err := yaml.Unmarshal(data, &af); err != nil {
		return nil, fmt.Errorf("invalid aliases.yaml: %w", err)
	}
	if af.Aliases == nil {
		af.Aliases = map[string]AliasEntry{}
	}
	aliasesCache = af
	aliasesLoaded = true
	return &aliasesCache, nil
}

// ClearAliasesCache resets the cache so tests can mutate the file behind the
// package's back and re-read.
func ClearAliasesCache() {
	aliasesMu.Lock()
	defer aliasesMu.Unlock()
	aliasesLoaded = false
	aliasesCache = AliasesFile{}
}

func saveAliases(af *AliasesFile) error {
	path, err := AliasesPath()
	if err != nil {
		return err
	}
	if af.Aliases == nil {
		af.Aliases = map[string]AliasEntry{}
	}
	data, err := yaml.Marshal(af)
	if err != nil {
		return fmt.Errorf("could not serialize aliases: %w", err)
	}
	return writeFileAtomic(path, data, 0o600)
}

// SetAlias stores a new (or overwrites an existing) alias.
func SetAlias(name string, command string) error {
	name = strings.TrimSpace(name)
	command = strings.TrimSpace(command)
	if name == "" {
		return errors.New("alias name cannot be empty")
	}
	if command == "" {
		return errors.New("alias command cannot be empty")
	}
	af, err := loadAliases()
	if err != nil {
		return err
	}
	aliasesMu.Lock()
	defer aliasesMu.Unlock()
	af.Aliases[name] = AliasEntry{Command: command}
	return saveAliases(af)
}

// UnsetAlias removes an alias by name. Returns nil even if the alias didn't
// exist (matches `unset`'s idempotent semantics).
func UnsetAlias(name string) error {
	af, err := loadAliases()
	if err != nil {
		return err
	}
	aliasesMu.Lock()
	defer aliasesMu.Unlock()
	delete(af.Aliases, name)
	return saveAliases(af)
}

// GetAlias returns the AliasEntry for name, or (nil, nil) if missing.
func GetAlias(name string) (*AliasEntry, error) {
	af, err := loadAliases()
	if err != nil {
		return nil, err
	}
	aliasesMu.Lock()
	defer aliasesMu.Unlock()
	e, ok := af.Aliases[name]
	if !ok {
		return nil, nil
	}
	cp := e
	return &cp, nil
}

// ListAliases returns all aliases in stable (sorted-by-name) order.
func ListAliases() ([]string, map[string]AliasEntry, error) {
	af, err := loadAliases()
	if err != nil {
		return nil, nil, err
	}
	aliasesMu.Lock()
	defer aliasesMu.Unlock()
	names := make([]string, 0, len(af.Aliases))
	cp := map[string]AliasEntry{}
	for k, v := range af.Aliases {
		names = append(names, k)
		cp[k] = v
	}
	return names, cp, nil
}

// ── ff alias command ─────────────────────────────────────────────────────────

// NewAliasCmd creates the `ff alias` command tree.
func NewAliasCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "alias",
		Short: "Manage user-defined command aliases",
		Long: `Define, list, run, and remove short aliases for long ff commands.

  ff alias set deploy-prod "deploy --env production"
  ff alias list
  ff alias run deploy-prod
  ff alias unset deploy-prod

Aliases are merged into the TUI quick-launch palette (category: alias).`,
		Example: "  ff alias set shipit 'deploy --env production --message \"ship it\"'\n  ff alias run shipit",
	}
	cmd.AddCommand(
		newAliasSetCmd(),
		newAliasListCmd(),
		newAliasRunCmd(),
		newAliasUnsetCmd(),
	)
	return cmd
}

func newAliasSetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "set <name> <command...>",
		Short:   "Define a new alias",
		Args:    cobra.MinimumNArgs(2),
		Example: "  ff alias set shipit 'deploy --env production'",
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			command := strings.Join(args[1:], " ")
			if err := SetAlias(name, command); err != nil {
				return err
			}
			fmt.Printf("✓ alias %q → %s\n", name, command)
			return nil
		},
	}
	return cmd
}

func newAliasListCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List all aliases",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAliasList(asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runAliasList(asJSON bool) error {
	names, aliases, err := ListAliases()
	if err != nil {
		return err
	}
	if len(names) == 0 {
		fmt.Println("no aliases defined")
		return nil
	}
	if asJSON {
		out := struct {
			Aliases map[string]AliasEntry `json:"aliases"`
		}{Aliases: map[string]AliasEntry{}}
		for k, v := range aliases {
			out.Aliases[k] = v
		}
		printJSON(out)
		return nil
	}
	// Stable order: sort by name.
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if names[j] < names[i] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	fmt.Printf("%-20s %s\n", "NAME", "COMMAND")
	for _, n := range names {
		fmt.Printf("%-20s ff %s\n", n, aliases[n].Command)
	}
	return nil
}

func newAliasUnsetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "unset <name>",
		Aliases: []string{"rm", "delete"},
		Short:   "Remove an alias",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := UnsetAlias(args[0]); err != nil {
				return err
			}
			fmt.Printf("✓ removed alias %q\n", args[0])
			return nil
		},
	}
	return cmd
}

func newAliasRunCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "run <name>",
		Short:   "Execute the command stored under <name>",
		Example: "  ff alias run shipit",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			entry, err := GetAlias(args[0])
			if err != nil {
				return err
			}
			if entry == nil {
				return fmt.Errorf("alias %q does not exist", args[0])
			}
			return execAlias(args[0], entry.Command)
		},
	}
	return cmd
}

// execAlias runs the aliased command via os/exec. It splits the stored
// command on whitespace (respecting quoted spans) and exec's ff with the
// resulting argv. Returns the child's exit code via the error.
func execAlias(name, command string) error {
	argv, err := splitShell(command)
	if err != nil {
		return fmt.Errorf("alias %q: could not parse command: %w", name, err)
	}
	if len(argv) == 0 {
		return fmt.Errorf("alias %q: empty command", name)
	}
	// Use os.Executable() rather than hard-coding "ff" so this works when
	// the CLI was built and run from an arbitrary path (e.g. `go build -o
	// /tmp/ff && /tmp/ff alias run shipit`).
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("could not resolve own executable: %w", err)
	}
	cmd := exec.Command(self, argv...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			os.Exit(ee.ExitCode())
		}
		return fmt.Errorf("alias %q: %w", name, err)
	}
	return nil
}

// splitShell is a tiny shlex-style splitter: splits on whitespace while
// honouring single/double quotes. It deliberately does not implement
// backslash escapes — alias authors should keep things simple.
func splitShell(s string) ([]string, error) {
	var argv []string
	var cur []rune
	inSingle, inDouble := false, false
	flush := func() {
		if len(cur) > 0 {
			argv = append(argv, string(cur))
			cur = cur[:0]
		}
	}
	for _, r := range s {
		switch {
		case r == '\'' && !inDouble:
			inSingle = !inSingle
		case r == '"' && !inSingle:
			inDouble = !inDouble
		case (r == ' ' || r == '\t' || r == '\n') && !inSingle && !inDouble:
			flush()
		default:
			cur = append(cur, r)
		}
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("unbalanced quotes")
	}
	flush()
	return argv, nil
}

// Load returns every alias merged with the given command palette. Each
// alias becomes a commandEntry with Category "alias" so the TUI groups them
// separately. The TUI's loadDashboardData calls this on every refresh.
func (af *AliasesFile) Load(base []commandEntry) ([]commandEntry, error) {
	_, aliases, err := ListAliases()
	if err != nil {
		return base, err
	}
	out := make([]commandEntry, 0, len(base)+len(aliases))
	out = append(out, base...)
	for _, entry := range aliases {
		out = append(out, commandEntry{
			Cmd:      "ff " + entry.Command,
			Desc:     "alias → " + entry.Command,
			Category: "alias",
		})
	}
	return out, nil
}
