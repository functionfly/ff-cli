package bundler

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0600)
}

func TestBundlerErrorWithAndWithoutCause(t *testing.T) {
	sentinel := errors.New("exit 1")
	e := &BundlerError{Code: "esbuild_failed", Message: "bundle failed", Cause: sentinel, Fix: "fix syntax"}
	if got := e.Error(); got != "esbuild_failed: bundle failed: exit 1" {
		t.Errorf("Error() = %q", got)
	}
	if !errors.Is(e, sentinel) {
		t.Error("Unwrap must expose Cause")
	}

	bare := &BundlerError{Code: "c", Message: "m"}
	if got := bare.Error(); got != "c: m" {
		t.Errorf("Error() without cause = %q", got)
	}
}

// safeSource is a benign module every validator must accept.
const safeSource = "export default function handler(req) { return { ok: true }; }\n"

func TestESBuildValidateAcceptsCleanCode(t *testing.T) {
	b := &ESBuildBundler{}
	if err := b.Validate([]byte(safeSource)); err != nil {
		t.Fatalf("clean source rejected: %v", err)
	}
}

func TestAllBundlersRejectDynamicEvaluation(t *testing.T) {
	bundlers := map[string]interface {
		Validate(source []byte) error
	}{
		"esbuild": &ESBuildBundler{},
		"bun":     &BunBundler{},
		"tsx":     &TSXBundler{},
	}

	dangerous := []struct {
		name   string
		source string
	}{
		{"eval call", "eval('1+1')"},
		{"function ctor", "new Function('return 1')()"},
		{"both", "eval(x); new Function(y);"},
	}
	for bName, b := range bundlers {
		for _, tc := range dangerous {
			err := b.Validate([]byte(tc.source))
			if err == nil {
				t.Errorf("%s should reject %s", bName, tc.name)
				continue
			}
			var be *BundlerError
			if !errors.As(err, &be) {
				t.Errorf("%s/%s: want BundlerError, got %T", bName, tc.name, err)
			}
		}
		// Clean code passes everywhere.
		if err := b.Validate([]byte(safeSource)); err != nil {
			t.Errorf("%s rejected clean source: %v", bName, err)
		}
	}
}

func TestNewESBuildBundlerCodedErrorWhenMissing(t *testing.T) {
	b, err := NewESBuildBundler()
	if err != nil {
		var be *BundlerError
		if !errors.As(err, &be) || be.Code != "esbuild_not_found" {
			t.Fatalf("want esbuild_not_found, got %v", err)
		}
		if be.Fix == "" {
			t.Error("error should carry an install hint")
		}
		return
	}
	// esbuild is installed in this environment — Build must work on real input.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	dir := t.TempDir()
	entry := dir + "/index.js"
	src := "export default (x) => x + 1;\n"
	if err := writeFile(entry, src); err != nil {
		t.Fatal(err)
	}
	out, err := b.Build(ctx, dir, "index.js")
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(out) == 0 {
		t.Error("expected bundled output")
	}
}

func TestESBuildOfflineModeRejectedBeforeExec(t *testing.T) {
	b, err := NewESBuildBundler()
	if err != nil {
		t.Skip("esbuild not installed; offline path unreachable")
	}
	t.Setenv("FF_OFFLINE_MODE", "1")
	_, err = b.Build(context.Background(), t.TempDir(), "nope.js")
	var be *BundlerError
	if !errors.As(err, &be) || be.Code != "offline_mode" {
		t.Fatalf("offline mode must short-circuit with coded error, got %v", err)
	}
}

func TestESBuildSyntaxErrorIsCoded(t *testing.T) {
	b, err := NewESBuildBundler()
	if err != nil {
		t.Skip("esbuild not installed")
	}
	dir := t.TempDir()
	if err := writeFile(dir+"/broken.js", "export default ((( ;\n"); err != nil {
		t.Fatal(err)
	}
	_, err = b.Build(context.Background(), dir, "broken.js")
	if err == nil {
		t.Fatal("syntax error should fail the build")
	}
	var be *BundlerError
	if !errors.As(err, &be) || be.Code != "esbuild_failed" {
		t.Fatalf("want esbuild_failed, got %v", err)
	}
	if !strings.Contains(be.Message, "broken.js") {
		t.Errorf("message should name the entry file: %q", be.Message)
	}
}
