package commands

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/tui"
)

// DiffResult is the structured output of `ff diff <a@v1> <a@v2>`.
type DiffResult struct {
	Function  string               `json:"function"`
	From      string               `json:"from"`
	To        string               `json:"to"`
	Manifest  map[string]fieldDiff `json:"manifest,omitempty"`
	Env       envDiffBlock         `json:"env,omitempty"`
	CodeSize  codeSizeDiff         `json:"code_size,omitempty"`
	RegionCov regionDiff           `json:"regions,omitempty"`
}

// fieldDiff captures a single manifest field change between two versions.
type fieldDiff struct {
	From   interface{} `json:"from"`
	To     interface{} `json:"to"`
	Status string      `json:"status"` // "added" | "removed" | "changed" | "unchanged"
}

// envDiffBlock captures added/removed/changed env vars between two versions.
type envDiffBlock struct {
	Added   map[string]string `json:"added"`
	Removed map[string]string `json:"removed"`
	Changed map[string]change `json:"changed"`
}

type change struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type codeSizeDiff struct {
	FromBytes int `json:"from_bytes"`
	ToBytes   int `json:"to_bytes"`
	Delta     int `json:"delta"`
}

type regionDiff struct {
	From []string `json:"from"`
	To   []string `json:"to"`
	Both []string `json:"both"`
	Only []string `json:"only_in_to"`
}

// ── Commands ─────────────────────────────────────────────────────────────────

// NewDiffCmd creates `ff diff` and its `env` subcommand.
//
// Cobra treats the first token after `ff diff` as a subcommand name when
// `Use:` declares one. Since we accept free-form "author/name@version"
// refs as the first two positionals, we can't declare them in `Use:`. The
// function-diff is implemented as the default `RunE` on the parent; `env`
// is the only subcommand.
func NewDiffCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "diff <author/name@v1> <author/name@v2>",
		Short: "Compare function versions or environments",
		Long: `Diff two function versions side-by-side (manifest fields, env vars,
code size, region coverage) or two environments' env-var sets.

  ff diff <author/name@v1> <author/name@v2>
  ff diff env <envA> <envB>           # current function's env vars across envs`,
		Example: "  ff diff alice/hello@1.0.0 alice/hello@1.1.0\n  ff diff env staging production",
		Args:    cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Defer to the env subcommand when present; otherwise treat the
			// two positionals as fn refs.
			if len(args) == 0 {
				return cmd.Help()
			}
			if args[0] == "env" {
				// The env subcommand handles its own args.
				return cmd.Help()
			}
			if len(args) != 2 {
				return fmt.Errorf("expected two function refs (e.g. alice/hello@1.0.0 alice/hello@1.1.0), got %d", len(args))
			}
			return runDiffFn(args[0], args[1], asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.AddCommand(newDiffEnvCmd())
	return cmd
}

func newDiffEnvCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:     "env <envA> <envB>",
		Short:   "Diff the current function's env vars across two environments",
		Example: "  ff diff env staging production",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDiffEnv(args[0], args[1], asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ── Implementations ──────────────────────────────────────────────────────────

func runDiffFn(argA, argB string, asJSON bool) error {
	aAuthor, aName, aVer, err := splitFnRef(argA)
	if err != nil {
		return err
	}
	bAuthor, bName, bVer, err := splitFnRef(argB)
	if err != nil {
		return err
	}
	if aAuthor != bAuthor || aName != bName {
		return fmt.Errorf("both refs must reference the same function (got %s and %s)", argA, argB)
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	va, err := fetchVersion(client, aAuthor, aName, aVer)
	if err != nil {
		return fmt.Errorf("could not fetch %s: %w", argA, err)
	}
	vb, err := fetchVersion(client, bAuthor, bName, bVer)
	if err != nil {
		return fmt.Errorf("could not fetch %s: %w", argB, err)
	}
	diff := buildFnDiff(aAuthor+"/"+aName, aVer, bVer, va, vb)
	if asJSON || WantJSON() {
		printJSON(diff)
		return nil
	}
	printFnDiff(diff)
	return nil
}

func runDiffEnv(envA, envB string, asJSON bool) error {
	creds, err := requireAuth()
	if err != nil {
		return err
	}
	manifest, err := LoadManifest("")
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	envAValues, err := fetchEnvForEnv(client, creds.User.Username, manifest.Name, envA)
	if err != nil {
		return fmt.Errorf("could not fetch env %q: %w", envA, err)
	}
	envBValues, err := fetchEnvForEnv(client, creds.User.Username, manifest.Name, envB)
	if err != nil {
		return fmt.Errorf("could not fetch env %q: %w", envB, err)
	}
	diff := buildEnvDiff(envAValues, envBValues)
	if asJSON || WantJSON() {
		printJSON(diff)
		return nil
	}
	printEnvDiff(envA, envB, envAValues, envBValues, diff)
	return nil
}

// ── Helpers ──────────────────────────────────────────────────────────────────

// fetchVersion pulls GET /v1/registry/functions/{author}/{name}/versions/{v}
// (with a fallback to /v1/registry/{author}/{name}/versions/{v}).
type versionInfo struct {
	Manifest map[string]interface{} `json:"manifest,omitempty"`
	Env      map[string]string      `json:"env,omitempty"`
	CodeSize int                    `json:"code_size,omitempty"`
	Regions  []string               `json:"deployed_regions,omitempty"`
}

// fetchVersion fetches one version of a function.
//
// The by-version route is keyed on the function UUID
// (/v1/functions/{functionId}/versions/{version}); there is no
// author/name/versions/{version} route. The previous implementation listed the
// same author/name path twice as "candidates", so both attempts 404'd and the
// error the user saw bore no relation to the real problem.
func fetchVersion(client *APIClient, author, name, version string) (*versionInfo, error) {
	functionID, err := client.GetFunctionID(author, name)
	if err != nil {
		return nil, fmt.Errorf("could not resolve %s/%s: %w", author, name, err)
	}

	path := fmt.Sprintf("/v1/functions/%s/versions/%s", url.PathEscape(functionID), url.PathEscape(version))
	var v versionInfo
	if err := client.Get(path, &v); err != nil {
		return nil, fmt.Errorf("could not fetch %s/%s@%s: %w", author, name, version, err)
	}
	return &v, nil
}

func fetchEnvForEnv(client *APIClient, author, name, env string) (map[string]string, error) {
	path := fmt.Sprintf("/v1/functions/%s/%s/env?env=%s", author, name, url.QueryEscape(env))
	var out map[string]string
	if err := client.Get(path, &out); err == nil {
		return out, nil
	}
	// Fallback: try unparameterised endpoint.
	fb := fmt.Sprintf("/v1/functions/%s/%s/env", author, name)
	if err := client.Get(fb, &out); err == nil {
		return out, nil
	}
	return nil, fmt.Errorf("env %q not available", env)
}

// splitFnRef parses "author/name@version".
func splitFnRef(ref string) (author, name, ver string, err error) {
	at := strings.LastIndex(ref, "@")
	slash := strings.Index(ref, "/")
	if slash <= 0 || at <= slash || at == len(ref)-1 {
		return "", "", "", fmt.Errorf("invalid ref %q — expected author/name@version", ref)
	}
	return ref[:slash], ref[slash+1 : at], ref[at+1:], nil
}

func buildFnDiff(fn, fromVer, toVer string, a, b *versionInfo) *DiffResult {
	out := &DiffResult{
		Function: fn,
		From:     fromVer,
		To:       toVer,
		Manifest: map[string]fieldDiff{},
		Env:      buildEnvDiff(envValues(a), envValues(b)),
		CodeSize: codeSizeDiff{
			FromBytes: a.CodeSize,
			ToBytes:   b.CodeSize,
			Delta:     b.CodeSize - a.CodeSize,
		},
		RegionCov: buildRegionDiff(a.Regions, b.Regions),
	}
	// Union of keys.
	keys := map[string]bool{}
	for k := range a.Manifest {
		keys[k] = true
	}
	for k := range b.Manifest {
		keys[k] = true
	}
	for k := range keys {
		va, oka := a.Manifest[k]
		vb, okb := b.Manifest[k]
		fd := fieldDiff{From: va, To: vb}
		switch {
		case !oka && okb:
			fd.Status = "added"
		case oka && !okb:
			fd.Status = "removed"
		case oka && okb && !sameJSONValue(va, vb):
			fd.Status = "changed"
		default:
			fd.Status = "unchanged"
		}
		out.Manifest[k] = fd
	}
	return out
}

func envValues(v *versionInfo) map[string]string {
	if v == nil {
		return map[string]string{}
	}
	if v.Env == nil {
		return map[string]string{}
	}
	return v.Env
}

func buildEnvDiff(a, b map[string]string) envDiffBlock {
	out := envDiffBlock{
		Added:   map[string]string{},
		Removed: map[string]string{},
		Changed: map[string]change{},
	}
	for k, v := range a {
		if vb, ok := b[k]; !ok {
			out.Removed[k] = v
		} else if vb != v {
			out.Changed[k] = change{From: v, To: vb}
		}
	}
	for k, v := range b {
		if _, ok := a[k]; !ok {
			out.Added[k] = v
		}
	}
	return out
}

func buildRegionDiff(a, b []string) regionDiff {
	aset, bset := map[string]bool{}, map[string]bool{}
	for _, r := range a {
		aset[r] = true
	}
	for _, r := range b {
		bset[r] = true
	}
	both := []string{}
	only := []string{}
	for r := range bset {
		if aset[r] {
			both = append(both, r)
		} else {
			only = append(only, r)
		}
	}
	sort.Strings(both)
	sort.Strings(only)
	return regionDiff{From: a, To: b, Both: both, Only: only}
}

// sameJSONValue is a tolerant equality check for manifest field values
// (which may be string, bool, int, float, etc.).
func sameJSONValue(a, b interface{}) bool {
	return fmt.Sprintf("%v", a) == fmt.Sprintf("%v", b)
}

// ── Renderers ────────────────────────────────────────────────────────────────

func printFnDiff(d *DiffResult) {
	fmt.Printf("📊 %s   %s  →  %s\n\n", tui.Neon(d.Function), tui.Dim(d.From), tui.Neon(d.To))

	if len(d.Manifest) > 0 {
		fmt.Println(tui.Dim("─── manifest fields ───"))
		keys := make([]string, 0, len(d.Manifest))
		for k := range d.Manifest {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fd := d.Manifest[k]
			line := formatFieldDiff(k, fd)
			switch fd.Status {
			case "added":
				fmt.Println(tui.Colorize("green", line))
			case "removed":
				fmt.Println(tui.Colorize("red", line))
			case "changed":
				fmt.Println(tui.Colorize("amber", line))
			default:
				fmt.Println(tui.Dim(line))
			}
		}
		fmt.Println()
	}

	printEnvBlock("env vars", d.Env)
	printCodeSize(d.CodeSize)
	printRegionDiff(d.RegionCov)
}

func formatFieldDiff(name string, fd fieldDiff) string {
	switch fd.Status {
	case "added":
		return fmt.Sprintf("+ %s: %v", name, fd.To)
	case "removed":
		return fmt.Sprintf("- %s: %v", name, fd.From)
	case "changed":
		return fmt.Sprintf("~ %s: %v → %v", name, fd.From, fd.To)
	default:
		return fmt.Sprintf("  %s: %v", name, fd.To)
	}
}

func printEnvBlock(label string, e envDiffBlock) {
	if len(e.Added) == 0 && len(e.Removed) == 0 && len(e.Changed) == 0 {
		return
	}
	fmt.Println(tui.Dim("─── " + label + " ───"))
	for k, v := range e.Added {
		fmt.Println(tui.Colorize("green", fmt.Sprintf("+ %s = %s", k, v)))
	}
	for k, v := range e.Removed {
		fmt.Println(tui.Colorize("red", fmt.Sprintf("- %s = %s", k, v)))
	}
	for k, v := range e.Changed {
		fmt.Println(tui.Colorize("amber", fmt.Sprintf("~ %s: %s → %s", k, v.From, v.To)))
	}
	fmt.Println()
}

func printCodeSize(c codeSizeDiff) {
	if c.FromBytes == 0 && c.ToBytes == 0 {
		return
	}
	sign := "+"
	if c.Delta < 0 {
		sign = ""
	}
	line := fmt.Sprintf("code size: %d → %d bytes (%s%d)", c.FromBytes, c.ToBytes, sign, c.Delta)
	if c.Delta > 0 {
		fmt.Println(tui.Colorize("amber", line))
	} else if c.Delta < 0 {
		fmt.Println(tui.Colorize("green", line))
	} else {
		fmt.Println(tui.Dim(line))
	}
	fmt.Println()
}

func printRegionDiff(r regionDiff) {
	if len(r.From) == 0 && len(r.To) == 0 {
		return
	}
	fmt.Println(tui.Dim("─── regions ───"))
	if len(r.Both) > 0 {
		fmt.Println("  shared:    " + strings.Join(r.Both, ", "))
	}
	if len(r.Only) > 0 {
		fmt.Println(tui.Colorize("green", "  only in "+strings.Join(r.Only, ", ")))
	}
}

func printEnvDiff(envA, envB string, a, b map[string]string, d envDiffBlock) {
	fmt.Printf("🌐 env diff: %s  ↔  %s\n\n", tui.Neon(envA), tui.Neon(envB))
	printEnvBlock("env vars", d)
}
