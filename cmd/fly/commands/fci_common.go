package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type fciManifest struct {
	ID          string                 `yaml:"id"`
	Name        string                 `yaml:"name"`
	Version     string                 `yaml:"version"`
	Publisher   string                 `yaml:"publisher"`
	Company     string                 `yaml:"company"`
	URL         string                 `yaml:"url"`
	Description string                 `yaml:"description"`
	Implements  []string               `yaml:"implements"`
	Category    string                 `yaml:"category"`
	Deprecated  bool                   `yaml:"deprecated"`
	Certifies   []string               `yaml:"certifies"`
	Entrypoint  map[string]interface{} `yaml:"entrypoint"`
	Build       map[string]interface{} `yaml:"build"`
	Changelog   string                 `yaml:"changelog"`
}

func loadFCIManifest(dir string) (*fciManifest, error) {
	path := filepath.Join(dir, "implant.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read implant.yaml: %w", err)
	}
	var m fciManifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse implant.yaml: %w", err)
	}
	return &m, nil
}

func slugFromID(id string) string {
	s := strings.ToLower(strings.TrimSpace(id))
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		case r == ' ' || r == '_' || r == '.':
			b.WriteRune('-')
		}
	}
	out := b.String()
	for strings.Contains(out, "--") {
		out = strings.ReplaceAll(out, "--", "-")
	}
	out = strings.Trim(out, "-")
	if out == "" {
		out = "implant"
	}
	return out
}

func defaultArtifactSlug() string {
	if m, err := loadFCIManifest("."); err == nil && m.ID != "" {
		return slugFromID(m.ID)
	}
	return "implant"
}

func fciTemplateRoot() string {
	if v := os.Getenv("FF_FCI_TEMPLATE_DIR"); v != "" {
		return v
	}
	candidates := []string{}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(cwd, "implants", ".fci", "templates", "implant"),
			filepath.Join(cwd, "..", "functionfly", "implants", ".fci", "templates", "implant"),
			filepath.Join(cwd, "..", "..", "functionfly", "implants", ".fci", "templates", "implant"),
			filepath.Join(cwd, "..", "ff-cli", "..", "functionfly", "implants", ".fci", "templates", "implant"),
		)
	}
	if exe, err := os.Executable(); err == nil {
		exe, _ := filepath.EvalSymlinks(exe)
		exeDir := filepath.Dir(exe)
		for i := 0; i < 6; i++ {
			base := exeDir
			for j := 0; j < i; j++ {
				base = filepath.Dir(base)
			}
			candidates = append(candidates, filepath.Join(base, "implants", ".fci", "templates", "implant"))
		}
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return filepath.Join("implants", ".fci", "templates", "implant")
}
