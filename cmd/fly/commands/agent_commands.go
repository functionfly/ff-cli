package commands

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

func NewAgentInitCmd() *cobra.Command {
	var (
		owner    string
		cron     string
		noPrompt bool
		force    bool
	)
	cmd := &cobra.Command{
		Use:   "init [name]",
		Short: "Scaffold a new Cloud Agent project",
		Long: `Scaffold a new Cloud Agent project directory containing agent.fn,
prompts/, flows/, functions/, knowledge/, policies/, schemas/, tests/, and
assets/. Defaults are provided; pass --no-prompt for non-interactive use.`,
		Example: `  ff agent init my-agent
  ff agent init support --owner org/acme --cron "0 9 * * *" --no-prompt`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := ""
			if len(args) > 0 {
				name = args[0]
			}
			return runAgentInit(name, agentInitOpts{
				Owner: owner, Cron: cron, NoPrompt: noPrompt, Force: force,
			})
		},
	}
	cmd.Flags().StringVar(&owner, "owner", "", "Agent owner: u/<username>, org/<slug>, or verified handle")
	cmd.Flags().StringVar(&cron, "cron", "", "Optional default cron expression (5-field)")
	cmd.Flags().BoolVar(&force, "force", false, "Overwrite existing directory")
	cmd.Flags().BoolVar(&noPrompt, "no-prompt", false, "Use defaults for any unset flag (non-interactive)")
	return cmd
}

type agentInitOpts struct {
	Owner    string
	Cron     string
	NoPrompt bool
	Force    bool
}

func runAgentInit(name string, opts agentInitOpts) error {
	if name == "" {
		if opts.NoPrompt || !IsInteractive() {
			return fmt.Errorf("agent name is required\n   → Usage: ff agent init <name>")
		}
		name = Prompt("Agent name (kebab-case)", "my-agent")
	}
	if !isValidImplantName(name) {
		return fmt.Errorf("invalid agent name %q — use lowercase letters, digits, and hyphens; 1–63 chars", name)
	}

	if opts.Owner == "" {
		if opts.NoPrompt || !IsInteractive() {
			return fmt.Errorf("--owner is required in non-interactive mode (e.g. --owner u/me or --owner org/acme)")
		}
		opts.Owner = Prompt("Owner (u/<username> or org/<slug>)", "u/me")
	}

	if _, err := os.Stat(name); err == nil {
		if !opts.Force {
			if opts.NoPrompt || !IsInteractive() {
				return fmt.Errorf("directory %q already exists — pass --force to overwrite", name)
			}
			if !PromptConfirm(fmt.Sprintf("Directory %q exists. Overwrite?", name), false) {
				return fmt.Errorf("aborted")
			}
		}
	}

	if err := agentScaffoldManifest(name, name, opts.Owner, opts.Cron); err != nil {
		return err
	}

	fmt.Printf("✅ Scaffolded Cloud Agent at %s/\n", name)
	fmt.Println("Next steps:")
	fmt.Printf("  1. cd %s && edit agent.fn\n", name)
	fmt.Println("  2. ff agent validate")
	fmt.Println("  3. ff agent build")
	fmt.Println("  4. ff agent deploy")
	return nil
}

func NewAgentValidateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Validate agent.fn against the Cloud Agents schema",
		Long: `Validate that agent.fn is well-formed: required fields, valid
semver version, owner format, fx:// URIs in functions[].`,
		Example: `  ff agent validate`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgentValidate()
		},
	}
	return cmd
}

func runAgentValidate() error {
	m, err := loadAgentManifest("agent.fn")
	if err != nil {
		return err
	}
	errs := agentManifestValidationErrors(m)
	result := map[string]interface{}{
		"valid":   len(errs) == 0,
		"errors":  errs,
		"name":    m.Name,
		"version": m.Version,
		"owner":   m.Owner,
	}
	if WantJSON() {
		out, _ := json.MarshalIndent(result, "", "  ")
		fmt.Println(string(out))
	} else {
		if len(errs) > 0 {
			fmt.Println("❌ Validation failed:")
			for _, e := range errs {
				fmt.Printf("  - %s\n", e)
			}
		} else {
			fmt.Printf("✅ agent.fn is valid (name=%s version=%s owner=%s)\n", m.Name, m.Version, m.Owner)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%d validation error(s)", len(errs))
	}
	return nil
}

func NewAgentBuildCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "build",
		Short: "Build a signed .ffpkg from the current agent project",
		Example: `  ff agent build
  ff agent build --output my-agent.ffpkg`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgentBuild(output)
		},
	}
	cmd.Flags().StringVarP(&output, "output", "O", "", "Output .ffpkg path (default: <name>.ffpkg)")
	return cmd
}

func runAgentBuild(output string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	if output == "" {
		m, err := loadAgentManifest(filepath.Join(cwd, "agent.fn"))
		if err != nil {
			return err
		}
		output = m.Name + ".ffpkg"
	}
	if err := buildAgentFFPKG(cwd, output); err != nil {
		return err
	}
	fmt.Printf("✅ Built %s\n", output)
	return nil
}

func NewAgentDeployCmd() *cobra.Command {
	var ffpkg string
	cmd := &cobra.Command{
		Use:   "deploy",
		Short: "Upload + deploy a .ffpkg to the orchestrator",
		Long: `Upload the built .ffpkg to the orchestrator and transition the
agent through provisioning → sleeping. The new version becomes the active
version on next sleep cycle.`,
		Example: `  ff agent deploy
  ff agent deploy --ffpkg ./build/my-agent.ffpkg`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgentDeploy(ffpkg)
		},
	}
	cmd.Flags().StringVar(&ffpkg, "ffpkg", "", "Path to .ffpkg (default: ./<name>.ffpkg)")
	return cmd
}

func runAgentDeploy(ffpkg string) error {
	if ffpkg == "" {
		m, err := loadAgentManifest("agent.fn")
		if err != nil {
			return err
		}
		ffpkg = m.Name + ".ffpkg"
	}

	data, err := os.ReadFile(ffpkg)
	if err != nil {
		return fmt.Errorf("read %s: %w", ffpkg, err)
	}

	req, err := newAgentRequest("POST", "/v1/agents", bytesReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/zip")

	resp, err := doAgentRequest(req)
	if err != nil {
		return fmt.Errorf("deploy: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		writeAgentError(os.Stderr, "deploy", resp)
		return fmt.Errorf("deploy failed (HTTP %d)", resp.StatusCode)
	}

	var result struct {
		Address string `json:"address"`
		State   string `json:"state"`
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return fmt.Errorf("decode: %w", err)
	}

	fmt.Printf("✅ Deployed %s (state=%s, version=%s)\n", result.Address, result.State, result.Version)
	return nil
}

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }

func NewAgentListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "list",
		Short:   "List Cloud Agents for the current tenant",
		Aliases: []string{"ls"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgentList()
		},
	}
	return cmd
}

func runAgentList() error {
	req, err := newAgentRequest("GET", "/v1/agents", nil)
	if err != nil {
		return err
	}
	resp, err := doAgentRequest(req)
	if err != nil {
		return fmt.Errorf("list: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		writeAgentError(os.Stderr, "list", resp)
		return fmt.Errorf("list failed (HTTP %d)", resp.StatusCode)
	}

	var payload struct {
		Agents []map[string]interface{} `json:"agents"`
		Total  int64                    `json:"total"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return fmt.Errorf("decode: %w", err)
	}

	if WantJSON() {
		out, _ := json.MarshalIndent(payload, "", "  ")
		fmt.Println(string(out))
		return nil
	}
	if len(payload.Agents) == 0 {
		fmt.Println("No agents.")
		return nil
	}
	fmt.Printf("%-50s %-20s %-14s %s\n", "ADDRESS", "VERSION", "STATE", "VISIBILITY")
	fmt.Println(strings.Repeat("─", 100))
	for _, a := range payload.Agents {
		fmt.Printf("%-50s %-20s %-14s %s\n",
			truncateID(stringify(a["address"]), 50),
			truncateID(stringify(a["version"]), 20),
			truncateID(stringify(a["state"]), 14),
			stringify(a["visibility"]),
		)
	}
	return nil
}

func stringify(v interface{}) string {
	if v == nil {
		return "—"
	}
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func NewAgentStatusCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status <address>",
		Short: "Show status of a Cloud Agent",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgentStatus(args[0])
		},
	}
	return cmd
}

func runAgentStatus(address string) error {
	if !isValidAgentIdentifier(address) {
		return fmt.Errorf("invalid agt:// address: %s", address)
	}
	req, err := newAgentRequest("GET", "/v1/agents/"+address+"/status", nil)
	if err != nil {
		return err
	}
	resp, err := doAgentRequest(req)
	if err != nil {
		return fmt.Errorf("status: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		writeAgentError(os.Stderr, "status", resp)
		return fmt.Errorf("status failed (HTTP %d)", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if WantJSON() {
		var pretty bytes.Buffer
		_ = json.Indent(&pretty, body, "", "  ")
		fmt.Println(pretty.String())
		return nil
	}
	fmt.Println(string(body))
	return nil
}

func NewAgentMessageCmd() *cobra.Command {
	var message string
	var stream bool
	cmd := &cobra.Command{
		Use:   "message <address>",
		Short: "Send a user message to a Cloud Agent (sync/stream)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgentMessage(args[0], message, stream)
		},
	}
	cmd.Flags().StringVarP(&message, "message", "x", "", "Message text (required, or read from stdin)")
	cmd.Flags().BoolVar(&stream, "stream", false, "Stream SSE response")
	return cmd
}

func runAgentMessage(address, message string, stream bool) error {
	if !isValidAgentIdentifier(address) {
		return fmt.Errorf("invalid agt:// address: %s", address)
	}
	if message == "" {
		if !IsInteractive() {
			return fmt.Errorf("--message is required (or pipe via stdin)")
		}
		scanner := bufio.NewScanner(os.Stdin)
		fmt.Print("> ")
		if scanner.Scan() {
			message = scanner.Text()
		}
	}

	body, _ := json.Marshal(map[string]interface{}{"message": message})
	base, err := apiBaseURL()
	if err != nil {
		return err
	}
	url := strings.TrimRight(base, "/") + "/v1/agents/" + address + "/message"
	req, err := http.NewRequestWithContext(context.Background(), "POST", url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c, err := LoadCredentials(); err == nil && c != nil && c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}

	resp, err := doAgentRequest(req)
	if err != nil {
		return fmt.Errorf("message: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		writeAgentError(os.Stderr, "message", resp)
		return fmt.Errorf("message failed (HTTP %d)", resp.StatusCode)
	}

	if stream {
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			fmt.Println(scanner.Text())
		}
		return scanner.Err()
	}

	var result struct {
		Status   string                 `json:"status"`
		Output   map[string]interface{} `json:"output"`
		Response string                 `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	if result.Response != "" {
		fmt.Println(result.Response)
	} else {
		out, _ := json.MarshalIndent(result.Output, "", "  ")
		fmt.Println(string(out))
	}
	return nil
}

func NewAgentInvokeCmd() *cobra.Command {
	var method string
	var paramsJSON string
	cmd := &cobra.Command{
		Use:   "invoke <address>",
		Short: "Inter-agent invocation (sync, async, or SSE stream)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgentInvoke(args[0], method, paramsJSON)
		},
	}
	cmd.Flags().StringVar(&method, "method", "", "Method name (required)")
	cmd.Flags().StringVar(&paramsJSON, "params", "{}", "JSON params")
	return cmd
}

func runAgentInvoke(address, method, paramsJSON string) error {
	if !isValidAgentIdentifier(address) {
		return fmt.Errorf("invalid agt:// address: %s", address)
	}
	if method == "" {
		return fmt.Errorf("--method is required")
	}
	var params map[string]interface{}
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return fmt.Errorf("invalid --params JSON: %w", err)
	}
	body, _ := json.Marshal(map[string]interface{}{"method": method, "params": params})
	req, err := newAgentRequest("POST", "/v1/agents/"+address+"/invoke", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := doAgentRequest(req)
	if err != nil {
		return fmt.Errorf("invoke: %w", err)
	}
	defer resp.Body.Close()
	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		writeAgentError(os.Stderr, "invoke", &http.Response{StatusCode: resp.StatusCode})
		return fmt.Errorf("invoke failed: %s", string(bodyBytes))
	}
	var pretty bytes.Buffer
	_ = json.Indent(&pretty, bodyBytes, "", "  ")
	fmt.Println(pretty.String())
	return nil
}

func NewAgentLogsCmd() *cobra.Command {
	var since string
	cmd := &cobra.Command{
		Use:   "logs <address>",
		Short: "Tail Cloud Agent logs (SSE)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgentLogs(args[0], since)
		},
	}
	cmd.Flags().StringVar(&since, "since", "", "RFC3339 timestamp to start from")
	return cmd
}

func runAgentLogs(address, since string) error {
	if !isValidAgentIdentifier(address) {
		return fmt.Errorf("invalid agt:// address: %s", address)
	}
	path := "/v1/agents/" + address + "/logs"
	if since != "" {
		path += "?since=" + since
	}
	req, err := newAgentRequest("GET", path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := doAgentRequest(req)
	if err != nil {
		return fmt.Errorf("logs: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		writeAgentError(os.Stderr, "logs", resp)
		return fmt.Errorf("logs failed (HTTP %d)", resp.StatusCode)
	}
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		fmt.Println(scanner.Text())
	}
	return scanner.Err()
}

func NewAgentMetricsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "metrics <address>",
		Short: "Print agent metrics snapshot",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgentMetrics(args[0])
		},
	}
	return cmd
}

func runAgentMetrics(address string) error {
	if !isValidAgentIdentifier(address) {
		return fmt.Errorf("invalid agt:// address: %s", address)
	}
	req, err := newAgentRequest("GET", "/v1/agents/"+address+"/metrics", nil)
	if err != nil {
		return err
	}
	resp, err := doAgentRequest(req)
	if err != nil {
		return fmt.Errorf("metrics: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		writeAgentError(os.Stderr, "metrics", resp)
		return fmt.Errorf("metrics failed (HTTP %d)", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	var pretty bytes.Buffer
	_ = json.Indent(&pretty, body, "", "  ")
	fmt.Println(pretty.String())
	return nil
}

func NewAgentPublishCmd() *cobra.Command {
	var slug string
	var category string
	cmd := &cobra.Command{
		Use:   "publish <address>",
		Short: "Publish a Cloud Agent to the marketplace",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgentPublish(args[0], slug, category)
		},
	}
	cmd.Flags().StringVar(&slug, "slug", "", "Marketplace slug (kebab-case)")
	cmd.Flags().StringVar(&category, "category", "", "Listing category (support, engineering, ...)")
	return cmd
}

func runAgentPublish(address, slug, category string) error {
	if !isValidAgentIdentifier(address) {
		return fmt.Errorf("invalid agt:// address: %s", address)
	}
	if slug == "" {
		return fmt.Errorf("--slug is required")
	}
	m, err := loadAgentManifest("agent.fn")
	if err != nil {
		return fmt.Errorf("read agent.fn: %w", err)
	}

	body, _ := json.Marshal(map[string]interface{}{
		"slug":          slug,
		"agent_address": address,
		"display_name":  m.Name,
		"description":   m.Description,
		"category":      category,
		"permissions":   m.Permissions,
	})
	req, err := newAgentRequest("POST", "/v1/marketplace/agents", bytes.NewReader(body))
	if err != nil {
		return err
	}
	resp, err := doAgentRequest(req)
	if err != nil {
		return fmt.Errorf("publish: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		writeAgentError(os.Stderr, "publish", resp)
		return fmt.Errorf("publish failed (HTTP %d)", resp.StatusCode)
	}
	var result struct {
		Slug         string `json:"slug"`
		ListingState string `json:"listing_state"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	fmt.Printf("✅ Published %s (state=%s)\n", result.Slug, result.ListingState)
	return nil
}

func NewAgentInstallCmd() *cobra.Command {
	var owner string
	cmd := &cobra.Command{
		Use:   "install <slug>",
		Short: "Install a marketplace Cloud Agent",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgentInstall(args[0], owner)
		},
	}
	cmd.Flags().StringVar(&owner, "owner", "", "Override target owner (u/<username> or org/<slug>)")
	return cmd
}

func runAgentInstall(slug, owner string) error {
	body, _ := json.Marshal(map[string]interface{}{"owner_override": owner})
	req, err := newAgentRequest("POST", "/v1/marketplace/agents/"+slug+"/install", bytes.NewReader(body))
	if err != nil {
		return err
	}
	resp, err := doAgentRequest(req)
	if err != nil {
		return fmt.Errorf("install: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		writeAgentError(os.Stderr, "install", resp)
		return fmt.Errorf("install failed (HTTP %d)", resp.StatusCode)
	}
	var result struct {
		AgentAddress string `json:"agent_address"`
		Status       string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	fmt.Printf("✅ Installed %s → %s (status=%s)\n", slug, result.AgentAddress, result.Status)
	return nil
}

func NewAgentUninstallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "uninstall <address>",
		Short: "Archive a Cloud Agent",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgentUninstall(args[0])
		},
	}
	return cmd
}

func runAgentUninstall(address string) error {
	if !isValidAgentIdentifier(address) {
		return fmt.Errorf("invalid agt:// address: %s", address)
	}
	req, err := newAgentRequest("DELETE", "/v1/agents/"+address, nil)
	if err != nil {
		return err
	}
	resp, err := doAgentRequest(req)
	if err != nil {
		return fmt.Errorf("uninstall: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		writeAgentError(os.Stderr, "uninstall", resp)
		return fmt.Errorf("uninstall failed (HTTP %d)", resp.StatusCode)
	}
	fmt.Printf("✅ Archived %s\n", address)
	return nil
}

func NewAgentRollbackCmd() *cobra.Command {
	var version string
	cmd := &cobra.Command{
		Use:   "rollback <address> [version]",
		Short: "Roll back to a previous version",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ver := version
			if ver == "" && len(args) > 1 {
				ver = args[1]
			}
			return runAgentRollback(args[0], ver)
		},
	}
	cmd.Flags().StringVar(&version, "version", "", "Target version (default: previous)")
	return cmd
}

func runAgentRollback(address, version string) error {
	if !isValidAgentIdentifier(address) {
		return fmt.Errorf("invalid agt:// address: %s", address)
	}
	body, _ := json.Marshal(map[string]interface{}{"version": version})
	req, err := newAgentRequest("POST", "/v1/agents/"+address+"/rollback", bytes.NewReader(body))
	if err != nil {
		return err
	}
	resp, err := doAgentRequest(req)
	if err != nil {
		return fmt.Errorf("rollback: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		writeAgentError(os.Stderr, "rollback", resp)
		return fmt.Errorf("rollback failed (HTTP %d)", resp.StatusCode)
	}
	fmt.Printf("✅ Rolled back %s to version %s\n", address, version)
	return nil
}
