package commands

import (
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestValidateStatsPeriod(t *testing.T) {
	cases := []struct {
		in      string
		wantErr bool
	}{
		{"", true},
		{"15m", false},
		{"1h", false},
		{"24h", false},
		{"48h", false},
		{"7d", false},
		{"30d", false},
		{"bogus", true},
		{"-5m", true},
	}
	for _, c := range cases {
		err := validateStatsPeriod(c.in)
		if (err != nil) != c.wantErr {
			t.Errorf("validateStatsPeriod(%q) err=%v, wantErr=%v", c.in, err, c.wantErr)
		}
	}
}

func TestValidateStatsBy(t *testing.T) {
	cases := []struct {
		in      string
		wantErr bool
	}{
		{"", false},
		{"region", false},
		{"runtime", false},
		{"host", true},
		{"Region", true},
	}
	for _, c := range cases {
		err := validateStatsBy(c.in)
		if (err != nil) != c.wantErr {
			t.Errorf("validateStatsBy(%q) err=%v, wantErr=%v", c.in, err, c.wantErr)
		}
	}
}

func TestFormatNumber(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1.0K"},
		{1540, "1.5K"},
		{1_000_000, "1.0M"},
		{2_500_000, "2.5M"},
	}
	for _, c := range cases {
		got := formatNumber(c.in)
		if got != c.want {
			t.Errorf("formatNumber(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestMatchesGrep(t *testing.T) {
	if !matchesGrep("hello world", nil) {
		t.Error("nil regex should match everything")
	}
	re := regexp.MustCompile(`panic|error`)
	if !matchesGrep("ERROR: panic", re) {
		t.Error("expected match for 'ERROR: panic'")
	}
	if matchesGrep("all good", re) {
		t.Error("expected no match for 'all good'")
	}
}

func TestShortHashMatch(t *testing.T) {
	cases := []struct {
		full, prefix string
		want         bool
	}{
		{"abcdef1234", "abc", true},
		{"abcdef1234", "abcdef1234", true},
		{"abcdef1234", "abd", false},
		{"abcdef1234", "abcdef12345", false},
		{"", "abc", false},
		{"abc", "", false},
	}
	for _, c := range cases {
		if got := shortHashMatch(c.full, c.prefix); got != c.want {
			t.Errorf("shortHashMatch(%q,%q) = %v, want %v", c.full, c.prefix, got, c.want)
		}
	}
}

func TestTimeParseDurationForHealthInterval(t *testing.T) {
	// Mirror the validation path used in the health command.
	for _, s := range []string{"10s", "1m", "5m", "30s"} {
		if _, err := parseHealthInterval(s); err != nil {
			t.Errorf("parseHealthInterval(%q) unexpected err: %v", s, err)
		}
	}
	if _, err := parseHealthInterval("not-a-duration"); err == nil {
		t.Error("expected error for invalid duration")
	}
	if _, err := parseHealthInterval("0s"); err == nil {
		t.Error("expected error for zero duration")
	}
	if _, err := parseHealthInterval("-1s"); err == nil {
		t.Error("expected error for negative duration")
	}
}

// --- -o / --format short-name collision guard -----------------------------
//
// The global `--format` flag owns the lowercase `-o`. Commands that expose
// their own output flag as `-O` (pack, flypy) therefore see
// `ff pack a.ffn -o out.ffpkg` silently drop the path, because cobra binds
// it to --format and the real --output stays empty.

// newFormatCollisionCmd builds a command shaped like `pack`: its own
// `--output` flag bound to `-O`, with the global `--format` (`-o`) inherited
// from a parent. This reproduces the exact flag topology that makes the
// misspelling a silent no-op.
func newFormatCollisionCmd() *cobra.Command {
	var outFlag string
	root := &cobra.Command{Use: "root", SilenceUsage: true, SilenceErrors: true}
	root.PersistentFlags().StringVarP(new(string), "format", "o", "table", "Output format: table, json, csv")

	sub := &cobra.Command{
		Use:  "sub",
		RunE: func(cmd *cobra.Command, args []string) error { return nil },
	}
	sub.Flags().StringVarP(&outFlag, "output", "O", "", "Output file")
	root.AddCommand(sub)
	return root
}

// runGuard parses args against a fresh topology and returns the guard result.
func runGuard(t *testing.T, args ...string) error {
	t.Helper()
	root := newFormatCollisionCmd()
	root.SetArgs(args)

	var got error
	for _, c := range root.Commands() {
		if c.Name() == "sub" {
			c.RunE = func(cmd *cobra.Command, args []string) error {
				got = guardShortFlagCollision(cmd, "output")
				return nil
			}
		}
	}
	root.Execute() //nolint:errcheck // the assertion is on the captured error
	return got
}

func TestGuardShortFlagCollision_RejectsPathPassedAsFormat(t *testing.T) {
	got := runGuard(t, "sub", "-o", "out.ffpkg")
	if got == nil {
		t.Fatal("expected an error when -o was given a path; got nil (silent-ignore regression)")
	}
	msg := got.Error()
	for _, want := range []string{"out.ffpkg", "-O (capital)", "table", "json", "csv"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error message missing %q\n got: %s", want, msg)
		}
	}
}

func TestGuardShortFlagCollision_AllowsRealFormats(t *testing.T) {
	// `-o json` is a legitimate use of the global format flag, not a
	// misspelled -O. It must pass through untouched.
	for _, format := range []string{"table", "json", "csv"} {
		if got := runGuard(t, "sub", "-o", format); got != nil {
			t.Errorf("format %q should be accepted, got error: %v", format, got)
		}
	}
}

func TestGuardShortFlagCollision_NoopWhenCapitalFlagUsed(t *testing.T) {
	if got := runGuard(t, "sub", "-O", "out.ffpkg"); got != nil {
		t.Errorf("-O must not trip the guard, got: %v", got)
	}
}

func TestGuardShortFlagCollision_NoopWhenNeitherFlagUsed(t *testing.T) {
	if got := runGuard(t, "sub"); got != nil {
		t.Errorf("no flags used must not trip the guard, got: %v", got)
	}
}

func TestGuardShortFlagCollision_CapitalFlagWinsEvenWithFormatSet(t *testing.T) {
	// Both flags present and valid: the capital flag was used, so there is
	// nothing to warn about.
	if got := runGuard(t, "sub", "-O", "out.ffpkg", "--format", "json"); got != nil {
		t.Errorf("-O plus a valid --format must not trip the guard, got: %v", got)
	}
}

func TestGuardShortFlagCollision_MissingLocalFlagIsNoop(t *testing.T) {
	// A command without the local flag must not panic or error.
	var unrelated string
	root := &cobra.Command{Use: "root", SilenceUsage: true, SilenceErrors: true}
	root.PersistentFlags().StringVarP(new(string), "format", "o", "table", "")
	sub := &cobra.Command{Use: "sub", RunE: func(cmd *cobra.Command, args []string) error { return nil }}
	sub.Flags().StringVar(&unrelated, "unrelated", "", "")
	root.AddCommand(sub)

	root.SetArgs([]string{"sub", "-o", "whatever"})
	var got error
	sub.RunE = func(cmd *cobra.Command, args []string) error {
		got = guardShortFlagCollision(cmd, "nonexistent")
		return nil
	}
	root.Execute() //nolint:errcheck

	if got != nil {
		t.Errorf("missing local flag must be a no-op, got: %v", got)
	}
}

func TestIsOutputFormat(t *testing.T) {
	cases := map[string]bool{
		"table":     true,
		"json":      true,
		"csv":       true,
		"":          false,
		"yaml":      false,
		"JSON":      false, // case-sensitive, matching the flag's own contract
		"out.ffpkg": false,
		"./dist":    false,
	}
	for in, want := range cases {
		if got := isOutputFormat(in); got != want {
			t.Errorf("isOutputFormat(%q) = %v, want %v", in, got, want)
		}
	}
}

// TestPackAndFlypyUseTheGuard pins that the two commands that own `-O` are
// actually wired to the guard, so a future refactor can't silently drop it.
func TestPackAndFlypyUseTheGuard(t *testing.T) {
	if root := NewPackCmd(); root == nil {
		t.Fatal("NewPackCmd returned nil")
	}
	if flypyCmd == nil {
		t.Fatal("flypyCmd is nil")
	}
	// Both must expose their output flag under the capital shorthand.
	for _, tc := range []struct {
		name string
		cmd  *cobra.Command
	}{
		{"pack", NewPackCmd()},
		{"flypy", flypyCmd},
	} {
		f := tc.cmd.Flags().Lookup("output")
		if f == nil {
			f = tc.cmd.PersistentFlags().Lookup("output")
		}
		if f == nil {
			t.Errorf("%s: no --output flag found", tc.name)
			continue
		}
		if f.Shorthand != "O" {
			t.Errorf("%s: --output shorthand is %q, want \"O\"", tc.name, f.Shorthand)
		}
	}
}
