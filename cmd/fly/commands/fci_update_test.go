package commands

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

// TestFCIUpdateRemote_SendsGET verifies runFCIUpdateRemote calls
// /v1/capabilities/updates and parses the standard response shape.
//
// The path is the capability SDK's update check, GET /v1/capabilities/updates.
// The previous path, GET /v1/capabilities/{id}/update, does not exist on the
// platform — it 404s at runtime.
func TestFCIUpdateRemote_SendsGET(t *testing.T) {
	hits := []string{}
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.Method+" "+r.URL.Path)
		_, _ = w.Write([]byte(`{
			"id":"my-crm",
			"latest_version":"1.3.0",
			"updated_at":"2026-09-01T12:00:00Z",
			"artifact_url":"https://api.functionfly.com/artifacts/my-crm/1.3.0.fci",
			"signature_url":"https://api.functionfly.com/artifacts/my-crm/1.3.0.fci.sig",
			"capabilities":["CRMProvider"]
		}`))
	}), func(_ string) {
		if err := runFCIUpdateRemote("my-crm"); err != nil {
			t.Fatalf("runFCIUpdateRemote: %v", err)
		}
	})
	if len(hits) != 1 || hits[0] != "GET /v1/capabilities/updates" {
		t.Errorf("hits = %v, want [GET /v1/capabilities/updates]", hits)
	}
}

// TestFCIUpdateRemote_HumanReadable makes sure the formatted output
// mentions the implant id, latest version, and capability list.
func TestFCIUpdateRemote_HumanReadable(t *testing.T) {
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"id":"my-crm",
			"latest_version":"1.3.0",
			"updated_at":"2026-09-01T12:00:00Z",
			"capabilities":["CRMProvider","BillingProvider"]
		}`))
	}), func(_ string) {
		out := captureStdout(t, func() {
			if err := runFCIUpdateRemote("my-crm"); err != nil {
				t.Fatalf("runFCIUpdateRemote: %v", err)
			}
		})
		for _, want := range []string{"my-crm", "1.3.0", "CRMProvider", "BillingProvider"} {
			if !strings.Contains(out, want) {
				t.Errorf("output missing %q: %s", want, out)
			}
		}
	})
}

// TestFCIUpdateRemote_JSONOutput switches to --format json and confirms
// the response is emitted as a parseable JSON document.
func TestFCIUpdateRemote_JSONOutput(t *testing.T) {
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"my-crm","latest_version":"1.3.0","updated_at":"2026-09-01T12:00:00Z","capabilities":["CRMProvider"]}`))
	}), func(_ string) {
		OutputFormat = "json"
		defer func() { OutputFormat = "table" }()
		out := captureStdout(t, func() {
			if err := runFCIUpdateRemote("my-crm"); err != nil {
				t.Fatalf("runFCIUpdateRemote: %v", err)
			}
		})
		var got struct {
			ID           string   `json:"id"`
			Latest       string   `json:"latest_version"`
			Capabilities []string `json:"capabilities"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, out)
		}
		if got.ID != "my-crm" || got.Latest != "1.3.0" {
			t.Errorf("decode = %+v", got)
		}
	})
}

// TestFCIUpdateRemote_5xxPropagatesError ensures server errors are
// surfaced as a runFCIUpdateRemote error.
func TestFCIUpdateRemote_5xxPropagatesError(t *testing.T) {
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", 500)
	}), func(_ string) {
		err := runFCIUpdateRemote("nope")
		if err == nil {
			t.Fatal("expected error on 500")
		}
	})
}

// TestFCIUpdateLocal_NoBuildShortCircuits confirms that --no-build
// skips the local rebuild chain (no API calls, no errors).
func TestFCIUpdateLocal_NoBuildShortCircuits(t *testing.T) {
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected API call: %s %s", r.Method, r.URL.Path)
	}), func(_ string) {
		dir := t.TempDir()
		cwd, _ := os.Getwd()
		defer func() { _ = os.Chdir(cwd) }()
		if err := os.Chdir(dir); err != nil {
			t.Fatalf("chdir: %v", err)
		}
		// Write a fake implant.yaml so ensureFfiManifestExists succeeds.
		if err := os.WriteFile("implant.yaml", []byte("id: x\nversion: 1\n"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		// We call runFCIUpdate (the dispatcher, not the local helper)
		// because the local helper unconditionally runs the build/test/
		// sign/publish chain. Passing noBuild=true surfaces the early
		// return path.
		err := runFCIUpdate("", true /* noBuild */, true /* yes */)
		if err != nil {
			t.Fatalf("runFCIUpdate no-build: %v", err)
		}
	})
}

// TestFCIUpdateLocal_RequiresManifest checks the error path when there
// is no implant.yaml.
func TestFCIUpdateLocal_RequiresManifest(t *testing.T) {
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected API call: %s %s", r.Method, r.URL.Path)
	}), func(_ string) {
		dir := t.TempDir()
		cwd, _ := os.Getwd()
		defer func() { _ = os.Chdir(cwd) }()
		if err := os.Chdir(dir); err != nil {
			t.Fatalf("chdir: %v", err)
		}
		// No manifest: ensureFfiManifestExists should reject.
		if err := runFCIUpdateLocal(true); err == nil {
			t.Fatal("expected error when implant.yaml is missing")
		}
	})
}

// TestFCIUpdateDispatches ensures the top-level dispatch picks the
// right code path based on whether id is provided.
func TestFCIUpdateDispatches(t *testing.T) {
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// id provided → GET /v1/capabilities/updates
		if r.URL.Path == "/v1/capabilities/updates" {
			_, _ = w.Write([]byte(`{"id":"my-crm","latest_version":"1.0.0","updated_at":"now"}`))
			return
		}
		http.NotFound(w, r)
	}), func(_ string) {
		// id provided → remote path
		if err := runFCIUpdate("my-crm", false, true); err != nil {
			t.Fatalf("runFCIUpdate remote: %v", err)
		}
	})
}
