package commands

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/childenv"
)

func NewFCITestCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "test",
		Short: "Run implant tests under tests/",
		Long: `Run the implant's test suite. Discovers any *.test.ts files under
tests/ and invokes the project's npm test script (preferred) or
falls back to ` + "`node --test`" + ` directly.`,
		Example: `  ff fci test
  ff fci test --dir ./integration`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if dir == "" {
				dir = "tests"
			}
			return runFCITest(dir)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "tests", "Directory containing test files")
	return cmd
}

func runFCITest(dir string) error {
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("test directory %q not found", dir)
	}

	if hasPackageScript("test") {
		npm := exec.CommandContext(context.Background(), "npm", "test", "--silent")
		npm.Env = childenv.Env()
		npm.Dir = "."
		npm.Stdout = os.Stdout
		npm.Stderr = os.Stderr
		npm.Stdin = os.Stdin
		if err := npm.Run(); err != nil {
			return fmt.Errorf("npm test failed: %w", err)
		}
		fmt.Println("✅ All tests passed")
		return nil
	}

	if _, err := exec.LookPath("node"); err != nil {
		return fmt.Errorf("no package.json test script and `node` not on PATH")
	}

	files, err := filepath.Glob(filepath.Join(dir, "*.test.ts"))
	if err != nil {
		return fmt.Errorf("glob: %w", err)
	}
	if len(files) == 0 {
		fmt.Printf("No tests found in %s\n", dir)
		return nil
	}

	args := append([]string{"--test"}, files...)
	node := exec.CommandContext(context.Background(), "node", args...)
	node.Env = childenv.Env()
	node.Stdout = os.Stdout
	node.Stderr = os.Stderr
	node.Stdin = os.Stdin
	if err := node.Run(); err != nil {
		return fmt.Errorf("node --test failed: %w", err)
	}
	fmt.Println("✅ All tests passed")
	return nil
}

func hasPackageScript(name string) bool {
	data, err := os.ReadFile("package.json")
	if err != nil {
		return false
	}
	scriptKey := fmt.Sprintf("\"%s\"", name)
	idx := indexOf(string(data), scriptKey)
	if idx < 0 {
		return false
	}
	rest := string(data)[idx+len(scriptKey):]
	end := 0
	for end < len(rest) && rest[end] != ',' && rest[end] != '}' {
		end++
	}
	stripped := trimAll(rest[:end])
	return stripped != "null" && stripped != ""
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func trimAll(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r' || s[start] == ':') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	if start < end && s[start] == '"' && s[end-1] == '"' {
		start++
		end--
	}
	return s[start:end]
}
