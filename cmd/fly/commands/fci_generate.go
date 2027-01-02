package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

func NewFCIGenerateCmd() *cobra.Command {
	var (
		description string
		outputDir   string
		category    string
		dryRun      bool
	)
	cmd := &cobra.Command{
		Use:   "generate",
		Short: "AI-generate an implant from a natural-language description",
		Long: `Call the FlyMind AI service to scaffold an implant from a
natural-language description. The description is POSTed to
<ai-url>/api/ml/implant/generate and the response is unpacked into the
current directory (or --output).

AI URL defaults to http://localhost:8081; override with FF_AI_URL.`,
		Example: `  ff fci generate --description "Stripe payments integration"
  ff fci generate --description "Notion sync" --category Productivity --output ./notion-sync
  ff fci generate --description "Slack notifications" --dry-run`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if description == "" {
				return fmt.Errorf("--description is required")
			}
			return runFCIGenerate(description, outputDir, category, dryRun)
		},
	}
	cmd.Flags().StringVar(&description, "description", "", "Natural-language description of the implant")
	cmd.Flags().StringVar(&outputDir, "output", ".", "Output directory for generated files")
	cmd.Flags().StringVar(&category, "category", "Custom", "Capability category hint")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Print the AI response without writing files")
	return cmd
}

func runFCIGenerate(description, outputDir, category string, dryRun bool) error {
	aiURL := strings.TrimRight(os.Getenv("FF_AI_URL"), "/")
	if aiURL == "" {
		aiURL = "http://localhost:8081"
	}
	endpoint := aiURL + "/api/ml/implant/generate"

	payload := map[string]any{
		"description": description,
		"category":    category,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("call AI service: %w — is FlyMind running on %s?", err, aiURL)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("call AI service: %w — is FlyMind running on %s?", err, aiURL)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("AI service returned %d: %s", resp.StatusCode, string(respBody))
	}

	var generated struct {
		Files []struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		} `json:"files"`
		Manifest map[string]any `json:"manifest"`
	}
	if err := json.Unmarshal(respBody, &generated); err != nil {
		return fmt.Errorf("decode response: %w — body: %s", err, string(respBody))
	}

	if WantJSON() {
		out, _ := json.MarshalIndent(generated, "", "  ")
		fmt.Println(string(out))
		return nil
	}

	if dryRun {
		fmt.Printf("Would write %d file(s) into %s\n", len(generated.Files), outputDir)
		for _, f := range generated.Files {
			fmt.Printf("  - %s (%d bytes)\n", f.Path, len(f.Content))
		}
		return nil
	}

	if err := os.MkdirAll(outputDir, 0750); err != nil {
		return fmt.Errorf("mkdir output: %w", err)
	}

	written := 0
	for _, f := range generated.Files {
		full := joinOutputPath(outputDir, f.Path)
		if err := os.MkdirAll(dirOf(full), 0750); err != nil {
			return fmt.Errorf("mkdir %s: %w", dirOf(full), err)
		}
		if err := os.WriteFile(full, []byte(f.Content), 0600); err != nil {
			return fmt.Errorf("write %s: %w", full, err)
		}
		written++
		fmt.Printf("  ✓ %s\n", full)
	}
	fmt.Printf("\n✅ Generated %d file(s) into %s\n", written, outputDir)
	fmt.Println("Next steps:")
	fmt.Println("  ff fci validate")
	fmt.Println("  ff fci build")
	fmt.Println("  ff fci test")
	return nil
}

func joinOutputPath(root, rel string) string {
	if strings.HasPrefix(rel, "/") {
		return root + rel
	}
	return root + "/" + rel
}

func dirOf(p string) string {
	idx := strings.LastIndex(p, "/")
	if idx < 0 {
		return "."
	}
	return p[:idx]
}
