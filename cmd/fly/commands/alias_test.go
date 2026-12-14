package commands

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func withTempAliases(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	prev := aliasesPathFn
	aliasesPathFn = func() (string, error) { return filepath.Join(dir, "aliases.yaml"), nil }
	ClearAliasesCache()
	t.Cleanup(func() {
		aliasesPathFn = prev
		ClearAliasesCache()
	})
	return dir
}

func TestAliasStore_SetGetUnset(t *testing.T) {
	withTempAliases(t)
	if err := SetAlias("deploy-prod", "deploy --env production"); err != nil {
		t.Fatalf("SetAlias: %v", err)
	}
	entry, err := GetAlias("deploy-prod")
	if err != nil {
		t.Fatalf("GetAlias: %v", err)
	}
	if entry == nil || entry.Command != "deploy --env production" {
		t.Errorf("unexpected entry: %+v", entry)
	}
	if err := UnsetAlias("deploy-prod"); err != nil {
		t.Fatalf("UnsetAlias: %v", err)
	}
	entry, _ = GetAlias("deploy-prod")
	if entry != nil {
		t.Errorf("expected nil after unset, got %+v", entry)
	}
}

func TestAliasStore_ListSorted(t *testing.T) {
	withTempAliases(t)
	_ = SetAlias("z", "deploy")
	_ = SetAlias("a", "build")
	_ = SetAlias("m", "test")
	names, _, err := ListAliases()
	if err != nil {
		t.Fatalf("ListAliases: %v", err)
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "a,m,z" {
		t.Errorf("expected sorted a,m,z, got %v", names)
	}
}

func TestAliasStore_LoadMergesIntoPalette(t *testing.T) {
	withTempAliases(t)
	_ = SetAlias("shipit", "deploy --env production")
	base := []commandEntry{
		{Cmd: "ff build", Desc: "build", Category: "build"},
	}
	out, err := (&AliasesFile{}).Load(base)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(out))
	}
	found := false
	for _, e := range out {
		if e.Category == "alias" && e.Cmd == "ff deploy --env production" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected alias entry in palette, got %+v", out)
	}
}

func TestAliasStore_SplitShell(t *testing.T) {
	cases := []struct {
		in      string
		want    []string
		wantErr bool
	}{
		{"foo bar baz", []string{"foo", "bar", "baz"}, false},
		{`deploy --message "ship it now"`, []string{"deploy", "--message", "ship it now"}, false},
		{`set shipit 'deploy --env production'`, []string{"set", "shipit", "deploy --env production"}, false},
		{`bad "unbalanced`, nil, true},
		{"", []string{}, false},
	}
	for _, tc := range cases {
		got, err := splitShell(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("splitShell(%q): expected error", tc.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("splitShell(%q): %v", tc.in, err)
			continue
		}
		if len(got) != len(tc.want) {
			t.Errorf("splitShell(%q): got %v, want %v", tc.in, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("splitShell(%q)[%d] = %q, want %q", tc.in, i, got[i], tc.want[i])
			}
		}
	}
}

func TestAliasStore_RedactToken(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", "<unset>"},
		{"short", "***"},
		{"ff_longertoken_abc12345", "ff_l…2345"},
	}
	for _, tc := range cases {
		if got := redactToken(tc.in); got != tc.want {
			t.Errorf("redactToken(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
