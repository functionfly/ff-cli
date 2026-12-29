package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

func NewFCIValidateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Validate implant.yaml against the FCI schema",
		Long: `Validate that implant.yaml is well-formed and contains every required
field with the correct primitive type. No third-party validator is used —
checks are done by struct tags and simple type assertions on the parsed YAML.`,
		Example: `  ff fci validate`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFCIValidate()
		},
	}
	return cmd
}

func runFCIValidate() error {
	data, err := os.ReadFile("implant.yaml")
	if err != nil {
		return fmt.Errorf("read implant.yaml: %w — run `ff fci init` first", err)
	}

	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("parse implant.yaml: %w", err)
	}

	checks := []struct {
		field string
		want  string
	}{
		{"id", "string"},
		{"name", "string"},
		{"version", "string"},
		{"publisher", "string"},
		{"description", "string"},
		{"category", "string"},
		{"implements", "[]string"},
		{"entrypoint", "map"},
		{"authentication", "[]any"},
		{"permissions", "[]any"},
		{"events", "[]any"},
		{"workflows", "[]any"},
		{"intents", "[]any"},
		{"phases", "[]any"},
	}

	errors := []string{}
	warnings := []string{}
	for _, c := range checks {
		v, ok := raw[c.field]
		if !ok {
			errors = append(errors, fmt.Sprintf("missing required field: %s", c.field))
			continue
		}
		if !matchesType(v, c.want) {
			errors = append(errors, fmt.Sprintf("field %s has wrong type: expected %s", c.field, c.want))
		}
	}

	if v, ok := raw["version"].(string); ok && v != "" {
		if !isSemVer(v) {
			warnings = append(warnings, fmt.Sprintf("version %q is not strict semver", v))
		}
	}
	if v, ok := raw["id"].(string); ok {
		if strings.TrimSpace(v) == "" {
			errors = append(errors, "id must be non-empty")
		}
	}
	if e, ok := raw["entrypoint"].(map[string]any); ok {
		if _, ok := e["runtime"].(string); !ok {
			errors = append(errors, "entrypoint.runtime must be a string")
		}
		if _, ok := e["file"].(string); !ok {
			errors = append(errors, "entrypoint.file must be a string")
		}
	}

	result := map[string]any{
		"valid":    len(errors) == 0,
		"errors":   errors,
		"warnings": warnings,
		"id":       raw["id"],
		"version":  raw["version"],
	}

	if WantJSON() {
		out, _ := json.MarshalIndent(result, "", "  ")
		fmt.Println(string(out))
	} else {
		if len(errors) > 0 {
			fmt.Println("❌ Validation failed:")
			for _, e := range errors {
				fmt.Printf("  - %s\n", e)
			}
		} else {
			fmt.Println("✅ implant.yaml is valid")
		}
		if len(warnings) > 0 {
			fmt.Println("\nWarnings:")
			for _, w := range warnings {
				fmt.Printf("  - %s\n", w)
			}
		}
	}

	if len(errors) > 0 {
		return fmt.Errorf("%d validation error(s)", len(errors))
	}
	return nil
}

func matchesType(v any, want string) bool {
	switch want {
	case "string":
		_, ok := v.(string)
		return ok
	case "[]string":
		xs, ok := v.([]any)
		if !ok {
			return false
		}
		for _, x := range xs {
			if _, ok := x.(string); !ok {
				return false
			}
		}
		return true
	case "map":
		_, ok := v.(map[string]any)
		return ok
	case "[]any":
		_, ok := v.([]any)
		return ok
	}
	return false
}

func isSemVer(v string) bool {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		for _, r := range p {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}
