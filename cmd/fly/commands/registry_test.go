package commands

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParsePackageRef(t *testing.T) {
	cases := []struct {
		in      string
		scope   string
		name    string
		version string
		wantErr bool
	}{
		{in: "@functionfly/http", scope: "functionfly", name: "http"},
		{in: "functionfly/http", scope: "functionfly", name: "http"},
		{in: "@FunctionFly/HTTP", scope: "functionfly", name: "HTTP", version: ""},
		{in: "@acme/tools@1.2.3", scope: "acme", name: "tools", version: "1.2.3"},
		{in: "acme/tools@2.0.0-rc.1", scope: "acme", name: "tools", version: "2.0.0-rc.1"},
		{in: "@acme/tools@", wantErr: true},
		{in: "nonsense", wantErr: true},
		{in: "@scope-only", wantErr: true},
		{in: "", wantErr: true},
		{in: "@a/b/c", wantErr: true},
	}
	for _, tc := range cases {
		got, err := parsePackageRef(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("parsePackageRef(%q) should fail, got %+v", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parsePackageRef(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got.Scope != tc.scope || got.Name != tc.name || got.Version != tc.version {
			t.Errorf("parsePackageRef(%q) = %+v, want scope=%s name=%s version=%q",
				tc.in, got, tc.scope, tc.name, tc.version)
		}
		if want := "@" + tc.scope + "/" + tc.name; got.Address() != want {
			t.Errorf("Address() = %q, want %q", got.Address(), want)
		}
	}
}

// TestRegistryCmdWiring pins the Phase-1 subcommand surface: the plan's CLI
// contract is search/install/deploy (plus info for the package page).
func TestRegistryCmdWiring(t *testing.T) {
	cmd := NewRegistryCmd()
	var names []string
	for _, sub := range cmd.Commands() {
		names = append(names, sub.Name())
	}
	want := map[string]bool{"search": false, "info": false, "install": false, "deploy": false}
	for _, n := range names {
		if _, ok := want[n]; ok {
			want[n] = true
		}
	}
	for name, found := range want {
		if !found {
			t.Errorf("ff registry %s subcommand not registered", name)
		}
	}
}

// TestRecordInstallCountSingleShot pins the counter contract: exactly one
// POST per install (the retry loop must never double-count), the canonical
// path and method, the bearer token attached, and a server error swallowed
// — telemetry never fails a completed install.
func TestRecordInstallCountSingleShot(t *testing.T) {
	for _, status := range []int{200, 500} {
		t.Run(fmt.Sprintf("status_%d", status), func(t *testing.T) {
			var calls int
			var gotMethod, gotPath, gotAuth string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"installed":true,"install_count":9}`))
			}))
			defer srv.Close()
			t.Setenv("FF_API_URL", srv.URL)
			t.Setenv("FF_TOKEN", "test-token")

			client, err := NewAPIClient()
			if err != nil {
				t.Fatalf("client: %v", err)
			}

			recordInstallCount(client, "/v1/catalog/entries/acme/widget")

			if calls != 1 {
				t.Errorf("calls = %d, want exactly 1 (single-shot, no retries)", calls)
			}
			if gotMethod != http.MethodPost {
				t.Errorf("method = %s, want POST", gotMethod)
			}
			if gotPath != "/v1/catalog/entries/acme/widget/install" {
				t.Errorf("path = %s, want /v1/catalog/entries/acme/widget/install", gotPath)
			}
			if gotAuth != "Bearer test-token" {
				t.Errorf("authorization = %q, want bearer token", gotAuth)
			}
		})
	}
}
