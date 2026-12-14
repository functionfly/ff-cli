package cli

import (
	"strings"
	"testing"
)

// The invocation history is a plain file that the TUI renders. A token or
// a secret value that lands in it is a credential at rest AND a
// disclosure into the terminal scrollback.

func TestScrubArgs_RemovesSecretFlagValues(t *testing.T) {
	args := []string{"login", "--token", "ff_live_abc123def456"}
	got := ScrubArgs(args)
	joined := strings.Join(got, " ")
	if strings.Contains(joined, "ff_live_abc123def456") {
		t.Fatalf("the token survived scrubbing: %v", got)
	}
	if !strings.Contains(joined, redactedValue) {
		t.Errorf("expected a redaction marker in %v", got)
	}
	// The flag itself is kept so the history still says what happened.
	if got[0] != "login" {
		t.Errorf("the command was lost: %v", got)
	}
}

func TestScrubArgs_RemovesEqualsFormSecretFlagValues(t *testing.T) {
	got := ScrubArgs([]string{"login", "--token=ff_live_abc123def456"})
	joined := strings.Join(got, " ")
	if strings.Contains(joined, "ff_live_abc123def456") {
		t.Fatalf("the token survived scrubbing: %v", got)
	}
}

func TestScrubArgs_RemovesSecretEnvVarPositionals(t *testing.T) {
	got := ScrubArgs([]string{"secrets", "set", "STRIPE_KEY=sk_live_abc1234567890"})
	joined := strings.Join(got, " ")
	if strings.Contains(joined, "sk_live_abc1234567890") {
		t.Fatalf("the secret value survived scrubbing: %v", got)
	}
}

// TestScrubArgs_RemovesSecretsEmbeddedInAFlagValue is the regression pin for
// the `ff api` leak.
//
// The scrubber used to match WHOLE arguments that looked like a secret. An
// argument that CONTAINS one — a JSON body, a header line — is not shaped
// like a secret as a whole, so it was written to the history file in the
// clear.
//
//	ff api POST /v1/functions/test --body '{"token":"sk_live_abc123"}'
//	ff api GET /v1/x --header 'X-Custom: sk_live_abc123}'
func TestScrubArgs_RemovesSecretsEmbeddedInAFlagValue(t *testing.T) {
	cases := []struct {
		name   string
		arg    string
		secret string
	}{
		{"json body", `{"token":"sk_live_SUPERSECRET123456"}`, "sk_live_SUPERSECRET123456"},
		{"json body with an api key", `{"api_key":"AKIAIOSFODNN7EXAMPLE"}`, "AKIAIOSFODNN7EXAMPLE"},
		{"header value", `X-Custom: sk_live_HEADERLEAK123`, "sk_live_HEADERLEAK123"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ScrubArgs([]string{c.arg})
			joined := strings.Join(got, " ")
			if strings.Contains(joined, c.secret) {
				t.Errorf("the secret survived scrubbing: %v", got)
			}
			if !strings.Contains(joined, redactedValue) {
				t.Errorf("expected a redaction marker in %v", got)
			}
		})
	}
}

// TestScrubArgs_KeepsOrdinaryEmbeddedValues pins that the embedded scan does
// not mangle ordinary content.
func TestScrubArgs_KeepsOrdinaryEmbeddedValues(t *testing.T) {
	for _, arg := range []string{
		`{"name":"my-function","version":"1.2.3"}`,
		`X-Trace: abc123`,
		`?limit=10&author=alice`,
		`{"env":"production"}`,
	} {
		got := ScrubArgs([]string{arg})
		if strings.Join(got, " ") != arg {
			t.Errorf("scrubbing changed an ordinary argument:\n got: %v\nwant: %s", got, arg)
		}
	}
}

func TestScrubArgs_RemovesSecretEnvVarPositionalsWithPrefixes(t *testing.T) {
	for _, arg := range []string{
		"MY_TOKEN=supersecretvalue123",
		"DB_PASSWORD=hunter2hunter2",
		"SOME_API_KEY=abcdefghijklmnop",
		"CLIENT_SECRET=abcdefghijklmnop",
	} {
		got := ScrubArgs([]string{arg})
		if strings.Contains(strings.Join(got, " "), "abcdefghijklmnop") ||
			strings.Contains(strings.Join(got, " "), "supersecretvalue123") ||
			strings.Contains(strings.Join(got, " "), "hunter2hunter2") {
			t.Errorf("secret survived scrubbing: %v", got)
		}
	}
}

func TestScrubArgs_KeepsOrdinaryArguments(t *testing.T) {
	// The scrubber must not mangle the ordinary arguments that make the
	// history useful.
	in := []string{"publish", "--access", "public", "my-function", "1.2.3", "https://api.functionfly.com"}
	got := ScrubArgs(in)
	joined := strings.Join(got, " ")
	for _, want := range []string{"publish", "--access", "public", "my-function", "1.2.3", "https://api.functionfly.com"} {
		if !strings.Contains(joined, want) {
			t.Errorf("scrubbing removed the ordinary argument %q: %v", want, got)
		}
	}
}

// A non-secret KEY=VALUE must survive: `ff env set FOO=bar` is ordinary
// usage, and scrubbing it would make the history useless.
func TestScrubArgs_KeepsNonSecretEnvVarPositionals(t *testing.T) {
	got := ScrubArgs([]string{"env", "set", "LOG_LEVEL=debug"})
	joined := strings.Join(got, " ")
	if !strings.Contains(joined, "LOG_LEVEL=debug") {
		t.Errorf("a non-secret KEY=VALUE was scrubbed: %v", got)
	}
}

func TestScrubText_ScrubsTheCommandLabel(t *testing.T) {
	got := ScrubText("login --token ff_live_abc123def456")
	if strings.Contains(got, "ff_live_abc123def456") {
		t.Fatalf("the token survived scrubbing: %q", got)
	}
}

func TestIsSecretValue(t *testing.T) {
	secret := []string{
		"sk_live_abc123def456",
		"ghp_abcdefghijklmnopqrstuvwxyz",
		"xoxb-123456789012-abcdefghijkl",
		"AKIAIOSFODNN7EXAMPLE",
		"whsec_abcdefghijklmnopqrstuvwxyz",
	}
	for _, s := range secret {
		if !IsSecretValue(s) {
			t.Errorf("IsSecretValue(%q) = false, want true", s)
		}
	}

	ordinary := []string{
		"my-function",
		"1.2.3",
		"https://api.functionfly.com",
		"./path/to/file.ts",
		"alice",
		"production",
	}
	for _, s := range ordinary {
		if IsSecretValue(s) {
			t.Errorf("IsSecretValue(%q) = true, want false", s)
		}
	}
}

// RecordInvocation must scrub what it writes. This is the end-to-end
// assertion: the token must not be in the file.
func TestRecordInvocation_ScrubsSecretsFromDisk(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FF_HOME", dir)

	RecordInvocation("login --token ff_live_topsecretvalue", []string{
		"login", "--token", "ff_live_topsecretvalue",
	}, 0, 5)

	path, err := HistoryPath()
	if err != nil {
		t.Fatalf("HistoryPath: %v", err)
	}
	data, err := readFileForTest(path)
	if err != nil {
		t.Fatalf("read history: %v", err)
	}
	if strings.Contains(data, "ff_live_topsecretvalue") {
		t.Fatalf("the token was written to the history file:\n%s", data)
	}
}
