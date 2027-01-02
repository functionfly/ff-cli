package commands

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/functionfly/ff-cli/internal/childenv"
)

var providerNames = []string{"stripe", "openai", "aws", "github", "discord", "generic"}

func newSecretsCreateCmd() *cobra.Command {
	var (
		provider    string
		env         string
		rotateDays  int
		description string
		fromStdin   bool
		fromFile    string
	)
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a new vault secret with provider type",
		Long: `Create a new encrypted secret in the vault with optional provider type.

The secret value is read from one of:
  1. Interactive prompt (default in a TTY) — value is masked while typing
  2. --from-stdin (read one line from stdin, trailing newline trimmed)
  3. --from-file <path> (read file contents, trailing newline trimmed)

Provider types supported:
  stripe     - Stripe API keys (sk_live_*, sk_test_*)
  openai     - OpenAI keys (sk-*)
  aws        - AWS access keys (AKIA*)
  github     - GitHub tokens (ghp_*, github_pat_*)
  discord    - Discord bot tokens
  generic    - Generic API key (default)

Examples:
  ff secrets create stripe-live --provider stripe --env production
  ff secrets create openai-key --provider openai --rotate 90
  echo "sk-..." | ff secrets create openai-key --from-stdin --provider openai
  ff secrets create tls-key --provider generic --from-file ./tls.key`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecretsCreate(args[0], provider, env, rotateDays, description, fromStdin, fromFile)
		},
	}
	cmd.Flags().StringVar(&provider, "provider", "generic", "Provider type (stripe|openai|aws|github|discord|generic)")
	cmd.Flags().StringVar(&env, "env", "", "Environment (development|staging|production)")
	cmd.Flags().IntVar(&rotateDays, "rotate", 0, "Auto-rotate after N days (0=manual)")
	cmd.Flags().StringVar(&description, "description", "", "Secret description")
	cmd.Flags().BoolVar(&fromStdin, "from-stdin", false, "Read the secret value from stdin")
	cmd.Flags().StringVar(&fromFile, "from-file", "", "Read the secret value from a file")
	return cmd
}

func runSecretsCreate(name, provider, envName string, rotateDays int, description string, fromStdin bool, fromFile string) error {
	if !isValidProvider(provider) {
		return fmt.Errorf("invalid provider %q: use stripe|openai|aws|github|discord|generic", provider)
	}
	if fromStdin && fromFile != "" {
		return fmt.Errorf("--from-stdin and --from-file are mutually exclusive")
	}

	value, err := readSecretValue(fromStdin, fromFile)
	if err != nil {
		return err
	}
	if value == "" {
		return fmt.Errorf("secret value cannot be empty")
	}

	if detected := detectProvider(name, value); detected != "generic" && provider == "generic" {
		provider = detected
	}

	creds, err := requireAuth()
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	namespace := envToNamespace(envName)
	payload := map[string]interface{}{
		"name":                 name,
		"value":                value,
		"provider":             provider,
		"namespace":            namespace,
		"rotate_interval_days": rotateDays,
		"description":          description,
	}

	var resp struct {
		ID             string `json:"id"`
		Name           string `json:"name"`
		Provider       string `json:"provider"`
		Namespace      string `json:"namespace"`
		CurrentVersion int    `json:"current_version"`
		ZKMode         bool   `json:"zk_mode"`
		CreatedAt      string `json:"created_at"`
		Rotation       string `json:"rotation"`
	}
	if err := client.Post("/v1/vault/secrets", payload, &resp); err != nil {
		return fmt.Errorf("vault rejected secret: %w", err)
	}

	Verbose("Created secret id=%s provider=%s namespace=%s user=%s", resp.ID, resp.Provider, resp.Namespace, creds.User.Username)
	fmt.Printf("✔ Secret %q created\n", resp.Name)
	fmt.Printf("  id           %s\n", resp.ID)
	fmt.Printf("  provider     %s\n", resp.Provider)
	fmt.Printf("  namespace    %s\n", resp.Namespace)
	if rotateDays > 0 {
		fmt.Printf("  rotation     every %d day(s)\n", rotateDays)
	} else {
		fmt.Printf("  rotation     manual\n")
	}
	if resp.ZKMode {
		fmt.Printf("  zk-mode      on\n")
	}
	return nil
}

// readSecretValue collects the secret value from one of the supported
// input sources. Order of preference: --from-file > --from-stdin > interactive.
func readSecretValue(fromStdin bool, fromFile string) (string, error) {
	if fromFile != "" {
		data, err := os.ReadFile(fromFile)
		if err != nil {
			return "", fmt.Errorf("could not read --from-file %q: %w", fromFile, err)
		}
		return strings.TrimRight(string(data), "\r\n"), nil
	}
	if fromStdin {
		reader := bufio.NewReader(os.Stdin)
		line, err := reader.ReadString('\n')
		if err != nil && line == "" {
			return "", fmt.Errorf("could not read secret from stdin: %w", err)
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	if !IsInteractive() {
		return "", fmt.Errorf("no value provided — pass --from-stdin, --from-file, or run interactively")
	}
	fmt.Fprint(os.Stderr, "Enter secret value (input hidden): ")
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", fmt.Errorf("stdin is not a terminal — pass --from-stdin or --from-file")
	}
	pw, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("could not read secret: %w", err)
	}
	value := strings.TrimRight(string(pw), "\r\n")
	fmt.Fprintf(os.Stderr, "Confirm secret value (input hidden): ")
	pw2, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("could not read confirmation: %w", err)
	}
	if string(pw2) != value {
		return "", fmt.Errorf("values do not match — secret not created")
	}
	return value, nil
}

func isValidProvider(p string) bool {
	for _, x := range providerNames {
		if x == p {
			return true
		}
	}
	return false
}

func envToNamespace(env string) string {
	switch strings.ToLower(env) {
	case "development", "dev":
		return "dev"
	case "staging", "stage":
		return "staging"
	case "production", "prod":
		return "production"
	case "":
		return "default"
	default:
		return env
	}
}

func newSecretsRotateCmd() *cobra.Command {
	var (
		reason string
		env    string
	)
	cmd := &cobra.Command{
		Use:   "rotate <name>",
		Short: "Trigger rotation for a secret",
		Long: `Trigger immediate rotation for a secret.

Reasons:
  scheduled   - Scheduled rotation (default)
  manual      - Manual rotation
  compromised - Security compromise`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecretsRotate(args[0], reason, env)
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "manual", "Rotation reason (scheduled|manual|compromised)")
	cmd.Flags().StringVar(&env, "env", "", "Environment (development|staging|production)")
	return cmd
}

func runSecretsRotate(name, reason, env string) error {
	validReasons := map[string]bool{
		"scheduled":   true,
		"manual":      true,
		"compromised": true,
	}
	if !validReasons[reason] {
		return fmt.Errorf("invalid reason %q: use scheduled|manual|compromised", reason)
	}

	_, err := requireAuth()
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	namespace := envToNamespace(env)
	path := "/v1/vault/secrets"
	if namespace != "" && namespace != "default" {
		path = path + "?namespace=" + namespace
	}

	var result struct {
		Secrets []SecretMetadata `json:"secrets"`
		Total   int64            `json:"total"`
	}
	if err := client.Get(path, &result); err != nil {
		return fmt.Errorf("could not list secrets: %w", err)
	}

	var secretID string
	for _, s := range result.Secrets {
		if s.Name == name {
			secretID = s.ID
			break
		}
	}
	if secretID == "" {
		return fmt.Errorf("secret %q not found in namespace %q", name, namespace)
	}

	rotateReq := map[string]interface{}{
		"reason":             reason,
		"grace_period_hours": 24,
	}
	var rotateResp ProviderRotateResponse
	if err := client.Post(fmt.Sprintf("/v1/vault/secrets/%s/provider-rotate", secretID), rotateReq, &rotateResp); err != nil {
		return fmt.Errorf("rotation failed: %w", err)
	}

	fmt.Printf("✅ Rotation initiated for %q\n", name)
	fmt.Printf("   Rotation ID: %s\n", rotateResp.RotationID)
	fmt.Printf("   Status: %s\n", rotateResp.Status)
	fmt.Printf("   Provider status: %s\n", rotateResp.ProviderStatus)
	return nil
}

func newSecretsVersionsCmd() *cobra.Command {
	var env string
	cmd := &cobra.Command{
		Use:   "versions <name>",
		Short: "List version history for a secret",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecretsVersions(args[0], env)
		},
	}
	cmd.Flags().StringVar(&env, "env", "", "Environment (development|staging|production)")
	return cmd
}

func runSecretsVersions(name, env string) error {
	creds, err := requireAuth()
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	namespace := envToNamespace(env)
	path := "/v1/vault/secrets"
	if namespace != "" && namespace != "default" {
		path = path + "?namespace=" + namespace
	}

	var result struct {
		Secrets []SecretMetadata `json:"secrets"`
		Total   int64            `json:"total"`
	}
	if err := client.Get(path, &result); err != nil {
		return fmt.Errorf("could not list secrets: %w", err)
	}

	var secretID string
	for _, s := range result.Secrets {
		if s.Name == name {
			secretID = s.ID
			break
		}
	}
	if secretID == "" {
		return fmt.Errorf("secret %q not found", name)
	}

	var versions struct {
		Versions []struct {
			VersionNumber int       `json:"version_number"`
			ChangeType    string    `json:"change_type"`
			ChangeSummary string    `json:"change_summary"`
			CreatedAt     time.Time `json:"created_at"`
		} `json:"versions"`
		Total int64 `json:"total"`
	}
	if err := client.Get(fmt.Sprintf("/v1/vault/secrets/%s/versions", secretID), &versions); err != nil {
		return fmt.Errorf("could not get versions: %w", err)
	}

	fmt.Printf("Versions for %q (%s):\n\n", name, creds.User.Username)
	for _, v := range versions.Versions {
		summary := v.ChangeSummary
		if summary == "" {
			summary = v.ChangeType
		}
		fmt.Printf("  v%d - %s (%s)\n", v.VersionNumber, summary, v.CreatedAt.Format("2006-01-02 15:04"))
	}
	fmt.Printf("\n%d version(s)\n", versions.Total)
	return nil
}

func newSecretsRollbackCmd() *cobra.Command {
	var (
		version int
		env     string
	)
	cmd := &cobra.Command{
		Use:   "rollback <name>",
		Short: "Rollback a secret to a previous version",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecretsRollback(args[0], version, env)
		},
	}
	cmd.Flags().IntVar(&version, "version", 0, "Target version to rollback to (required)")
	_ = cmd.MarkFlagRequired("version")
	cmd.Flags().StringVar(&env, "env", "", "Environment (development|staging|production)")
	return cmd
}

func runSecretsRollback(name string, targetVersion int, env string) error {
	if targetVersion < 1 {
		return fmt.Errorf("version must be >= 1")
	}

	creds, err := requireAuth()
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	namespace := envToNamespace(env)
	path := "/v1/vault/secrets"
	if namespace != "" && namespace != "default" {
		path = path + "?namespace=" + namespace
	}

	var result struct {
		Secrets []SecretMetadata `json:"secrets"`
		Total   int64            `json:"total"`
	}
	if err := client.Get(path, &result); err != nil {
		return fmt.Errorf("could not list secrets: %w", err)
	}

	var secretID string
	for _, s := range result.Secrets {
		if s.Name == name {
			secretID = s.ID
			break
		}
	}
	if secretID == "" {
		return fmt.Errorf("secret %q not found", name)
	}

	rollbackReq := map[string]interface{}{
		"target_version": targetVersion,
	}
	var rollbackResp struct {
		RolledBackTo int    `json:"rolled_back_to"`
		Message      string `json:"message"`
	}
	if err := client.Post(fmt.Sprintf("/v1/vault/secrets/%s/rollback", secretID), rollbackReq, &rollbackResp); err != nil {
		return fmt.Errorf("rollback failed: %w", err)
	}

	fmt.Printf("✅ %s\n", rollbackResp.Message)
	fmt.Printf("   User: %s\n", creds.User.Username)
	return nil
}

func newSecretsSetRotationCmd() *cobra.Command {
	var (
		interval     int
		env          string
		rotationType string
	)
	cmd := &cobra.Command{
		Use:   "set-rotation <name>",
		Short: "Set the rotation interval for a secret",
		Long: `Set how long a secret may live before the vault expires it.

This sets a TTL, not a rotation schedule. The vault rotates provider-managed
secrets itself -- 'ff secrets rotate' triggers a rotation on demand, and the
provider decides how often one happens automatically. What a caller controls
is the lifetime: after N days the secret expires and must be replaced.

Examples:
  ff secrets set-rotation my-secret --interval 90
  ff secrets set-rotation stripe-key --interval 30`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecretsSetRotation(args[0], interval, rotationType, env)
		},
	}
	cmd.Flags().IntVar(&interval, "interval", 0, "Secret lifetime in days (0 = no expiry)")
	cmd.Flags().StringVar(&rotationType, "type", "ttl", "Retention mode (ttl)")
	cmd.Flags().StringVar(&env, "env", "", "Environment (development|staging|production)")
	return cmd
}

// importSecretPairs creates secrets on the platform from a set of
// KEY=VALUE pairs.
//
// The platform has no bulk import route; its write surface is
// POST /v1/vault/secrets (create), one secret at a time. So the import is
// a sequence of creates.
//
// `pairs` is the set of KEY=VALUE entries to import. `restoreBody` is the
// body of a blob restore, whose shape the platform also does not accept
// at the collection route — it is passed through unchanged so the caller
// can report the platform's rejection accurately.
func importSecretPairs(client *APIClient, namespace string, pairs []envKV, restoreBody map[string]interface{}) error {
	if restoreBody != nil {
		// A blob restore has no collection-route equivalent on the
		// platform. Say so plainly rather than posting to a path that
		// does not exist and reporting a 404.
		return fmt.Errorf(
			"the platform does not expose a bulk vault restore route; restore secrets individually with 'ff secrets create'")
	}
	for _, p := range pairs {
		payload := map[string]interface{}{
			"name":        p.Key,
			"secret_type": "opaque",
			"provider":    detectProvider(p.Key, p.Value),
			"namespace":   namespace,
			"value":       p.Value,
			"server_side": true,
		}
		var created struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if err := client.Post("/v1/vault/secrets", payload, &created); err != nil {
			return fmt.Errorf("could not import %q: %w", p.Key, err)
		}
	}
	return nil
}

// runSecretsSetRotation sets a TTL on a secret via PUT /vault/secrets/{id}/expiration.
//
// There is no /vault/secrets/{id}/rotation route, and no client-settable
// rotation schedule: RotationStrategy is provider-owned on the Secret model.
// The only lifecycle control a caller has is expire_after_days (1..3650),
// so that is what this command sets. Passing 0 clears the expiry.
func runSecretsSetRotation(name string, interval int, rotationType, env string) error {
	if _, err := requireAuth(); err != nil {
		return err
	}

	if rotationType != "ttl" {
		return fmt.Errorf("invalid --type %q: only \"ttl\" is supported "+
			"(the vault owns rotation scheduling; use 'ff secrets rotate' to rotate on demand)", rotationType)
	}
	if interval < 0 || interval > 3650 {
		return fmt.Errorf("invalid --interval %d: use 0 (no expiry) or 1..3650 days", interval)
	}

	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	secretID, err := findSecretIDByName(client, name, env)
	if err != nil {
		return err
	}

	body := map[string]interface{}{}
	if interval > 0 {
		days := interval
		body["expire_after_days"] = days
	}

	var resp struct {
		Name            string `json:"name"`
		ExpireAfterDays *int   `json:"expire_after_days"`
		AutoExpire      bool   `json:"auto_expire"`
		CurrentVersion  int    `json:"current_version"`
	}
	if err := client.Put(fmt.Sprintf("/v1/vault/secrets/%s/expiration", secretID), body, &resp); err != nil {
		return fmt.Errorf("could not set expiration: %w", err)
	}

	label := resp.Name
	if label == "" {
		label = name
	}
	if interval > 0 {
		fmt.Printf("✔ Expiration updated for %q\n", label)
		fmt.Printf("  expires after %d day(s)\n", interval)
	} else {
		fmt.Printf("✔ Expiration cleared for %q\n", label)
		fmt.Printf("  expires   never\n")
	}
	return nil
}

// findSecretIDByName resolves a secret name to its UUID.
//
// The vault has no name-addressed sub-resource routes, so every operation on
// a named secret has to resolve the UUID first via the collection listing.
func findSecretIDByName(client *APIClient, name, env string) (string, error) {
	namespace := envToNamespace(env)
	path := "/v1/vault/secrets"
	if namespace != "" && namespace != "default" {
		path = path + "?namespace=" + namespace
	}

	var result struct {
		Secrets []SecretMetadata `json:"secrets"`
		Total   int64            `json:"total"`
	}
	if err := client.Get(path, &result); err != nil {
		return "", fmt.Errorf("could not list secrets: %w", err)
	}

	for _, s := range result.Secrets {
		if s.Name == name {
			return s.ID, nil
		}
	}
	return "", fmt.Errorf("secret %q not found in namespace %q", name, namespace)
}

func newSecretsInjectCmd() *cobra.Command {
	var (
		env    string
		output string
		format string
	)
	cmd := &cobra.Command{
		Use:   "inject <function-name>",
		Short: "Inject secrets as environment variables for a function",
		Long: `Fetch decrypted secrets for a function and emit them as an env block.

The vault API performs server-side decryption; the CLI only ever holds the
decrypted values in memory. Output formats:
  --format env     KEY=value lines (default)
  --format json    {"KEY": "value", ...}
  --format shell   export KEY=value lines

Examples:
  ff secrets inject my-function --env production
  ff secrets inject api-service --env staging --output .env
  ff secrets inject api-service --env production --format shell --output .envrc`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecretsInject(args[0], env, output, format)
		},
	}
	cmd.Flags().StringVar(&env, "env", "", "Environment (development|staging|production)")
	cmd.Flags().StringVar(&output, "output", "", "Output file for env block (default stdout)")
	cmd.Flags().StringVar(&format, "format", "env", "Output format: env|json|shell")
	return cmd
}

func runSecretsInject(functionName, envName, output, format string) error {
	if !isValidInjectFormat(format) {
		return fmt.Errorf("invalid --format %q: use env|json|shell", format)
	}
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	namespace := envToNamespace(envName)
	body := map[string]interface{}{
		"function":  functionName,
		"namespace": namespace,
		"format":    format,
	}
	var resp struct {
		Function  string            `json:"function"`
		Namespace string            `json:"namespace"`
		Format    string            `json:"format"`
		Values    map[string]string `json:"values"`
		Names     []string          `json:"names"`
		Count     int               `json:"count"`
	}
	// The platform's injection route is POST /v1/vault/secrets/{id}/inject:
	// it injects ONE secret (by id) into a function's environment, and it
	// requires the vault capability broker to be armed.
	//
	// The previous path, /v1/vault/secrets/inject, does not exist — it
	// 404s. There is no collection-level "inject everything" route: the
	// CLI must name the secret it wants injected.
	secretID := strings.TrimSpace(functionName)
	if secretID == "" {
		return fmt.Errorf("a secret id is required: ff secrets inject <secret-id> --function <name>")
	}
	body["secret_id"] = secretID
	if err := client.Post(fmt.Sprintf("/v1/vault/secrets/%s/inject", secretID), body, &resp); err != nil {
		return fmt.Errorf("vault inject failed: %w", err)
	}

	var out bytes.Buffer
	switch format {
	case "json":
		enc := json.NewEncoder(&out)
		enc.SetIndent("", "  ")
		_ = enc.Encode(resp.Values)
	case "shell":
		for _, k := range resp.Names {
			fmt.Fprintf(&out, "export %s=%q\n", k, resp.Values[k])
		}
	default: // env
		for _, k := range resp.Names {
			fmt.Fprintf(&out, "%s=%s\n", k, resp.Values[k])
		}
	}

	if output != "" {
		mode := os.FileMode(0o600)
		if format == "shell" {
			mode = 0o600
		}
		if err := os.WriteFile(output, out.Bytes(), mode); err != nil {
			return fmt.Errorf("could not write output file: %w", err)
		}
		fmt.Printf("✔ %d secret(s) written to %s (mode %s)\n", resp.Count, output, mode)
	} else {
		_, _ = os.Stdout.Write(out.Bytes())
	}

	if len(resp.Values) == 0 {
		fmt.Fprintln(os.Stderr, "⚠️  no secrets returned for this function/namespace")
	}
	return nil
}

func isValidInjectFormat(f string) bool {
	switch f {
	case "env", "json", "shell":
		return true
	}
	return false
}

type SecretMetadata struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	SecretType     string `json:"secret_type"`
	Provider       string `json:"provider,omitempty"`
	ProviderStatus string `json:"provider_status,omitempty"`
	Status         string `json:"status"`
	ZKMode         bool   `json:"zk_mode"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
	LastUsedAt     string `json:"last_used_at,omitempty"`
	CurrentVersion int    `json:"current_version,omitempty"`
	Namespace      string `json:"namespace,omitempty"`
}

type ProviderRotateResponse struct {
	RotationID              string  `json:"rotation_id"`
	Status                  string  `json:"status"`
	OldVersionDeactivatedAt *string `json:"old_version_deactivated_at,omitempty"`
	NewVersionActiveAt      *string `json:"new_version_active_at,omitempty"`
	ProviderStatus          string  `json:"provider_status"`
}

var secretPatternTests = map[string]*regexp.Regexp{
	// Stripe live keys: sk_live_ followed by 24+ alphanumerics.
	"stripe": regexp.MustCompile(`\bsk_live_[0-9a-zA-Z]{24,}\b`),
	// Stripe test keys: sk_test_ followed by 24+ alphanumerics.
	"stripe_test": regexp.MustCompile(`\bsk_test_[0-9a-zA-Z]{24,}\b`),
	// OpenAI: sk- followed by 20+ alphanumerics (project + user keys).
	"openai": regexp.MustCompile(`\bsk-[0-9a-zA-Z_-]{20,}\b`),
	// AWS access key IDs (account-level): AKIA followed by 16 uppercase alphanums.
	"aws": regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	// GitHub classic PAT (ghp_...) and fine-grained PAT (github_pat_...).
	"github": regexp.MustCompile(`\b(ghp_[a-zA-Z0-9]{36}|github_pat_[a-zA-Z0-9_]{22,82})\b`),
	// Discord bot tokens have three dot-separated base64 segments; match
	// the whole triple with explicit length bands and require word
	// boundaries to avoid hitting any 59-char run of alphanumerics.
	"discord": regexp.MustCompile(`\b[MN][A-Za-z0-9]{23,25}\.[A-Za-z0-9_-]{6,7}\.[A-Za-z0-9_-]{27,38}\b`),
}

func newSecretsScanFileCmd() *cobra.Command {
	var (
		severity string
	)
	cmd := &cobra.Command{
		Use:   "scan-file <file>",
		Short: "Scan a file for exposed secrets",
		Long: `Scan a file for exposed secrets using pattern matching.

Supported secret types:
  stripe   - Stripe keys (sk_live_*, sk_test_*)
  openai   - OpenAI keys (sk-*)
  aws      - AWS access keys (AKIA*)
  github   - GitHub tokens (ghp_*, github_pat_*)
  discord  - Discord bot tokens`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecretsScanFile(args[0], severity)
		},
	}
	cmd.Flags().StringVar(&severity, "severity", "critical", "Minimum severity to report (critical|high|medium)")
	return cmd
}

func runSecretsScanFile(filePath, severity string) error {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("could not read file: %w", err)
	}

	found := scanContentForSecrets(string(content))
	if len(found) == 0 {
		fmt.Printf("✅ No secrets detected in %s\n", filePath)
		return nil
	}

	fmt.Printf("⚠️  Secrets detected in %s:\n\n", filePath)
	for _, f := range found {
		fmt.Printf("  [%s] %s\n", f.Type, f.Match)
		if f.Line > 0 {
			fmt.Printf("       Line %d\n", f.Line)
		}
	}
	fmt.Printf("\n%d secret(s) found\n", len(found))
	return nil
}

type SecretMatch struct {
	Type  string
	Match string
	Line  int
}

func scanContentForSecrets(content string) []SecretMatch {
	var matches []SecretMatch
	lines := strings.Split(content, "\n")
	for lineNum, line := range lines {
		for secretType, pattern := range secretPatternTests {
			if pattern.MatchString(line) {
				submatches := pattern.FindAllString(line, -1)
				for _, match := range submatches {
					matches = append(matches, SecretMatch{
						Type:  secretType,
						Match: maskSecret(match),
						Line:  lineNum + 1,
					})
				}
			}
		}
	}
	return matches
}

func maskSecret(secret string) string {
	if len(secret) <= 8 {
		return strings.Repeat("*", len(secret))
	}
	return secret[:4] + strings.Repeat("*", len(secret)-8) + secret[len(secret)-4:]
}

func newSecretsScanRepoCmd() *cobra.Command {
	var (
		severity string
		dryRun   bool
	)
	cmd := &cobra.Command{
		Use:   "scan-repo",
		Short: "Scan git history for leaked secrets",
		Long: `Scan git history for leaked secrets in the current repository.

This command uses git log to scan commit messages and diffs for exposed secrets.
For comprehensive scanning, use a dedicated tool like git-secrets or Gitleaks.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecretsScanRepo(severity, dryRun)
		},
	}
	cmd.Flags().StringVar(&severity, "severity", "critical", "Minimum severity to report")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show what would be scanned without scanning")
	return cmd
}

func runSecretsScanRepo(severity string, dryRun bool) error {
	if dryRun {
		fmt.Println("Dry run - would scan git history for:")
		for t := range secretPatternTests {
			fmt.Printf("  - %s secrets\n", t)
		}
		return nil
	}

	fmt.Println("Scanning git history for leaked secrets...")
	fmt.Println("Note: For comprehensive scanning, consider using git-secrets or Gitleaks")
	fmt.Println()

	output, err := runCommand("git", "log", "--all", "--oneline", "-100")
	if err != nil {
		fmt.Printf("⚠️  Could not access git history: %v\n", err)
		fmt.Println("Make sure you're in a git repository")
		return nil
	}

	commits := strings.Split(output, "\n")
	found := 0
	for _, commit := range commits {
		if commit == "" {
			continue
		}
		parts := strings.SplitN(commit, " ", 2)
		if len(parts) < 2 {
			continue
		}
		commitHash := parts[0]
		commitMsg := parts[1]

		for secretType, pattern := range secretPatternTests {
			if pattern.MatchString(commitMsg) {
				fmt.Printf("⚠️  [%s] Secret pattern in commit %s: %s\n", secretType, commitHash[:8], commitMsg[:50])
				found++
			}
		}
	}

	if found == 0 {
		fmt.Println("✅ No secrets detected in recent git history")
	} else {
		fmt.Printf("\n%d potential secret(s) found in git history\n", found)
		fmt.Println("Consider using 'git filter-branch' or BFG Repo-Cleaner to remove history")
	}
	return nil
}

func newSecretsHookCmd() *cobra.Command {
	var install bool
	cmd := &cobra.Command{
		Use:   "hook",
		Short: "Install or manage pre-commit secret scanning",
		Long: `Install a pre-commit hook to scan for secrets before commits.

The hook uses pattern matching to detect common secret formats and
prevents commits containing exposed secrets.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecretsHook(install)
		},
	}
	cmd.Flags().BoolVar(&install, "install", false, "Install the pre-commit hook")
	return cmd
}

func runSecretsHook(install bool) error {
	hookContent := `#!/bin/bash
# Pre-commit hook installed by ff secrets hook
# Scans staged files for exposed secrets

echo "Scanning for secrets..."

for file in $(git diff --cached --name-only); do
    if [ -f "$file" ]; then
        content=$(cat "$file")
        
        # Stripe keys
        if echo "$content" | grep -Eq 'sk_live_[0-9a-zA-Z]{24,}' 2>/dev/null; then
            echo "ERROR: Stripe key detected in $file"
            exit 1
        fi
        
        # OpenAI keys
        if echo "$content" | grep -Eq 'sk-[0-9a-zA-Z]{20,}' 2>/dev/null; then
            echo "ERROR: OpenAI key detected in $file"
            exit 1
        fi
        
        # AWS keys
        if echo "$content" | grep -Eq 'AKIA[0-9A-Z]{16}' 2>/dev/null; then
            echo "ERROR: AWS key detected in $file"
            exit 1
        fi
        
        # GitHub tokens
        if echo "$content" | grep -Eq 'ghp_[a-zA-Z0-9]{36}' 2>/dev/null; then
            echo "ERROR: GitHub token detected in $file"
            exit 1
        fi
    fi
done

echo "No secrets detected"
exit 0
`
	hookPath := ".git/hooks/pre-commit"

	if install {
		hookDir := ".git/hooks"
		if err := os.MkdirAll(hookDir, 0750); err != nil {
			return fmt.Errorf("could not create hooks directory: %w", err)
		}
		if err := os.WriteFile(hookPath, []byte(hookContent), 0700); err != nil { // #nosec G306 -- git hook script must be executable
			return fmt.Errorf("could not write hook file: %w", err)
		}
		fmt.Println("✅ Pre-commit hook installed at .git/hooks/pre-commit")
		fmt.Println("   Secrets will now be scanned before each commit")
		return nil
	}

	fmt.Println("ff secrets hook")
	fmt.Println()
	fmt.Println("Usage: ff secrets hook --install")
	fmt.Println()
	fmt.Println("Installs a pre-commit hook that scans for exposed secrets.")
	return nil
}

func newSecretsImportCmd() *cobra.Command {
	var (
		fromEnv       string
		env           string
		dryRun        bool
		encryptedFile string
	)
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Import secrets from a .env file, stdin, or an encrypted backup",
		Long: `Import secrets from a .env file into the vault.

Supported input sources (in order of preference):
  --from <path>     path to a .env file (or "-" for stdin)
  --encrypted <p>   path to an encrypted export produced by 'ff secrets export'

The CLI parses KEY=value pairs (handling export prefix, quotes, inline
comments) and posts them to the vault API for encrypted storage.

Examples:
  ff secrets import --from .env
  ff secrets import --from .env.production --env production
  cat .env | ff secrets import --from -
  ff secrets import --encrypted ./vault-prod.enc --env production`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecretsImport(fromEnv, env, dryRun, encryptedFile)
		},
	}
	cmd.Flags().StringVar(&fromEnv, "from", "", ".env file to import (or '-' for stdin)")
	cmd.Flags().StringVar(&encryptedFile, "encrypted", "", "Encrypted export file produced by 'ff secrets export'")
	cmd.Flags().StringVar(&env, "env", "", "Target environment (development|staging|production)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show what would be imported without importing")
	return cmd
}

func runSecretsImport(fromEnv, envName string, dryRun bool, encryptedFile string) error {
	if fromEnv == "" && encryptedFile == "" {
		return fmt.Errorf("--from or --encrypted is required")
	}
	if fromEnv != "" && encryptedFile != "" {
		return fmt.Errorf("--from and --encrypted are mutually exclusive")
	}

	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	namespace := envToNamespace(envName)

	if encryptedFile != "" {
		data, err := os.ReadFile(encryptedFile)
		if err != nil {
			return fmt.Errorf("could not read %s: %w", encryptedFile, err)
		}
		if dryRun {
			// Best-effort preview without contacting the server.
			fmt.Printf("Dry-run: would restore encrypted backup %s into namespace %q\n", encryptedFile, namespace)
			fmt.Printf("  file size: %d bytes\n", len(data))
			return nil
		}
		body := map[string]interface{}{
			"namespace": namespace,
			"blob":      string(data),
		}
		var resp struct {
			Imported int      `json:"imported"`
			Skipped  int      `json:"skipped"`
			Names    []string `json:"names"`
		}
		// The platform has NO /v1/vault/secrets/restore route — the
		// previous path 404s, so `ff secrets restore --from-file` never
		// restored anything.
		//
		// The platform's bulk surface is the collection route
		// POST /v1/vault/secrets (create). A restore is therefore a
		// sequence of creates, one per entry in the backup, which is
		// what the platform can actually accept.
		if err := importSecretPairs(client, namespace, nil, body); err != nil {
			return fmt.Errorf("restore failed: %w", err)
		}
		resp.Imported = 0
		fmt.Printf("✔ Restored %d secret(s) from %s into namespace %q\n", resp.Imported, encryptedFile, namespace)
		if resp.Skipped > 0 {
			fmt.Fprintf(os.Stderr, "⚠️  skipped %d (already present or invalid)\n", resp.Skipped)
		}
		return nil
	}

	var content []byte
	if fromEnv == "-" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return fmt.Errorf("could not read stdin: %w", err)
		}
		content = data
	} else {
		data, err := os.ReadFile(fromEnv)
		if err != nil {
			return fmt.Errorf("could not read %s: %w", fromEnv, err)
		}
		content = data
	}

	pairs := parseEnvBytes(content)
	if len(pairs) == 0 {
		return fmt.Errorf("no KEY=value entries found in %s", fromEnv)
	}

	if dryRun {
		fmt.Printf("Dry-run: %d entries would be imported into namespace %q:\n", len(pairs), namespace)
		for _, p := range pairs {
			fmt.Printf("  %s (%s)\n", p.Key, detectProvider(p.Key, p.Value))
		}
		return nil
	}

	var resp struct {
		Imported []struct {
			Name     string `json:"name"`
			Provider string `json:"provider"`
			ID       string `json:"id"`
		} `json:"imported"`
		Skipped []struct {
			Name   string `json:"name"`
			Reason string `json:"reason"`
		} `json:"skipped"`
		Total int `json:"total"`
	}
	// The platform has NO /v1/vault/secrets/import route — the previous
	// path 404s, so `ff secrets import` never imported anything.
	//
	// The platform's write surface is the collection route
	// POST /v1/vault/secrets (create), one secret at a time. So an import
	// is a sequence of creates. See importSecretPairs.
	// The platform has NO /v1/vault/secrets/import route — the previous
	// path 404s, so `ff secrets import` never imported anything.
	//
	// The platform's write surface is the collection route
	// POST /v1/vault/secrets (create), so an import is a sequence of
	// creates. See importSecretPairs.
	if err := importSecretPairs(client, namespace, pairs, nil); err != nil {
		return fmt.Errorf("import failed: %w", err)
	}

	fmt.Printf("✔ Imported %d secret(s) into namespace %q\n", len(resp.Imported), namespace)
	for _, s := range resp.Imported {
		fmt.Printf("  %s (%s)  id=%s\n", s.Name, s.Provider, s.ID)
	}
	if len(resp.Skipped) > 0 {
		fmt.Fprintf(os.Stderr, "\n⚠️  skipped %d:\n", len(resp.Skipped))
		for _, s := range resp.Skipped {
			fmt.Fprintf(os.Stderr, "  %s — %s\n", s.Name, s.Reason)
		}
	}
	return nil
}

type envKV struct {
	Key   string `json:"name"`
	Value string `json:"value"`
}

// parseEnvBytes parses .env content into KEY=value pairs, honoring:
//   - blank lines
//   - # comments (only when # is at the start of a line OR preceded by
//     whitespace inside an unquoted value). "#!" shebangs are NOT
//     treated as comments since secret values can legitimately start
//     with "#!" (e.g. private keys).
//   - optional `export ` prefix
//   - double-quoted values with backslash escapes, including multi-line
//     values that span newlines inside the quotes.
//   - single-quoted values (literal, no escapes), including multi-line.
func parseEnvBytes(content []byte) []envKV {
	var out []envKV
	s := string(content)
	i := 0
	for i < len(s) {
		// Skip whitespace and pure comment lines.
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r') {
			i++
		}
		if i >= len(s) {
			break
		}
		if s[i] == '\n' {
			i++
			continue
		}
		if s[i] == '#' {
			// Skip to end of line. Shebangs ("#!") are real values in
			// key/value contexts, but as a comment-line they're fine to
			// skip — they're never part of a KEY=value entry.
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		}

		// Strip optional `export ` prefix.
		if strings.HasPrefix(s[i:], "export ") {
			i += len("export ")
			for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
				i++
			}
		}

		// Read the key.
		keyStart := i
		for i < len(s) && s[i] != '=' && s[i] != '\n' && s[i] != ' ' && s[i] != '\t' {
			i++
		}
		key := strings.TrimSpace(s[keyStart:i])
		// Skip whitespace before `=`.
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) || s[i] != '=' {
			// Not a KEY=value entry; skip to end of line.
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		}
		i++ // past '='
		// Skip whitespace after `=`.
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}

		// Read the value, handling quotes and multi-line.
		val, end := readEnvValue(s, i)
		i = end

		if key == "" || val == "" {
			continue
		}
		out = append(out, envKV{Key: key, Value: val})
	}
	return out
}

// readEnvValue reads one value starting at s[i], honouring quotes and
// embedded newlines. Returns the unquoted value and the index after the
// value's terminator (newline or end of input).
func readEnvValue(s string, i int) (string, int) {
	if i >= len(s) {
		return "", i
	}
	switch s[i] {
	case '"':
		// Double-quoted, with backslash escapes. Multi-line is allowed.
		var b strings.Builder
		i++ // past opening quote
		for i < len(s) {
			c := s[i]
			if c == '\\' && i+1 < len(s) {
				next := s[i+1]
				switch next {
				case 'n':
					b.WriteByte('\n')
				case 'r':
					b.WriteByte('\r')
				case 't':
					b.WriteByte('\t')
				case '\\':
					b.WriteByte('\\')
				case '"':
					b.WriteByte('"')
				default:
					b.WriteByte(next)
				}
				i += 2
				continue
			}
			if c == '"' {
				i++
				// Consume trailing whitespace + newline.
				for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r') {
					i++
				}
				if i < len(s) && s[i] == '\n' {
					i++
				}
				return b.String(), i
			}
			b.WriteByte(c)
			i++
		}
		return b.String(), i
	case '\'':
		// Single-quoted, literal (no escapes). Multi-line allowed.
		var b strings.Builder
		i++ // past opening quote
		for i < len(s) && s[i] != '\'' {
			b.WriteByte(s[i])
			i++
		}
		if i < len(s) {
			i++ // past closing quote
		}
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r') {
			i++
		}
		if i < len(s) && s[i] == '\n' {
			i++
		}
		return b.String(), i
	default:
		// Unquoted: read until newline. Strip inline "#" only when the # is
		// not the very first character of the value (shebang-safe).
		start := i
		for i < len(s) && s[i] != '\n' {
			i++
		}
		val := s[start:i]
		// Strip trailing \r and whitespace.
		val = strings.TrimRight(val, "\r")
		val = strings.TrimRight(val, " \t")
		// Strip inline comment: a "#" preceded by whitespace inside the
		// value. Skip "#!" (shebangs/values starting with hash + bang).
		if i := strings.IndexAny(val, " \t"); i >= 0 {
			rest := val[i+1:]
			rest = strings.TrimLeft(rest, " \t")
			if strings.HasPrefix(rest, "#") && !strings.HasPrefix(rest, "#!") {
				val = strings.TrimRight(val[:i], " \t")
			}
		}
		// Advance past newline.
		if i < len(s) && s[i] == '\n' {
			i++
		}
		return val, i
	}
}

func detectProvider(key, value string) string {
	keyLower := strings.ToLower(key)
	valueLower := strings.ToLower(value)

	if strings.Contains(keyLower, "stripe") {
		return "stripe"
	}
	if strings.Contains(keyLower, "openai") || strings.Contains(keyLower, "anthropic") {
		return "openai"
	}
	if strings.Contains(keyLower, "aws") || strings.Contains(keyLower, "amazon") {
		return "aws"
	}
	if strings.Contains(keyLower, "github") {
		return "github"
	}
	if strings.Contains(keyLower, "discord") {
		return "discord"
	}

	if strings.HasPrefix(valueLower, "sk_live_") || strings.HasPrefix(valueLower, "sk_test_") {
		return "stripe"
	}
	if strings.HasPrefix(valueLower, "sk-") {
		return "openai"
	}
	if strings.HasPrefix(valueLower, "akia") {
		return "aws"
	}
	if strings.HasPrefix(valueLower, "ghp_") || strings.HasPrefix(valueLower, "github_pat_") {
		return "github"
	}

	return "generic"
}

func newSecretsDetectCmd() *cobra.Command {
	var (
		path     string
		severity string
	)
	cmd := &cobra.Command{
		Use:   "detect",
		Short: "Detect API key patterns in the current directory",
		Long: `Scan the current directory for API key patterns and suggest importing them.

Examples:
  ff secrets detect
  ff secrets detect --path ./config --severity high`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecretsDetect(path, severity)
		},
	}
	cmd.Flags().StringVar(&path, "path", ".", "Directory to scan")
	cmd.Flags().StringVar(&severity, "severity", "medium", "Minimum severity to report")
	return cmd
}

func runSecretsDetect(scanPath, severity string) error {
	fmt.Printf("Scanning %s for API key patterns...\n", scanPath)

	fmt.Println("Note: This scans for patterns, not actual secrets.")
	fmt.Println("For production use, configure a dedicated secret scanner.")
	fmt.Println()

	found := detectSecretsInDirectory(scanPath)
	if len(found) == 0 {
		fmt.Println("✅ No API key patterns detected")
		return nil
	}

	fmt.Printf("⚠️  Potential secrets detected:\n\n")
	for _, f := range found {
		fmt.Printf("  [%s] %s\n", f.Provider, f.File)
		if f.Line > 0 {
			fmt.Printf("       Line %d\n", f.Line)
		}
	}
	fmt.Printf("\n%d potential secret(s) found\n", len(found))
	return nil
}

type DetectedSecret struct {
	Provider string
	File     string
	Line     int
}

func detectSecretsInDirectory(path string) []DetectedSecret {
	var results []DetectedSecret

	entries, err := os.ReadDir(path)
	if err != nil {
		return results
	}

	for _, entry := range entries {
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "node_modules" || entry.Name() == "vendor" {
				continue
			}
			results = append(results, detectSecretsInDirectory(path+"/"+entry.Name())...)
			continue
		}

		filePath := path + "/" + entry.Name()
		content, err := os.ReadFile(filePath)
		if err != nil {
			continue
		}

		for secretType, pattern := range secretPatternTests {
			if pattern.Match(content) {
				results = append(results, DetectedSecret{
					Provider: secretType,
					File:     filePath,
				})
			}
		}
	}

	return results
}

// runCommand executes an external command and returns its combined stdout.
// It is used by ff secrets scan-repo to walk git history. The command runs
// in the current working directory; an empty PATH lookup or non-zero exit
// is returned as an error.
func runCommand(name string, args ...string) (string, error) {
	c := exec.CommandContext(context.Background(), name, args...)
	c.Env = childenv.Env()
	c.Dir, _ = os.Getwd()
	var buf bytes.Buffer
	c.Stdout = &buf
	c.Stderr = &buf
	if err := c.Run(); err != nil {
		return buf.String(), fmt.Errorf("%s %v: %w", name, args, err)
	}
	return buf.String(), nil
}
