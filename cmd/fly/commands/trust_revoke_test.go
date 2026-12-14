package commands

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/functionfly/ff-cli/internal/cli"
)

func TestTrustRevokeRequiresReason(t *testing.T) {
	// The revoke resource is mounted at POST /v1/trust/revoke and keyed on
	// `function_id` in the body, NOT on author/name in the path.
	p := resolveRevokePathFromArgs("alice", "my-fn")
	if p != "/v1/trust/revoke" {
		t.Errorf("revoke path = %q, want /v1/trust/revoke", p)
	}
	if got := trustRevokePath("fn-1"); got != "/v1/trust/revoke" {
		t.Errorf("trustRevokePath = %q, want /v1/trust/revoke", got)
	}
}

// TestTrustRevokeRejectsInvalidEnums pins the closed vocabularies the backend
// validates with binding:"oneof=..." before the request leaves the client.
func TestTrustRevokeRejectsInvalidEnums(t *testing.T) {
	t.Setenv("FF_HOME", t.TempDir())

	for _, reason := range []string{"compromised key", "hacked", ""} {
		err := runTrustRevoke([]string{"alice/my-fn"}, reason, "", "high", "", true)
		if err == nil {
			t.Errorf("reason %q should be rejected", reason)
			continue
		}
		if !strings.Contains(err.Error(), "--reason") {
			t.Errorf("reason %q: unexpected error %v", reason, err)
		}
	}

	err := runTrustRevoke([]string{"alice/my-fn"}, "security", "", "catastrophic", "", true)
	if err == nil || !strings.Contains(err.Error(), "--severity") {
		t.Errorf("invalid severity should be rejected, got %v", err)
	}

	err = runTrustRevoke([]string{"alice/my-fn"}, "security", "", "high", strings.Repeat("x", 2001), true)
	if err == nil || !strings.Contains(err.Error(), "--details") {
		t.Errorf("oversized details should be rejected, got %v", err)
	}
}

func TestTrustRevokeEndpoint(t *testing.T) {
	var body map[string]any
	var method, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		path = r.URL.Path
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"rev-1","revocation_id":"rev_abc","function_id":"fn-1","reason":"security","severity":"high","status":"active","revoked_at":"2026-09-03T00:00:00Z"}`))
	}))
	defer srv.Close()
	t.Setenv("FF_API_URL", srv.URL)
	t.Setenv("FF_TOKEN", "x")

	// Use the API client directly to ensure wiring works end-to-end.
	c := NewAPIClientWithToken("x")
	c.BaseURL = srv.URL
	req := TrustRevokeRequest{
		FunctionID:    "fn-1",
		Reason:        "security",
		ReasonDetails: "compromised key",
		Severity:      "high",
	}
	var out TrustRevokeResponse
	if err := c.Post(trustRevokePath(req.FunctionID), req, &out); err != nil {
		t.Fatalf("post: %v", err)
	}
	if method != http.MethodPost {
		t.Errorf("method: %s", method)
	}
	if path != "/v1/trust/revoke" {
		t.Errorf("path: %s", path)
	}
	if body["function_id"] != "fn-1" {
		t.Errorf("body function_id: %v", body["function_id"])
	}
	if body["reason"] != "security" {
		t.Errorf("body reason: %v", body["reason"])
	}
	if body["severity"] != "high" {
		t.Errorf("body severity: %v", body["severity"])
	}
	if body["reason_details"] != "compromised key" {
		t.Errorf("body reason_details: %v", body["reason_details"])
	}
	if out.RevocationID != "rev_abc" {
		t.Errorf("resp revocation_id: %s", out.RevocationID)
	}
	if out.Status != "active" {
		t.Errorf("resp status: %s", out.Status)
	}
}

// TestTrustRevokeRecordedInHistory makes sure the record-keeping
// side-effect (history.jsonl) plays nicely with revokes.
func TestTrustRevokeRecordedInHistory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FF_HOME", dir)
	cli.RecordInvocation("trust", []string{"revoke", "alice/my-fn", "--reason", "test"}, 0, 1)
	entries, err := cli.ReadHistory(0)
	if err != nil {
		t.Fatalf("read history: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("want 1 entry, got %d", len(entries))
	}
	if !strings.Contains(entries[0].Command, "trust") {
		t.Errorf("cmd label: %s", entries[0].Command)
	}
	if len(entries[0].Args) < 2 || entries[0].Args[1] != "alice/my-fn" {
		t.Errorf("args: %v", entries[0].Args)
	}
}

// touch: ensure cli import survives tree-shake if this file is the
// only consumer.
var _ = cli.HistoryPath
