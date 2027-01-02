package commands

import (
	"strings"
	"testing"
)

func TestFmtPreservesCommentsAndCanonicalizesOrder(t *testing.T) {
	in := `{
  // The function name
  "name": "alice/hello",
  // Version
  "version": "1.0.0",
  "runtime": "node20",
  "description": "says hi"
}
`
	doc, err := parseJSONC([]byte(in))
	if err != nil {
		t.Fatalf("parseJSONC: %v", err)
	}
	if len(doc.Entries) != 4 {
		t.Fatalf("got %d entries, want 4", len(doc.Entries))
	}
	if doc.Entries[0].Comment == "" {
		t.Errorf("expected leading comment on name, got empty")
	}
	out := renderJSONC(doc)
	// Order must be canonical: name, version, runtime, description
	idxName := strings.Index(out, `"name"`)
	idxVer := strings.Index(out, `"version"`)
	idxRun := strings.Index(out, `"runtime"`)
	idxDesc := strings.Index(out, `"description"`)
	if idxName >= idxVer || idxVer >= idxRun || idxRun >= idxDesc {
		t.Errorf("keys not in canonical order:\n%s", out)
	}
	// Comments should survive a round-trip.
	if !strings.Contains(out, "// The function name") {
		t.Errorf("comment for name lost:\n%s", out)
	}
	if !strings.Contains(out, "// Version") {
		t.Errorf("comment for version lost:\n%s", out)
	}
}

func TestFmtCheckExitsOnUncanonical(t *testing.T) {
	// name after version is uncanonical.
	in := []byte(`{
  "version": "1.0.0",
  "name": "alice/hello"
}
`)
	doc, err := parseJSONC(in)
	if err != nil {
		t.Fatalf("parseJSONC: %v", err)
	}
	keys := make([]string, len(doc.Entries))
	for i, e := range doc.Entries {
		keys[i] = e.Key
	}
	if keyOrderIsCanonical(keys) {
		t.Errorf("expected uncanonical order to fail --check")
	}
}
