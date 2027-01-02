package childenv

import (
	"strings"
	"testing"
)

func TestEnvStripsTokenAndKeepsOtherVariables(t *testing.T) {
	t.Setenv("FF_TOKEN", "ff_secret_session_token")
	t.Setenv("FF_KEEP_ME", "kept")

	env := Env("EXTRA=value")
	joined := strings.Join(env, "\n")

	if strings.Contains(joined, "FF_TOKEN=") {
		t.Errorf("FF_TOKEN must not be passed to child processes: %q", joined)
	}
	if !strings.Contains(joined, "FF_KEEP_ME=kept") {
		t.Errorf("unrelated variables must survive filtering")
	}
	if !strings.Contains(joined, "EXTRA=value") {
		t.Errorf("extra entries must be appended")
	}
}
