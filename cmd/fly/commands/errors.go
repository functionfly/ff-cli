// Package commands provides the CLI commands for FunctionFly.
package commands

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/tui"
	"github.com/functionfly/ff-cli/internal/version"
)

// Exit codes for CLI commands.
// These follow the convention from the CLI production readiness plan.
const (
	ExitCodeSuccess         = 0   // Successful execution
	ExitCodeGeneralError    = 1   // General/unknown error
	ExitCodeAuthError       = 2   // Authentication/authorization error
	ExitCodeNetworkError    = 3   // Network connectivity error
	ExitCodeValidationError = 4   // Invalid input/validation error
	ExitCodeConfigError     = 5   // Configuration error
	ExitCodeDegraded        = 6   // The target is reachable but degraded
	ExitCodeInterrupted     = 130 // Interrupted (Ctrl+C)
)

// CLIError wraps an error with additional context and an exit code.
type CLIError struct {
	Err      error
	ExitCode int
	Message  string
}

// Error returns the error message.
func (e *CLIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Err.Error()
}

// Unwrap returns the underlying error.
func (e *CLIError) Unwrap() error {
	return e.Err
}

// NewCLIError creates a new CLIError with the given exit code.
func NewCLIError(err error, exitCode int, message string) *CLIError {
	return &CLIError{
		Err:      err,
		ExitCode: exitCode,
		Message:  message,
	}
}

// GetExitCode determines the appropriate exit code for an error.
// It checks for specific error types and returns the corresponding exit code.
func GetExitCode(err error) int {
	if err == nil {
		return ExitCodeSuccess
	}

	// Check if it's a CLIError
	var cliErr *CLIError
	if errors.As(err, &cliErr) {
		return cliErr.ExitCode
	}

	// Check for specific error patterns
	errStr := err.Error()
	errLower := strings.ToLower(errStr)

	// Network errors
	if strings.Contains(errLower, "network") ||
		strings.Contains(errLower, "connection") ||
		strings.Contains(errLower, "timeout") ||
		strings.Contains(errLower, "dial") ||
		strings.Contains(errLower, "no route to host") ||
		strings.Contains(errLower, "no internet") {
		return ExitCodeNetworkError
	}

	// Authentication errors
	if strings.Contains(errLower, "unauthorized") ||
		strings.Contains(errLower, "authentication") ||
		strings.Contains(errLower, "credential") ||
		strings.Contains(errLower, "token") ||
		strings.Contains(errLower, "session") ||
		strings.Contains(errLower, "login") {
		return ExitCodeAuthError
	}

	// Validation errors
	if strings.Contains(errLower, "invalid") ||
		strings.Contains(errLower, "validation") ||
		strings.Contains(errLower, "required") ||
		strings.Contains(errLower, "malformed") {
		return ExitCodeValidationError
	}

	// Configuration errors
	if strings.Contains(errLower, "config") ||
		strings.Contains(errLower, "not found") ||
		strings.Contains(errLower, "permission") ||
		strings.Contains(errLower, "access denied") {
		return ExitCodeConfigError
	}

	// Default to general error
	return ExitCodeGeneralError
}

// ExitOnError prints the error message (if any) and exits with the appropriate code.
// This should be called at the end of main() after command execution.
func ExitOnError(err error) {
	if err == nil {
		os.Exit(ExitCodeSuccess)
	}

	code := GetExitCode(err)

	// Print error to stderr. Avoid "Error: Error: …" duplication if the
	// error message already starts with "Error: ".
	msg := err.Error()
	if !strings.HasPrefix(strings.ToLower(msg), "error:") {
		msg = "Error: " + msg
	}
	fmt.Fprintln(os.Stderr, tui.Red(tui.GlyphFail+" "+msg))

	os.Exit(code)
}

// Debug is a simple debug logging utility that writes to stderr.
// It only outputs when debug mode is enabled. Sensitive values
// (tokens, passwords, cookies) are auto-redacted.
var Debug = func(format string, args ...interface{}) {
	if DebugMode {
		fmt.Fprintf(os.Stderr, "[DEBUG] "+redactFormat(format)+"\n", redactArgs(args)...)
	}
}

// Verbose is a simple verbose logging utility that writes to stderr.
// It only outputs when verbose mode is enabled. Sensitive values
// (tokens, passwords, cookies) are auto-redacted.
var Verbose = func(format string, args ...interface{}) {
	if VerboseMode {
		fmt.Fprintf(os.Stderr, "[VERBOSE] "+redactFormat(format)+"\n", redactArgs(args)...)
	}
}

// Trace is a simple trace logging utility for HTTP debugging.
// It only outputs when trace mode is enabled. Sensitive values
// (tokens, passwords, cookies) are auto-redacted.
var Trace = func(format string, args ...interface{}) {
	if TraceMode {
		fmt.Fprintf(os.Stderr, "[TRACE] "+redactFormat(format)+"\n", redactArgs(args)...)
	}
}

// DebugMode, VerboseMode, TraceMode, YesMode, NoInputMode, and OutputFormat are global flags set by command-line arguments.
// These are accessed by commands throughout the CLI.
var DebugMode = false
var VerboseMode = false
var TraceMode = false
var YesMode = false
var NoInputMode = false

// ErrNoInput is returned by interactive prompts when --no-input is set.
// Callers (and RunE wrappers) can use errors.Is(err, ErrNoInput) to detect
// CI-mode failures without string-matching.
var ErrNoInput = fmt.Errorf("interactive prompts disabled (--no-input)")

// OutputFormat controls output rendering across commands.
// Values: "table" (default human-readable), "json", "csv".
var OutputFormat = "table"

// WantJSON returns true when the global --format flag is set to "json".
// Commands should use this to decide between human-readable and machine output.
func WantJSON() bool {
	return OutputFormat == "json"
}

// validOutputFormats enumerates the accepted --format values. Kept in one
// place so the flag help text and validation can never drift apart.
var validOutputFormats = []string{"table", "json", "csv"}

// isOutputFormat reports whether val is a recognized --format value.
//
// This exists because the global --format flag is bound to the short name
// `-o`, which silently collides with commands that want `-o` for something
// else (e.g. `pack -O out.ffpkg`). A command with its own capital-letter
// short flag can use this to detect that `ff <cmd> -o <path>` was swallowed
// by --format and report an actionable error instead of quietly ignoring
// the user's argument.
func isOutputFormat(val string) bool {
	for _, f := range validOutputFormats {
		if val == f {
			return true
		}
	}
	return false
}

// guardShortFlagCollision detects the `-o` / `--format` short-name collision.
//
// Call it at the top of a command's RunE when that command exposes its own
// output flag under a different shorthand (pack and flypy both use `-O`).
//
// How it works: the global `--format` owns the lowercase `-o`. If the user
// types `ff pack a.ffn -o out.ffpkg`, cobra binds `out.ffpkg` to
// --format and `outputPath` stays empty, so pack quietly writes to its
// default filename. When `localFlag` was never set but `format` was, and
// the format value isn't a real format, the user almost certainly meant
// the local flag — so return an actionable error instead of silently
// discarding their argument.
//
// Returns nil in every legitimate case, including `ff pack a.ffn -o json`,
// which is a real format and should pass straight through.
func guardShortFlagCollision(cmd *cobra.Command, localFlag string) error {
	local := cmd.Flags().Lookup(localFlag)
	if local == nil || local.Changed {
		return nil // correct flag used
	}
	format := cmd.Flags().Lookup("format")
	if format == nil || !format.Changed {
		return nil // neither flag used
	}
	val, _ := cmd.Flags().GetString("format")
	if isOutputFormat(val) {
		return nil // genuine --format usage
	}
	return fmt.Errorf(
		"-o %q was interpreted as the global --format flag, so %q was ignored.\n"+
			"   %s's own flag is -O (capital): use `--output %s` or `-O %s`.\n"+
			"   valid --format values: %s",
		val, val, cmd.Name(), val, val, strings.Join(validOutputFormats, ", "))
}

// InitDebugFlags initializes the debug/verbose/trace flags on a cobra command.
// This should be called in the init() function of each command that needs these flags.
//
// Deprecated: the root command already wires these as PersistentFlags, so
// adding them again on subcommands causes duplicate-flag panics. This
// helper is kept for source-compatibility but now does nothing.
func InitDebugFlags(cmd *cobra.Command) {
	_ = cmd
}

// PrintVersion prints version information to stdout. Renders the full
// cyberpunk splash by default; pass --short or --json to suppress it.
func PrintVersion() {
	if IsColorTerminal() {
		tui.PrintSplash(version.Version)
	} else {
		tui.PrintBanner()
	}
	fmt.Println(tui.Dim("version  ") + tui.Neon(version.Version))
	fmt.Println(tui.Dim("commit   ") + tui.Text(version.Commit))
	fmt.Println(tui.Dim("built    ") + tui.Text(version.Date))
}
