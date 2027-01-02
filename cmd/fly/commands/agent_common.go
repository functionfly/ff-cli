package commands

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// agentManifest mirrors the Cloud Agents manifest schema used by the orchestrator.
type agentManifest struct {
	Name         string               `json:"name" yaml:"name"`
	Version      string               `json:"version" yaml:"version"`
	Owner        string               `json:"owner" yaml:"owner"`
	Description  string               `json:"description,omitempty" yaml:"description,omitempty"`
	Runtime      agentRuntimeConfig   `json:"runtime" yaml:"runtime"`
	Memory       agentMemoryConfig    `json:"memory" yaml:"memory"`
	Knowledge    []string             `json:"knowledge,omitempty" yaml:"knowledge,omitempty"`
	Functions    []string             `json:"functions,omitempty" yaml:"functions,omitempty"`
	Permissions  []string             `json:"permissions,omitempty" yaml:"permissions,omitempty"`
	Schedule     *agentScheduleConfig `json:"schedule,omitempty" yaml:"schedule,omitempty"`
	API          *agentAPIConfig      `json:"api,omitempty" yaml:"api,omitempty"`
	Visibility   string               `json:"visibility,omitempty" yaml:"visibility,omitempty"`
	SystemPrompt string               `json:"system_prompt,omitempty" yaml:"system_prompt,omitempty"`
}

type agentRuntimeConfig struct {
	Model string `json:"model" yaml:"model"`
}

type agentMemoryConfig struct {
	Enabled bool `json:"enabled" yaml:"enabled"`
}

type agentScheduleConfig struct {
	Enabled  bool   `json:"enabled" yaml:"enabled"`
	Cron     string `json:"cron,omitempty" yaml:"cron,omitempty"`
	Interval string `json:"interval,omitempty" yaml:"interval,omitempty"`
}

type agentAPIConfig struct {
	Public bool `json:"public" yaml:"public"`
}

// agentIdentifier validates agt://owner/name per Cloud Agents spec §2.1.
var agentIdentifierRegex = regexp.MustCompile(`^agt://([a-z0-9]+)/([a-z0-9][a-z0-9-]{1,62}[a-z0-9])$`)

func isValidAgentIdentifier(addr string) bool {
	return agentIdentifierRegex.MatchString(addr)
}

func agentDirs() []string {
	return []string{"prompts", "flows", "functions", "knowledge", "policies", "schemas", "tests", "assets"}
}

func loadAgentManifest(path string) (*agentManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var m agentManifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &m, nil
}

func agentManifestValidationErrors(m *agentManifest) []string {
	var errs []string
	if m.Name == "" {
		errs = append(errs, "name is required")
	}
	if m.Version == "" {
		errs = append(errs, "version is required")
	} else if !isSemVer(strings.TrimPrefix(m.Version, "v")) {
		errs = append(errs, fmt.Sprintf("version %q is not valid semver", m.Version))
	}
	if m.Owner == "" {
		errs = append(errs, "owner is required (u/<username>, org/<slug>, or verified handle)")
	}
	for i, fx := range m.Functions {
		if !strings.HasPrefix(fx, "fx://") {
			errs = append(errs, fmt.Sprintf("functions[%d]: %q is not an fx:// URI", i, fx))
		}
	}
	return errs
}

func newAgentRequest(method, path string, body interface{}) (*http.Request, error) {
	base, err := apiBaseURL()
	if err != nil {
		return nil, err
	}
	url := strings.TrimRight(base, "/") + path
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, url, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

func doAgentRequest(req *http.Request) (*http.Response, error) {
	client := &http.Client{Timeout: 60 * time.Second}
	return client.Do(req)
}

func writeAgentError(w io.Writer, prefix string, resp *http.Response) {
	body, _ := io.ReadAll(resp.Body)
	fmt.Fprintf(w, "%s: HTTP %d — %s\n", prefix, resp.StatusCode, strings.TrimSpace(string(body)))
}

func agentScaffoldDirs(dir string) error {
	for _, sub := range agentDirs() {
		full := filepath.Join(dir, sub)
		if err := os.MkdirAll(full, 0o755); err != nil {
			return fmt.Errorf("mkdir %s: %w", full, err)
		}
	}
	return nil
}

func agentScaffoldManifest(dir string, name, owner, cronExpr string) error {
	if err := agentScaffoldDirs(dir); err != nil {
		return err
	}

	sched := agentScheduleConfig{}
	if cronExpr != "" {
		sched.Enabled = true
		sched.Cron = cronExpr
	}

	m := agentManifest{
		Name:         name,
		Version:      "0.1.0",
		Owner:        owner,
		Runtime:      agentRuntimeConfig{Model: "auto"},
		Memory:       agentMemoryConfig{Enabled: true},
		Permissions:  []string{"filesystem.read", "document.read"},
		Visibility:   "private",
		SystemPrompt: "You are a helpful cloud agent.",
	}
	if sched.Enabled {
		m.Schedule = &sched
	}

	out, err := yaml.Marshal(&m)
	if err != nil {
		return err
	}
	manifestPath := filepath.Join(dir, "agent.fn")
	if err := os.WriteFile(manifestPath, out, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", manifestPath, err)
	}

	promptsDir := filepath.Join(dir, "prompts")
	if err := os.WriteFile(filepath.Join(promptsDir, "system.md"),
		[]byte("# System Prompt\n\nYou are "+name+", a cloud agent.\n"), 0o644); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(dir, "README.md"),
		[]byte("# "+name+"\n\nReplace this README with agent documentation.\n"), 0o644); err != nil {
		return err
	}

	return nil
}

func buildAgentFFPKG(dir, outputPath string) error {
	m, err := loadAgentManifest(filepath.Join(dir, "agent.fn"))
	if err != nil {
		return err
	}
	if errs := agentManifestValidationErrors(m); len(errs) > 0 {
		return fmt.Errorf("manifest validation failed: %s", strings.Join(errs, "; "))
	}

	if outputPath == "" {
		outputPath = m.Name + ".ffpkg"
	}

	f, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	defer zw.Close()

	manifestData, err := os.ReadFile(filepath.Join(dir, "agent.fn"))
	if err != nil {
		return fmt.Errorf("read agent.fn: %w", err)
	}
	if err := writeAgentZipEntry(zw, "agent.fn", manifestData); err != nil {
		return err
	}

	for _, sub := range agentDirs() {
		full := filepath.Join(dir, sub)
		if _, err := os.Stat(full); os.IsNotExist(err) {
			continue
		}
		entries, err := os.ReadDir(full)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			filePath := filepath.Join(full, entry.Name())
			data, err := os.ReadFile(filePath)
			if err != nil {
				return fmt.Errorf("read %s: %w", filePath, err)
			}
			relPath := filepath.ToSlash(filepath.Join(sub, entry.Name()))
			if err := writeAgentZipEntry(zw, relPath, data); err != nil {
				return err
			}
		}
	}

	packageManifest := map[string]interface{}{
		"name":       m.Name,
		"version":    m.Version,
		"owner":      m.Owner,
		"created_at": time.Now().UTC().Format(time.RFC3339),
	}
	pkgBytes, _ := json.Marshal(packageManifest)
	if err := writeAgentZipEntry(zw, "package.ffpkg.json", pkgBytes); err != nil {
		return err
	}

	return nil
}

func writeAgentZipEntry(zw *zip.Writer, name string, data []byte) error {
	header := &zip.FileHeader{
		Name:   name,
		Method: zip.Deflate,
	}
	header.Modified = time.Now()
	w, err := zw.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}
