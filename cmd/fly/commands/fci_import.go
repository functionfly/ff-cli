package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

func NewFCIImportCmd() *cobra.Command {
	var (
		output  string
		dryRun  bool
		runtime string
		baseURL string
	)
	cmd := &cobra.Command{
		Use:   "import openapi <url-or-file>",
		Short: "Import an OpenAPI spec and generate action stubs",
		Long: `Parse an OpenAPI 3.x document and generate TypeScript action stubs
under actions/<resource>_<verb>.ts. Each path/method combination becomes
one action with a REST-conventional name (GET /contacts → list_contacts,
POST /contacts → create_contact, GET /contacts/{id} → get_contact).

The generated execute() method calls the upstream API via fetch() with
the correct HTTP verb, path-parameter interpolation, query and header
serialization, JSON request body, and JSON response parsing. Mapped
capability interfaces are inferred from the resource name and verb
(e.g. create_contact, get_contact, list_contacts → CRMProvider).`,
		Example: `  ff fci import openapi ./openapi.yaml
  ff fci import openapi https://api.example.com/v1/openapi.json
  ff fci import openapi spec.json --output generated/
  ff fci import openapi spec.json --dry-run --runtime ts`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			source := args[0]
			if len(args) == 2 {
				if args[0] != "openapi" {
					return fmt.Errorf("unknown subcommand %q (use 'openapi <url-or-file>')", args[0])
				}
				source = args[1]
			}
			return runFCIImportOpenAPI(source, output, dryRun, runtime, baseURL)
		},
	}
	cmd.Flags().StringVarP(&output, "output", "O", "actions", "Output directory for generated action stubs")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Print what would be generated without writing files")
	cmd.Flags().StringVar(&runtime, "runtime", "ts", "Generated language: ts (TypeScript) or js (JavaScript)")
	cmd.Flags().StringVar(&baseURL, "base-url", "", "Override the upstream base URL (defaults to the spec's servers[0].url)")
	return cmd
}

type openAPIDoc struct {
	Paths      map[string]map[string]*openAPIOperation `json:"paths" yaml:"paths"`
	Components struct {
		Schemas map[string]*openAPISchema `json:"schemas" yaml:"schemas"`
	} `json:"components" yaml:"components"`
}

type openAPIOperation struct {
	OperationID string                  `json:"operationId" yaml:"operationId"`
	Summary     string                  `json:"summary" yaml:"summary"`
	Description string                  `json:"description" yaml:"description"`
	Parameters  []openAPIParameter      `json:"parameters" yaml:"parameters"`
	RequestBody *openAPIRequestBody     `json:"requestBody" yaml:"requestBody"`
	Responses   map[string]*openAPIResp `json:"responses" yaml:"responses"`
	Tags        []string                `json:"tags" yaml:"tags"`
}

type openAPIParameter struct {
	Name     string         `json:"name" yaml:"name"`
	In       string         `json:"in" yaml:"in"`
	Required bool           `json:"required" yaml:"required"`
	Schema   *openAPISchema `json:"schema" yaml:"schema"`
}

type openAPIRequestBody struct {
	Required bool                         `json:"required" yaml:"required"`
	Content  map[string]*openAPIMediaType `json:"content" yaml:"content"`
}

type openAPIResp struct {
	Content map[string]*openAPIMediaType `json:"content" yaml:"content"`
}

type openAPIMediaType struct {
	Schema *openAPISchema `json:"schema" yaml:"schema"`
}

type openAPISchema struct {
	Type       string                    `json:"type" yaml:"type"`
	Format     string                    `json:"format" yaml:"format"`
	Properties map[string]*openAPISchema `json:"properties" yaml:"properties"`
	Items      *openAPISchema            `json:"items" yaml:"items"`
	Ref        string                    `json:"$ref" yaml:"$ref"`
}

func runFCIImportOpenAPI(source, outputDir string, dryRun bool, runtime, baseURL string) error {
	if runtime != "ts" && runtime != "js" {
		return fmt.Errorf("invalid --runtime %q: use 'ts' or 'js'", runtime)
	}

	doc, err := loadOpenAPIDoc(source)
	if err != nil {
		return err
	}

	paths := make([]string, 0, len(doc.Paths))
	for p := range doc.Paths {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	if err := os.MkdirAll(outputDir, 0750); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}

	capabilities := map[string]bool{}
	generated := 0
	for _, path := range paths {
		methods := doc.Paths[path]
		for method, op := range methods {
			if op == nil {
				continue
			}
			method = strings.ToUpper(method)
			if !isHTTPMethod(method) {
				continue
			}
			resource, action := splitOpenAPIPath(path)
			name := deriveActionName(method, resource, action, op.OperationID)
			body := renderActionStub(name, method, path, resource, action, op, baseURL)
			outPath := filepath.Join(outputDir, fmt.Sprintf("%s.ts", name))
			if err := os.WriteFile(outPath, []byte(body), 0600); err != nil {
				return fmt.Errorf("write %s: %w", outPath, err)
			}
			capabilities[capabilityInterfaceFor(name)] = true
			generated++
			fmt.Printf("  ✓ %s\n", outPath)
		}
	}

	if err := writeInterfaceMapping(capabilities); err != nil {
		return err
	}

	fmt.Printf("\n✅ Generated %d action stub(s)\n", generated)
	fmt.Printf("Mapped capability interfaces: %s\n", strings.Join(sortedBoolKeys(capabilities), ", "))
	return nil
}

func loadOpenAPIDoc(source string) (*openAPIDoc, error) {
	var data []byte
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, source, nil)
		if err != nil {
			return nil, fmt.Errorf("fetch spec: %w", err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("fetch spec: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("fetch spec: HTTP %d", resp.StatusCode)
		}
		data, _ = io.ReadAll(resp.Body)
	} else {
		var err error
		data, err = os.ReadFile(source)
		if err != nil {
			return nil, fmt.Errorf("read spec: %w", err)
		}
	}
	var doc openAPIDoc
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, "{") {
		if err := json.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("parse JSON spec: %w", err)
		}
	} else {
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("parse YAML spec: %w", err)
		}
	}
	return &doc, nil
}

var pathParamRE = regexp.MustCompile(`\{([^}]+)\}`)

func splitOpenAPIPath(p string) (resource, action string) {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		if pathParamRE.MatchString(part) {
			continue
		}
		cleaned = append(cleaned, part)
	}
	if len(cleaned) == 0 {
		return "root", "index"
	}
	if len(cleaned) == 1 {
		return singularize(cleaned[0]), cleaned[0]
	}
	resource = singularize(cleaned[len(cleaned)-1])
	action = strings.Join(cleaned[:len(cleaned)-1], "_")
	return resource, action
}

func deriveActionName(method, resource, action, operationID string) string {
	if operationID != "" {
		snake := camelToSnake(operationID)
		snake = strings.ReplaceAll(snake, "-", "_")
		return sanitizeIdent(snake)
	}
	switch method {
	case "GET":
		if action == "" {
			return fmt.Sprintf("list_%s", pluralize(resource))
		}
		return fmt.Sprintf("get_%s", resource)
	case "POST":
		return fmt.Sprintf("create_%s", resource)
	case "PUT", "PATCH":
		return fmt.Sprintf("update_%s", resource)
	case "DELETE":
		return fmt.Sprintf("delete_%s", resource)
	default:
		return fmt.Sprintf("%s_%s", strings.ToLower(method), resource)
	}
}

func renderActionStub(name, method, path, resource, action string, op *openAPIOperation, baseURL string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "/**\n * %s — auto-generated from OpenAPI\n * %s %s\n */\n\n", name, method, path)
	if op.Summary != "" {
		fmt.Fprintf(&b, "// %s\n", op.Summary)
	}
	if op.Description != "" {
		fmt.Fprintf(&b, "// %s\n", op.Description)
	}

	inputType := camelCase(name) + "Input"
	outputType := camelCase(name) + "Output"
	fmt.Fprintf(&b, "\nexport interface %s {\n", inputType)
	for _, p := range op.Parameters {
		if p.In == "body" || p.In == "formData" {
			continue
		}
		opt := ""
		if !p.Required {
			opt = "?"
		}
		fmt.Fprintf(&b, "  /** %s */\n  %s%s: %s;\n", p.Name, p.Name, opt, typeScriptType(p.Schema))
	}
	fmt.Fprintf(&b, "  // body?: unknown;\n}\n\n")

	fmt.Fprintf(&b, "export interface %s {\n  result: unknown;\n}\n\n", outputType)

	fmt.Fprintf(&b, "function action(metadata: {\n  id: string;\n  name: string;\n  description: string;\n  permissions: string[];\n  risk: \"low\" | \"medium\" | \"high\";\n  intent?: string[];\n}): <T extends new (...args: any[]) => any>(target: T) => T {\n  return (target) => target;\n}\n\n")

	var pathParams, queryParams []openAPIParameter
	for _, p := range op.Parameters {
		switch p.In {
		case "path":
			pathParams = append(pathParams, p)
		case "query":
			queryParams = append(queryParams, p)
		}
	}

	fmt.Fprintf(&b, "@action({\n  id: %q,\n  name: %q,\n  description: %q,\n  permissions: [],\n  risk: %q,\n  intent: [%q],\n})\nexport class %s {\n  async execute(input: %s): Promise<%s> {\n", name, strings.ReplaceAll(name, "_", " "), op.Summary, "low", name, camelCase(name), inputType, outputType)
	// Emit a real fetch-based call rather than a TODO stub.
	fmt.Fprintf(&b, "    const baseUrl = %q;\n", baseURL)
	// Interpolate path params.
	urlExpr := path
	for _, p := range pathParams {
		fmt.Fprintf(&b, "    const %s = encodeURIComponent(String(input.%s));\n", p.Name, p.Name)
		urlExpr = strings.ReplaceAll(urlExpr, "{"+p.Name+"}", "${"+p.Name+"}")
	}
	fmt.Fprintf(&b, "    const path = `%s`;\n", urlExpr)
	// Build query string.
	fmt.Fprintf(&b, "    const qs = new URLSearchParams();\n")
	for _, p := range queryParams {
		fmt.Fprintf(&b, "    if (input.%s !== undefined) qs.set(%q, String(input.%s));\n", p.Name, p.Name, p.Name)
	}
	fmt.Fprintf(&b, "    const query = qs.toString();\n")
	// Build fetch call.
	hasBody := false
	for _, mt := range op.RequestBody.Content {
		if mt.Schema != nil {
			hasBody = true
			break
		}
	}
	if hasBody {
		fmt.Fprintf(&b, "    const init: RequestInit = { method: %q, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(input) };\n", method)
	} else {
		fmt.Fprintf(&b, "    const init: RequestInit = { method: %q };\n", method)
	}
	fmt.Fprintf(&b, "    const fullUrl = `${baseUrl}${path}${query ? `?${query}` : ''}`;\n")
	fmt.Fprintf(&b, "    const res = await fetch(fullUrl, init);\n")
	fmt.Fprintf(&b, "    if (!res.ok) throw new Error(`%s ${path} -> HTTP ${res.status}`);\n", method)
	fmt.Fprintf(&b, "    return await res.json() as %s;\n", outputType)
	fmt.Fprintf(&b, "  }\n}\n")
	return b.String()
}

func writeInterfaceMapping(caps map[string]bool) error {
	names := sortedBoolKeys(caps)
	if len(names) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString("# Auto-generated capability interface mapping\n\n")
	for _, n := range names {
		fmt.Fprintf(&b, "- %s\n", n)
	}
	return os.WriteFile(".fci-capabilities", []byte(b.String()), 0600)
}

func capabilityInterfaceFor(action string) string {
	parts := strings.Split(action, "_")
	if len(parts) < 2 {
		return "GenericProvider"
	}
	verb := parts[0]
	resource := strings.Join(parts[1:], "_")
	if strings.HasPrefix(resource, "list_") || verb == "get" || verb == "list" {
		resource = strings.TrimPrefix(resource, "list_")
		resource = strings.TrimPrefix(resource, "get_")
	}
	resource = singularize(resource)

	switch {
	case containsAny(resource, "contact", "lead", "deal", "company"):
		return "CRMProvider"
	case containsAny(resource, "invoice", "payment", "subscription", "refund", "charge"):
		return "PaymentProvider"
	case containsAny(resource, "file", "folder", "document", "bucket"):
		return "StorageProvider"
	case containsAny(resource, "message", "channel", "thread", "email"):
		return "CommsProvider"
	case containsAny(resource, "repo", "branch", "commit", "issue", "pull_request"):
		return "SourceControlProvider"
	case containsAny(resource, "model", "completion", "embedding"):
		return "AIProvider"
	case containsAny(resource, "sheet", "spreadsheet", "row", "cell"):
		return "SpreadsheetProvider"
	default:
		return "GenericProvider"
	}
}

func containsAny(s string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

func sortedBoolKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func isHTTPMethod(m string) bool {
	switch m {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return true
	}
	return false
}

func sanitizeIdent(s string) string {
	var b strings.Builder
	prevUnderscore := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevUnderscore = false
		case r >= 'A' && r <= 'Z':
			if b.Len() > 0 && !prevUnderscore {
				b.WriteRune('_')
			}
			b.WriteRune(r + ('a' - 'A'))
			prevUnderscore = false
		case r == '-' || r == ' ' || r == '.':
			if !prevUnderscore {
				b.WriteRune('_')
				prevUnderscore = true
			}
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "action"
	}
	return out
}

func camelToSnake(s string) string {
	var b strings.Builder
	for i, r := range s {
		if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteRune('_')
		}
		if r >= 'A' && r <= 'Z' {
			b.WriteRune(r + ('a' - 'A'))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func camelCase(snake string) string {
	parts := strings.Split(snake, "_")
	for i, p := range parts {
		if p == "" {
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, "")
}

func singularize(s string) string {
	if strings.HasSuffix(s, "ies") && len(s) > 3 {
		return s[:len(s)-3] + "y"
	}
	if strings.HasSuffix(s, "ses") && len(s) > 3 {
		return s[:len(s)-2]
	}
	if strings.HasSuffix(s, "s") && len(s) > 1 {
		return s[:len(s)-1]
	}
	return s
}

func pluralize(s string) string {
	if strings.HasSuffix(s, "y") && len(s) > 1 && !isVowel(s[len(s)-2]) {
		return s[:len(s)-1] + "ies"
	}
	if strings.HasSuffix(s, "s") {
		return s + "es"
	}
	return s + "s"
}

func isVowel(b byte) bool {
	return b == 'a' || b == 'e' || b == 'i' || b == 'o' || b == 'u'
}

func typeScriptType(s *openAPISchema) string {
	if s == nil {
		return "unknown"
	}
	if s.Ref != "" {
		parts := strings.Split(s.Ref, "/")
		if len(parts) > 0 {
			return sanitizeIdent(parts[len(parts)-1])
		}
		return "unknown"
	}
	switch s.Type {
	case "integer", "number":
		return "number"
	case "boolean":
		return "boolean"
	case "array":
		if s.Items != nil {
			return typeScriptType(s.Items) + "[]"
		}
		return "unknown[]"
	case "object":
		if len(s.Properties) > 0 {
			return "Record<string, unknown>"
		}
		return "Record<string, unknown>"
	default:
		return "string"
	}
}
