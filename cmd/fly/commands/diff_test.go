package commands

import (
	"strings"
	"testing"
)

func TestDiff_SplitFnRef(t *testing.T) {
	cases := []struct {
		in           string
		wantAuthor   string
		wantName     string
		wantVer      string
		wantErr      bool
	}{
		{"alice/hello@1.0.0", "alice", "hello", "1.0.0", false},
		{"bob/my-fn@v2.3.4-rc1", "bob", "my-fn", "v2.3.4-rc1", false},
		{"no-at-sign", "", "", "", true},
		{"missing/name@", "", "", "", true},
		{"/missing-author@1", "", "", "", true},
	}
	for _, tc := range cases {
		author, name, ver, err := splitFnRef(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("splitFnRef(%q): expected error", tc.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("splitFnRef(%q): %v", tc.in, err)
			continue
		}
		if author != tc.wantAuthor || name != tc.wantName || ver != tc.wantVer {
			t.Errorf("splitFnRef(%q) = (%q,%q,%q), want (%q,%q,%q)",
				tc.in, author, name, ver, tc.wantAuthor, tc.wantName, tc.wantVer)
		}
	}
}

func TestDiff_BuildEnvDiff(t *testing.T) {
	a := map[string]string{
		"FOO":        "1",
		"BAR":        "old",
		"REMOVED":    "x",
	}
	b := map[string]string{
		"FOO":        "1",     // unchanged
		"BAR":        "new",   // changed
		"NEWLY_ADDED": "y",
	}
	d := buildEnvDiff(a, b)
	if _, ok := d.Added["NEWLY_ADDED"]; !ok {
		t.Errorf("expected NEWLY_ADDED in added: %+v", d.Added)
	}
	if _, ok := d.Removed["REMOVED"]; !ok {
		t.Errorf("expected REMOVED in removed: %+v", d.Removed)
	}
	if c, ok := d.Changed["BAR"]; !ok || c.From != "old" || c.To != "new" {
		t.Errorf("expected BAR changed old→new, got %+v", d.Changed)
	}
	if _, ok := d.Changed["FOO"]; ok {
		t.Errorf("FOO should be unchanged, not changed")
	}
}

func TestDiff_BuildRegionDiff(t *testing.T) {
	a := []string{"us-east", "eu-west"}
	b := []string{"eu-west", "ap-south"}
	d := buildRegionDiff(a, b)
	if len(d.Both) != 1 || d.Both[0] != "eu-west" {
		t.Errorf("expected Both=[eu-west], got %v", d.Both)
	}
	if len(d.Only) != 1 || d.Only[0] != "ap-south" {
		t.Errorf("expected Only=[ap-south], got %v", d.Only)
	}
}

func TestDiff_FormatFieldDiff(t *testing.T) {
	cases := []struct {
		name string
		fd   fieldDiff
		want string
	}{
		{"added", fieldDiff{Status: "added", To: "x"}, "+ name: x"},
		{"removed", fieldDiff{Status: "removed", From: "x"}, "- name: x"},
		{"changed", fieldDiff{Status: "changed", From: "a", To: "b"}, "~ name: a → b"},
		{"unchanged", fieldDiff{Status: "unchanged", To: "x"}, "  name: x"},
	}
	for _, tc := range cases {
		got := formatFieldDiff("name", tc.fd)
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDiff_ParseAuthorNameRef(t *testing.T) {
	cases := []struct {
		in            string
		wantAuthor    string
		wantName      string
		wantErrSubstr string
	}{
		{"alice/hello", "alice", "hello", ""},
		{"missing-slash", "", "", "expected author/name"},
		{"/foo", "", "", "expected author/name"},
		{"bar/", "", "", "expected author/name"},
	}
	for _, tc := range cases {
		author, name, err := parseAuthorNameRef(tc.in)
		if tc.wantErrSubstr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErrSubstr) {
				t.Errorf("parseAuthorNameRef(%q): expected error containing %q, got %v",
					tc.in, tc.wantErrSubstr, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseAuthorNameRef(%q): %v", tc.in, err)
			continue
		}
		if author != tc.wantAuthor || name != tc.wantName {
			t.Errorf("parseAuthorNameRef(%q) = (%q,%q), want (%q,%q)",
				tc.in, author, name, tc.wantAuthor, tc.wantName)
		}
	}
}

func TestDiff_BuildFnDiff(t *testing.T) {
	a := &versionInfo{
		Manifest: map[string]interface{}{"name": "hello", "memory_mb": float64(128)},
		Env:      map[string]string{"K": "v1"},
		CodeSize: 100,
		Regions:  []string{"us-east"},
	}
	b := &versionInfo{
		Manifest: map[string]interface{}{"name": "hello", "memory_mb": float64(256)},
		Env:      map[string]string{"K": "v2"},
		CodeSize: 150,
		Regions:  []string{"us-east", "eu-west"},
	}
	d := buildFnDiff("alice/hello", "1.0.0", "1.1.0", a, b)
	if d.Function != "alice/hello" {
		t.Errorf("function: got %q", d.Function)
	}
	if fd, ok := d.Manifest["memory_mb"]; !ok || fd.Status != "changed" {
		t.Errorf("memory_mb should be changed: %+v", fd)
	}
	if fd, ok := d.Manifest["name"]; !ok || fd.Status != "unchanged" {
		t.Errorf("name should be unchanged: %+v", fd)
	}
	if d.CodeSize.Delta != 50 {
		t.Errorf("code size delta = %d, want 50", d.CodeSize.Delta)
	}
	if len(d.RegionCov.Both) != 1 || d.RegionCov.Both[0] != "us-east" {
		t.Errorf("regions.Both wrong: %v", d.RegionCov.Both)
	}
	if len(d.RegionCov.Only) != 1 || d.RegionCov.Only[0] != "eu-west" {
		t.Errorf("regions.Only wrong: %v", d.RegionCov.Only)
	}
}
