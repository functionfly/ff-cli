package commands

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

func NewFCIInitCmd() *cobra.Command {
	var (
		category string
		auth     string
		baseURL  string
		openAPI  string
		force    bool
		noPrompt bool
	)
	cmd := &cobra.Command{
		Use:   "init <name>",
		Short: "Scaffold a new capability implant",
		Long: `Interactive wizard to scaffold a new FunctionFly Capability Implant.

Creates an implant.yaml, tsconfig.json, package.json, CHANGELOG.md, and the
runtime/, auth/, actions/, workflows/, ai/, schemas/, and tests/ directory
tree under a new project directory.`,
		Example: `  ff fci init my-crm
  ff fci init stripe-payments --category Payments --auth oauth2 --base-url https://api.stripe.com
  ff fci init notion-sync --openapi https://www.notion.so/api/v1/openapi.json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := ""
			if len(args) > 0 {
				name = args[0]
			}
			return runFCIInit(name, fciInitOpts{
				Category: category,
				Auth:     auth,
				BaseURL:  baseURL,
				OpenAPI:  openAPI,
				Force:    force,
				NoPrompt: noPrompt,
			})
		},
	}
	cmd.Flags().StringVar(&category, "category", "", "Capability category (CRM, Payments, Storage, Comms, Custom, …)")
	cmd.Flags().StringVar(&auth, "auth", "", "Authentication kind (none, api-key, oauth2)")
	cmd.Flags().StringVar(&baseURL, "base-url", "", "Provider base URL")
	cmd.Flags().StringVar(&openAPI, "openapi", "", "Path or URL to an OpenAPI spec to import after scaffolding")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "Overwrite existing directory")
	cmd.Flags().BoolVar(&noPrompt, "no-prompt", false, "Use defaults for any unset flag (non-interactive)")
	return cmd
}

type fciInitOpts struct {
	Category string
	Auth     string
	BaseURL  string
	OpenAPI  string
	Force    bool
	NoPrompt bool
}

func runFCIInit(name string, opts fciInitOpts) error {
	if name == "" {
		if opts.NoPrompt || !IsInteractive() {
			return fmt.Errorf("implant name is required\n   → Usage: ff fci init <name>")
		}
		name = Prompt("Implant name (kebab-case)", "my-implant")
	}
	if !isValidImplantName(name) {
		return fmt.Errorf("invalid implant name %q — use lowercase letters, digits, and hyphens; 1–63 chars", name)
	}
	slug := slugFromID(name)
	id := strings.ReplaceAll(strings.ToLower(name), "_", "-")

	opts.Category = promptOrDefault(opts.Category, "Capability category", []string{"Custom", "CRM", "Payments", "Storage", "Comms", "Productivity", "DevTools", "AI"}, "Custom", opts.NoPrompt)
	opts.Auth = promptOrDefault(opts.Auth, "Authentication", []string{"oauth2", "api-key", "none"}, "oauth2", opts.NoPrompt)
	opts.BaseURL = promptOrDefault(opts.BaseURL, "Provider base URL", nil, "https://api.example.com", opts.NoPrompt)
	opts.OpenAPI = promptOrDefault(opts.OpenAPI, "Import OpenAPI spec now? (path/URL or leave blank)", nil, "", opts.NoPrompt)

	cleaned := filepath.Clean(name)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return fmt.Errorf("invalid implant name: %q", name)
	}
	if filepath.IsAbs(cleaned) {
		return fmt.Errorf("implant name must be a relative path")
	}
	projectDir := filepath.Join(".", name)
	if _, err := os.Stat(projectDir); err == nil && !opts.Force {
		return fmt.Errorf("directory %q already exists — use --force to overwrite", projectDir)
	}
	if err := os.MkdirAll(projectDir, 0750); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}

	files, err := renderFCITemplates(name, id, slug, opts)
	if err != nil {
		return fmt.Errorf("render templates: %w", err)
	}
	if err := writeFCIProject(projectDir, files); err != nil {
		return err
	}

	fmt.Printf("\n✅ Created %s/\n\n", name)
	fmt.Println("Next steps:")
	fmt.Printf("  cd %s\n", name)
	fmt.Println("  bun install")
	if opts.OpenAPI != "" {
		fmt.Printf("  ff fci import openapi %s\n", opts.OpenAPI)
	}
	fmt.Println("  ff fci validate")
	fmt.Println("  ff fci build")
	fmt.Println("  ff fci test")
	fmt.Println("  ff fci sign")
	fmt.Println("  ff fci publish")
	return nil
}

func isValidImplantName(s string) bool {
	if s == "" || len(s) > 63 {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '-':
			if i == 0 || i == len(s)-1 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func promptOrDefault(value, label string, options []string, def string, noPrompt bool) string {
	if value != "" {
		return value
	}
	if noPrompt || !IsInteractive() {
		return def
	}
	if len(options) > 0 {
		return PromptSelect(label, options, def)
	}
	return Prompt(label, def)
}

type fciFile struct {
	path    string
	content string
}

func renderFCITemplates(name, id, slug string, opts fciInitOpts) ([]fciFile, error) {
	vars := map[string]string{
		"name":        name,
		"id":          id,
		"slug":        slug,
		"publisher":   "user",
		"company":     "",
		"url":         "",
		"description": fmt.Sprintf("%s capability implant", name),
		"category":    opts.Category,
	}
	tplRoot := fciTemplateRoot()

	type entry struct {
		rel      string
		template string
		rename   map[string]string
	}
	entries := []entry{
		{"implant.yaml", "implant.yaml", nil},
		{"CHANGELOG.md", "CHANGELOG.md", nil},
		{"tsconfig.json", "tsconfig.json", nil},
		{"package.json", "package.json", nil},
		{"runtime/bootstrap.ts", "runtime/bootstrap.ts", nil},
		{"runtime/context.ts", "runtime/context.ts", nil},
		{"runtime/middleware.ts", "runtime/middleware.ts", nil},
		{"runtime/registry.ts", "runtime/registry.ts", nil},
		{"auth/oauth.ts", "auth/oauth.ts", nil},
		{"actions/example.ts", "actions/example.ts", nil},
		{"workflows/.gitkeep.ts", "workflows/.gitkeep.ts", nil},
		{"ai/.gitkeep.ts", "ai/.gitkeep.ts", nil},
		{"schemas/.gitkeep.ts", "schemas/.gitkeep.ts", nil},
		{"tests/example.test.ts", "tests/example.test.ts", nil},
	}

	files := make([]fciFile, 0, len(entries))
	for _, e := range entries {
		tplPath := filepath.Join(tplRoot, e.template)
		raw, err := os.ReadFile(tplPath)
		if err != nil {
			return nil, fmt.Errorf("read template %s: %w", tplPath, err)
		}
		content := renderTemplate(string(raw), vars)
		files = append(files, fciFile{path: e.rel, content: content})
	}
	return files, nil
}

func renderTemplate(tpl string, vars map[string]string) string {
	scanner := bufio.NewScanner(strings.NewReader(tpl))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var out strings.Builder
	for scanner.Scan() {
		line := scanner.Text()
		for k, v := range vars {
			line = strings.ReplaceAll(line, "{{"+k+"}}", v)
		}
		out.WriteString(line)
		out.WriteString("\n")
	}
	return strings.TrimRight(out.String(), "\n") + "\n"
}

func writeFCIProject(projectDir string, files []fciFile) error {
	for _, f := range files {
		full := filepath.Join(projectDir, f.path)
		if err := os.MkdirAll(filepath.Dir(full), 0750); err != nil {
			return fmt.Errorf("mkdir %s: %w", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte(f.content), 0600); err != nil {
			return fmt.Errorf("write %s: %w", full, err)
		}
		fmt.Printf("  ✓ %s\n", filepath.Join(filepath.Base(projectDir), f.path))
	}
	return nil
}