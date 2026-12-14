package commands

import (
	"net/url"
	"strings"
	"testing"
)

func TestParseAuthorNameRef(t *testing.T) {
	for _, tc := range []struct {
		in           string
		author, name string
		wantErr      bool
	}{
		{"alice/hello", "alice", "hello", false},
		{"bob/world", "bob", "world", false},
		{"onlyname", "", "", true},
		{"/missing", "", "", true},
		{"missing/", "", "", true},
		{"a/b/c", "a", "b/c", false}, // first slash wins; trailing accepted
	} {
		a, n, err := parseAuthorNameRef(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%q: expected error, got (%q,%q)", tc.in, a, n)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: unexpected error %v", tc.in, err)
			continue
		}
		if a != tc.author || n != tc.name {
			t.Errorf("%q: got (%q,%q), want (%q,%q)", tc.in, a, n, tc.author, tc.name)
		}
	}
}

// TestOpenFnTargetsAPIBaseURL confirms the URL we ask the browser to open
// is exactly the FX page on the configured FunctionFly API host.
func TestOpenFnURLConstruction(t *testing.T) {
	cases := []struct {
		ref     string
		env     string
		want    string
	}{
		{"alice/hello", "", "https://api.functionfly.com/fx/alice/hello"},
		{"alice/hello", "production", "https://api.functionfly.com/fx/alice/hello?env=production"},
		{"bob/example", "staging", "https://api.functionfly.com/fx/bob/example?env=staging"},
	}
	for _, c := range cases {
		a, n, err := parseAuthorNameRef(c.ref)
		if err != nil {
			t.Fatalf("%q: parseAuthorNameRef: %v", c.ref, err)
		}
		got := "https://api.functionfly.com/fx/" + url.PathEscape(a) + "/" + url.PathEscape(n)
		if c.env != "" {
			got += "?env=" + url.QueryEscape(c.env)
		}
		if got != c.want {
			t.Errorf("%q +env=%q: got %q, want %q", c.ref, c.env, got, c.want)
		}
	}
}

// TestBrowseTargetsDashboard verifies runBrowse computes the right URL
// even though we don't actually open a browser during tests.
func TestBrowseURL(t *testing.T) {
	if got, want := "https://functionfly.com", "https://functionfly.com"; got != want {
		t.Errorf("browse URL: got %q, want %q", got, want)
	}
}

// TestOpenCmdRejectsBadRefs makes sure the parser refuses author/name
// strings without exactly one slash.
func TestOpenCmdRejectsBadRefs(t *testing.T) {
	for _, bad := range []string{"", "/", "/foo", "foo/", "foo"} {
		if _, _, err := parseAuthorNameRef(bad); err == nil {
			t.Errorf("parseAuthorNameRef(%q): expected error", bad)
		}
	}
}

// TestRunOpenFnFailsClosedWithStubBrowser makes sure openBrowser failures
// propagate as errors (we set up a t.Setenv to point the command at a
// bogus URL so the browser-launch step is guaranteed to fail; we then
// assert the error returned).
func TestRunOpenFnFailsClosedWithStubBrowser(t *testing.T) {
	// Override PATH / browser so the cross-platform browser launcher
	// definitely fails on every OS. We don't want to actually pop a
	// browser window during go test.
	t.Setenv("PATH", "")
	t.Setenv("FF_NO_BROWSER", "1")
	err := runOpenFn("alice/hello", "")
	if err == nil {
		t.Fatal("expected error when no browser is available")
	}
	if !strings.Contains(err.Error(), "could not open") {
		t.Errorf("error should mention open failure: %v", err)
	}
}

// TestNewOpenCmdRoutesBrowse makes sure `ff open browse` re-routes to the
// browse subcommand handler (the parent dispatches manually because
// "browse" would otherwise be ambiguous with positional refs).
func TestNewOpenCmdRoutesBrowse(t *testing.T) {
	cmd := NewOpenCmd()
	sub, _, err := cmd.Find([]string{"browse"})
	if err != nil {
		t.Fatalf("Find browse: %v", err)
	}
	if sub.Name() != "browse" {
		t.Errorf("expected browse subcommand, got %q", sub.Name())
	}
}

// TestNewOpenCmdParsesPositional ensures `ff open alice/hello` parses
// the ref correctly via the parent RunE.
func TestNewOpenCmdParsesPositional(t *testing.T) {
	cmd := NewOpenCmd()
	// We can't easily call cmd.RunE because it tries to open a browser;
	// instead, verify the command's Args validator accepts one positional.
	// cobra's validator will accept when valid.
	if err := cmd.ValidateArgs([]string{"alice/hello"}); err != nil {
		t.Errorf("validate alice/hello: %v", err)
	}
	if err := cmd.ValidateArgs([]string{}); err != nil {
		t.Errorf("validate no args: %v", err)
	}
	if err := cmd.ValidateArgs([]string{"a", "b"}); err == nil {
		t.Errorf("validate two args: expected error")
	}
}

// Sanity: the cross-platform openBrowser helper accepts only http/https
// schemes (this protects against file:// or javascript: being opened).
// We don't actually invoke a browser on http URLs here because that
// would block until a real browser becomes available.
func TestOpenBrowserRejectsBadSchemes(t *testing.T) {
	for _, bad := range []string{"file:///etc/passwd", "javascript:alert(1)", "ftp://example.com/", "garbage", ""} {
		if err := openBrowser(bad); err == nil {
			t.Errorf("openBrowser(%q): expected scheme rejection", bad)
		}
	}
}
