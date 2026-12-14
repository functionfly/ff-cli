package localbuild

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestLocalBuildErrorWithCause(t *testing.T) {
	cause := os.ErrPermission
	e := &LocalBuildError{Code: "build_failed", Message: "compile error", Cause: cause, Fix: "check source"}

	want := "build_failed: compile error: permission denied"
	if got := e.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(e, cause) {
		t.Error("Unwrap must expose Cause for errors.Is/As")
	}
}

func TestLocalBuildErrorWithoutCause(t *testing.T) {
	e := &LocalBuildError{Code: "no_entry", Message: "entry file missing", Fix: "add index.js"}
	if got := e.Error(); got != "no_entry: entry file missing" {
		t.Errorf("Error() = %q", got)
	}
}

func TestUserErrorFormat(t *testing.T) {
	e := &UserError{
		Cause:  "bundler not found",
		Detail: "neither bun nor esbuild is installed",
		Fix:    "install bun: curl -fsSL https://bun.sh/install | bash",
	}
	got := e.Error()
	for _, want := range []string{"Error: bundler not found", "Cause: neither bun", "Fix: install bun"} {
		if !strings.Contains(got, want) {
			t.Errorf("UserError output missing %q:\n%s", want, got)
		}
	}
}
