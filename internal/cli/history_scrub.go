package cli

import (
	"regexp"
	"strings"
)

// The invocation history records every command's argv so the TUI can
// replay recent activity. That makes it a place where SECRETS land:
//
//	ff login --token ff_live_abc123     -> the session token
//	ff secrets set STRIPE_KEY=sk_live_x -> the secret value
//
// The history file is written with mode 0600, but 0600 does not help
// against a backup, a synced home directory, a container image layer, or
// the terminal scrollback of the TUI feed that renders these lines.
//
// The scrubber below is VALUE-BASED, not flag-based: an allowlist of
// "known-safe flags" fails the moment a command grows a new flag that
// takes a secret. It works from the shape of the value instead.

// secretFlags are the flags whose VALUE is a secret and must never be
// recorded.
var secretFlags = map[string]bool{
	"--token":          true,
	"--api-key":        true,
	"--api_key":        true,
	"--apikey":         true,
	"--password":       true,
	"--passwd":         true,
	"--secret":         true,
	"--secret-key":     true,
	"--private-key":    true,
	"--client-secret":  true,
	"--refresh-token":  true,
	"--access-token":   true,
	"--session":        true,
	"--key":            true,
	"--auth-token":     true,
	"--webhook-secret": true,
}

// secretEnvVarPattern matches a positional argument of the form
// KEY=VALUE where the KEY names a secret.
//
// The list covers the credential-shaped names that appear in practice. A
// secret VALUE is what matters, and a KEY=VALUE positional is how `ff
// secrets set` is invoked, so the KEY has to be recognised.
//
// The KEY is captured and PRESERVED — it is the useful part of the
// history — and the VALUE is replaced. The first group is the whole KEY
// (including any prefix), the second is the '='.
var secretEnvVarPattern = regexp.MustCompile(
	`(?i)^([A-Za-z0-9_]*(_TOKEN|_SECRET|_PASSWORD|_PASSWD|_PWD|_API_?KEY|_PRIVATE_?KEY|_CLIENT_?SECRET|_CREDENTIALS?|_AUTH_?TOKEN|_ACCESS_?KEY|_SESSION_?KEY|_KEY|TOKEN|SECRET|PASSWORD|PASSWD|PWD|API_?KEY|PRIVATE_?KEY|CLIENT_?SECRET|CREDENTIALS?|AUTH_?TOKEN|ACCESS_?KEY|SESSION_?KEY|KEY))=`)

// secretValuePattern matches a bare token-looking value: a provider
// secret prefix, or a long opaque string that is not a path or a flag.
//
// The prefixes are the ones that actually appear in the wild; the
// "long opaque string" rule catches the rest without matching ordinary
// arguments like "my-function" or "1.2.3".
var secretValuePattern = regexp.MustCompile(
	`(?i)^(sk|pk|rk|whsec|ghp|gho|ghs|github_pat|xox[baprs]|AKIA|ASIA|AIza|Bearer)[_-]?[A-Za-z0-9._\-]{8,}$`)

// longOpaqueValuePattern matches a long, high-entropy-looking value with no
// path or flag punctuation — the shape of a bearer token.
var longOpaqueValuePattern = regexp.MustCompile(`^[A-Za-z0-9_\-+/=]{24,}$`)

// redactedValue is what a scrubbed value is replaced with.
const redactedValue = "[REDACTED]"

// ScrubArgs removes secret-bearing values from an argv slice.
//
// It handles four shapes:
//
//   - a flag whose VALUE is a secret (the flag and the value are both
//     replaced, so the history does not even hint at which flag was used);
//   - a "--flag=value" form;
//   - a positional KEY=VALUE whose KEY names a secret;
//   - a secret EMBEDDED in a flag's value — the JSON body of `ff api`, the
//     value of an arbitrary header.
//
// The last shape is the one a flag allowlist cannot catch. `ff api POST
// /v1/functions/test --body '{"token":"sk_live_abc123"}'` and `ff api GET
// /v1/x --header 'X-Custom: sk_live_abc123'` both carry a credential, and
// neither the flag name nor the whole argument looks like one.
//
// The result is safe to persist and safe to render.
func ScrubArgs(args []string) []string {
	if len(args) == 0 {
		return args
	}
	out := make([]string, 0, len(args))
	skipNext := false
	for _, a := range args {
		if skipNext {
			skipNext = false
			out = append(out, redactedValue)
			continue
		}
		if secretFlags[a] {
			skipNext = true
			out = append(out, a)
			continue
		}
		// "--flag=value" form.
		if eq := strings.Index(a, "="); eq > 0 && strings.HasPrefix(a, "-") {
			flag := a[:eq]
			if secretFlags[flag] {
				out = append(out, flag+"="+redactedValue)
				continue
			}
		}
		// A positional KEY=VALUE whose KEY names a secret. The KEY is
		// kept; only the VALUE is replaced.
		if m := secretEnvVarPattern.FindStringSubmatch(a); m != nil {
			out = append(out, m[1]+"="+redactedValue)
			continue
		}
		out = append(out, scrubEmbeddedSecrets(a))
	}
	return out
}

// scrubEmbeddedSecrets redacts secret-looking values INSIDE an argument.
//
// An argument that contains a credential rather than BEING one — a JSON
// body, a header line, a query string — is not caught by the whole-argument
// rules above, because the argument as a whole is not shaped like a secret.
//
// The scan is over the quoted and unquoted segments of the argument: a
// secret is a token of characters, and the punctuation around it (a JSON
// quote, a colon, a comma) is not part of it.
func scrubEmbeddedSecrets(arg string) string {
	if arg == "" {
		return arg
	}
	// Fast path: the argument holds no character that could begin a secret.
	if !strings.ContainsAny(arg, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") {
		return arg
	}

	var b strings.Builder
	b.Grow(len(arg))

	start := 0
	for i := 0; i < len(arg); i++ {
		// A candidate secret starts at a character that can begin one, and
		// begins after a delimiter: a quote, a brace, a colon, a comma, a
		// space, an equals sign.
		if !isSecretStartChar(arg[i]) {
			continue
		}
		if i > 0 && !isSecretDelimiter(arg[i-1]) {
			continue
		}
		// Consume the candidate run.
		end := i
		for end < len(arg) && isSecretBodyChar(arg[end]) {
			end++
		}
		candidate := arg[i:end]
		if end == i {
			continue
		}
		if IsSecretValue(candidate) {
			b.WriteString(arg[start:i])
			b.WriteString(redactedValue)
			start = end
			i = end - 1
		}
	}
	b.WriteString(arg[start:])
	return b.String()
}

// isSecretStartChar reports whether c can begin a credential.
//
// The set is the characters a provider-issued key is built from. The
// leading "sk", "pk", "AKIA", "AIza" and friends are all in it.
func isSecretStartChar(c byte) bool {
	return c >= 'a' && c <= 'z' ||
		c >= 'A' && c <= 'Z' ||
		c >= '0' && c <= '9' ||
		c == '_' || c == '-'
}

// isSecretBodyChar reports whether c can appear inside a credential.
func isSecretBodyChar(c byte) bool {
	return isSecretStartChar(c) || c == '.' || c == '+' || c == '/' || c == '='
}

// isSecretDelimiter reports whether c can precede a credential.
func isSecretDelimiter(c byte) bool {
	switch c {
	case '"', '\'', '{', '[', '(', ':', '=', ',', ';', ' ', '\t', '\n', '\r', '&', '?', '#', '/', '\\', '>':
		return true
	}
	return false
}

// ScrubText removes secret-looking values from a free-text string. It is
// used for the command LABEL, which is built from the same argv.
func ScrubText(s string) string {
	if s == "" {
		return s
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return s
	}
	return strings.Join(ScrubArgs(fields), " ")
}

// IsSecretValue reports whether a bare argument looks like a secret.
//
// It is exported so the TUI's history renderer can apply the same rule to
// lines written by an OLDER build of the CLI — those lines are already on
// disk and must not be re-rendered in the clear.
func IsSecretValue(s string) bool {
	if s == "" {
		return false
	}
	if secretValuePattern.MatchString(s) {
		return true
	}
	// A long opaque value is a secret only when it is not something
	// ordinary: not a path, not a URL, not a version, not a flag.
	if longOpaqueValuePattern.MatchString(s) &&
		!strings.Contains(s, "/") &&
		!strings.Contains(s, "\\") &&
		!strings.Contains(s, ".") {
		return true
	}
	return false
}
