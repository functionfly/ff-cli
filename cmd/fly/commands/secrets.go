package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func NewSecretsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "secrets",
		Short:   "Manage secrets",
		Example: "  ff secrets list\n  ff secrets set API_KEY=sk-abc123\n  ff secrets unset API_KEY\n  ff secrets vault list",
	}
	cmd.AddCommand(
		newSecretsListCmd(),
		newSecretsSetCmd(),
		newSecretsUnsetCmd(),
		newSecretsGetCmd(),
		newSecretsAuditCmd(),
		newSecretsExportCmd(),
		newVaultSecretsCmd(),
		newSecretsCreateCmd(),
		newSecretsRotateCmd(),
		newSecretsVersionsCmd(),
		newSecretsRollbackCmd(),
		newSecretsSetRotationCmd(),
		newSecretsInjectCmd(),
		newSecretsScanFileCmd(),
		newSecretsScanRepoCmd(),
		newSecretsHookCmd(),
		newSecretsImportCmd(),
		newSecretsDetectCmd(),
	)
	return cmd
}

func newSecretsGetCmd() *cobra.Command {
	var (
		env    string
		format string
		reveal bool
	)
	cmd := &cobra.Command{
		Use:   "get <name>",
		Short: "Fetch and print a single decrypted secret",
		Long: `Fetch the decrypted value of a single vault secret and print it.

The value is written to stdout and (if --output is given) to a file with
0600 permissions. This is the only way to read a secret value back from
the vault — use sparingly.

Examples:
  ff secrets get stripe-live
  ff secrets get stripe-live --env production
  ff secrets get stripe-live --output ./stripe.key`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecretsGet(args[0], env, format, "", reveal)
		},
	}
	cmd.Flags().StringVar(&env, "env", "", "Environment (development|staging|production)")
	cmd.Flags().StringVar(&format, "format", "masked", "Output format: masked|raw|json|redacted")
	cmd.Flags().BoolVar(&reveal, "reveal", false, "Print the secret value in plaintext (required with --format raw|json)")
	cmd.Flags().String("output", "", "Write the secret to a file (0600) instead of stdout")
	_ = cmd.MarkFlagFilename("output")
	_ = cmd.RegisterFlagCompletionFunc("env", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"development", "staging", "production"}, cobra.ShellCompDirectiveNoFileComp
	})
	return cmd
}

// runSecretsGet fetches a secret and prints it.
//
// THE DEFAULT IS MASKED.
//
// The previous default was "raw", which printed the secret value to
// stdout on every invocation. That value lands in the terminal scrollback,
// in any CI log that captures stdout, and in the shell history of a
// pipeline. A secret is only printed in plaintext when the caller EXPLICITLY
// asks for it with --reveal, and even then the raw format is required
// alongside it — so the plaintext path is never reached by accident.
func runSecretsGet(name, envName, format, output string, reveal bool) error {
	if format == "" {
		format = "masked"
	}
	if !isValidInjectFormat(format) && format != "redacted" && format != "masked" {
		return fmt.Errorf("invalid --format %q: use masked|raw|json|redacted", format)
	}
	if (format == "raw" || format == "json") && !reveal {
		return fmt.Errorf("--format %s prints the secret value in plaintext; pass --reveal to confirm", format)
	}
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	namespace := envToNamespace(envName)
	q := ""
	if namespace != "default" {
		q = "?namespace=" + namespace
	}

	var resp struct {
		Name      string `json:"name"`
		Value     string `json:"value"`
		Provider  string `json:"provider"`
		Namespace string `json:"namespace"`
		Version   int    `json:"current_version"`
	}
	if err := client.Get("/v1/vault/secrets/"+name+q, &resp); err != nil {
		return fmt.Errorf("vault get failed: %w", err)
	}

	var out string
	switch format {
	case "json":
		b, _ := json.Marshal(map[string]interface{}{
			"name":      resp.Name,
			"value":     resp.Value,
			"provider":  resp.Provider,
			"namespace": resp.Namespace,
			"version":   resp.Version,
		})
		out = string(b) + "\n"
	case "redacted", "masked":
		out = maskSecret(resp.Value) + "\n"
	default: // raw
		out = resp.Value + "\n"
	}

	if output != "" {
		if err := os.WriteFile(output, []byte(out), 0o600); err != nil {
			return fmt.Errorf("could not write output file: %w", err)
		}
		fmt.Fprintf(os.Stderr, "✔ secret %q written to %s (mode 0600)\n", resp.Name, output)
		return nil
	}
	if format == "raw" || format == "json" {
		fmt.Fprintf(os.Stderr, "⚠️  printing the plaintext value of %q\n", resp.Name)
	}
	fmt.Print(out)
	return nil
}

func newSecretsAuditCmd() *cobra.Command {
	var (
		name    string
		envName string
		limit   int
		asJSON  bool
	)
	cmd := &cobra.Command{
		Use:   "audit",
		Short: "Show access log for secrets",
		Long: `Show a recent access-log for vault secrets. Useful for compliance reviews
and "who touched this secret?" investigations.

Examples:
  ff secrets audit
  ff secrets audit --name stripe-live
  ff secrets audit --env production --limit 50`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecretsAudit(name, envName, limit, asJSON)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Filter audit log to a single secret")
	cmd.Flags().StringVar(&envName, "env", "", "Environment (development|staging|production)")
	cmd.Flags().IntVar(&limit, "limit", 25, "Maximum entries to return (1-500)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

type secretAuditEntry struct {
	Time     time.Time `json:"time"`
	Actor    string    `json:"actor"`
	Action   string    `json:"action"` // read | write | rotate | delete
	Name     string    `json:"name"`
	Provider string    `json:"provider,omitempty"`
	IP       string    `json:"ip,omitempty"`
	Detail   string    `json:"detail,omitempty"`
}

func runSecretsAudit(name, envName string, limit int, asJSON bool) error {
	if limit < 1 || limit > 500 {
		return fmt.Errorf("--limit must be between 1 and 500 (got %d)", limit)
	}
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	q := []string{}
	if name != "" {
		q = append(q, "name="+name)
	}
	if envName != "" {
		q = append(q, "namespace="+envToNamespace(envName))
	}
	q = append(q, fmt.Sprintf("limit=%d", limit))
	// The platform's collection-level audit log is GET /v1/vault/audit.
	// The per-secret audit log is GET /v1/vault/secrets/{id}/audit, which
	// needs a secret id and is a different question.
	//
	// The previous path, /v1/vault/secrets/audit, does not exist — it
	// 404s, so `ff secrets audit` never returned an access log.
	path := "/v1/vault/audit"
	if len(q) > 0 {
		path += "?" + strings.Join(q, "&")
	}

	var resp struct {
		Entries []secretAuditEntry `json:"entries"`
		Total   int                `json:"total"`
	}
	if err := client.Get(path, &resp); err != nil {
		return fmt.Errorf("audit query failed: %w", err)
	}
	if asJSON {
		printJSON(resp)
		return nil
	}
	if len(resp.Entries) == 0 {
		fmt.Println("No audit entries match.")
		return nil
	}
	fmt.Printf("Vault access log (%d of %d):\n\n", len(resp.Entries), resp.Total)
	for _, e := range resp.Entries {
		ip := ""
		if e.IP != "" {
			ip = "  ip=" + e.IP
		}
		fmt.Printf("  %s  %-6s  %s  by %s%s\n", e.Time.Format("2006-01-02 15:04:05"), strings.ToUpper(e.Action), e.Name, e.Actor, ip)
		if e.Detail != "" {
			fmt.Printf("        %s\n", e.Detail)
		}
	}
	return nil
}

func newSecretsExportCmd() *cobra.Command {
	var (
		envName string
		output  string
	)
	cmd := &cobra.Command{
		Use:   "export",
		Short: "Download encrypted vault secrets (encrypted backup)",
		Long: `Export the vault secrets in the given namespace as an encrypted blob
that can be restored with 'ff secrets import --encrypted'. The blob is
encrypted with the recipient's public key from your FunctionFly profile.

Examples:
  ff secrets export --env production --output ./vault-prod.enc
  ff secrets export --env staging --output -  (stdout)`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecretsExport(envName, output)
		},
	}
	cmd.Flags().StringVar(&envName, "env", "", "Environment (development|staging|production)")
	cmd.Flags().StringVarP(&output, "output", "O", "", "Output file (default stdout)")
	return cmd
}

func runSecretsExport(envName, output string) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	namespace := envToNamespace(envName)

	body := map[string]interface{}{
		"namespace": namespace,
		"format":    "encrypted-blob-v1",
	}
	var resp struct {
		Namespace string `json:"namespace"`
		Blob      string `json:"blob"`       // base64-encoded ciphertext
		KeyID     string `json:"key_id"`     // recipient key fingerprint
		CreatedAt string `json:"created_at"` // ISO timestamp
		Count     int    `json:"secret_count"`
	}
	if err := client.Post("/v1/vault/secrets/export", body, &resp); err != nil {
		return fmt.Errorf("export failed: %w", err)
	}

	envelope := []byte(fmt.Sprintf("# ff vault export\n# namespace: %s\n# key_id:    %s\n# created:   %s\n# count:     %d\n%s\n",
		resp.Namespace, resp.KeyID, resp.CreatedAt, resp.Count, resp.Blob))

	if output == "" || output == "-" {
		_, _ = os.Stdout.Write(envelope)
		return nil
	}
	if err := os.WriteFile(output, envelope, 0o600); err != nil {
		return fmt.Errorf("could not write export file: %w", err)
	}
	fmt.Fprintf(os.Stderr, "✔ %d secret(s) exported to %s (mode 0600)\n", resp.Count, output)
	return nil
}

func newSecretsListCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use: "list", Aliases: []string{"ls"}, Short: "List secret names (values are hidden)",
		RunE: func(cmd *cobra.Command, args []string) error { return runSecretsList(asJSON) },
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func newSecretsSetCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use: "set KEY=value [KEY=value ...]", Short: "Set one or more secrets",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return runSecretsSet(args, dryRun) },
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Preview changes without applying them")
	return cmd
}

func newSecretsUnsetCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use: "unset KEY [KEY ...]", Aliases: []string{"delete", "rm"}, Short: "Remove one or more secrets",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return runSecretsUnset(args, dryRun) },
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Preview changes without applying them")
	return cmd
}

type SecretInfo struct {
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func runSecretsList(asJSON bool) error {
	creds, err := requireAuth()
	if err != nil {
		return err
	}
	manifest, err := LoadManifest("")
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	var secrets []SecretInfo
	path := fmt.Sprintf("/v1/functions/%s/%s/secrets", creds.User.Username, manifest.Name)
	if err := client.Get(path, &secrets); err != nil {
		return fmt.Errorf("could not fetch secrets: %w", err)
	}
	if asJSON {
		printJSON(secrets)
		return nil
	}
	if len(secrets) == 0 {
		fmt.Println("No secrets set.")
		fmt.Println("   → Use: ff secrets set KEY=value")
		return nil
	}
	fmt.Printf("Secrets for %s/%s:\n\n", creds.User.Username, manifest.Name)
	for _, s := range secrets {
		fmt.Printf("  🔒 %s\n", s.Name)
	}
	fmt.Printf("\n%d secret(s) — values are hidden\n", len(secrets))
	return nil
}

func runSecretsSet(pairs []string, dryRun bool) error {
	if dryRun {
		fmt.Println("Dry run — would set the following secrets:")
		for _, p := range pairs {
			parts := strings.SplitN(p, "=", 2)
			if len(parts) < 2 {
				continue
			}
			fmt.Printf("  %s=<redacted>\n", parts[0])
		}
		fmt.Printf("\nRun without --dry-run to apply.\n")
		return nil
	}
	creds, err := requireAuth()
	if err != nil {
		return err
	}
	manifest, err := LoadManifest("")
	if err != nil {
		return err
	}
	secrets := map[string]string{}
	for _, pair := range pairs {
		parts := strings.SplitN(pair, "=", 2)
		if len(parts) != 2 {
			return fmt.Errorf("invalid format %q — expected KEY=value", pair)
		}
		key := strings.TrimSpace(parts[0])
		if key == "" {
			return fmt.Errorf("empty key in %q", pair)
		}
		secrets[key] = parts[1]
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/v1/functions/%s/%s/secrets", creds.User.Username, manifest.Name)
	if err := client.Put(path, secrets, nil); err != nil {
		return fmt.Errorf("could not set secrets: %w", err)
	}
	for k := range secrets {
		fmt.Printf("✅ Set secret %s\n", k)
	}
	fmt.Println("\n⚠️  Secrets are encrypted and cannot be retrieved after being set.")
	return nil
}

func runSecretsUnset(keys []string, dryRun bool) error {
	if dryRun {
		fmt.Println("Dry run — would remove the following secrets:")
		for _, k := range keys {
			fmt.Printf("  %s\n", k)
		}
		fmt.Printf("\nRun without --dry-run to apply.\n")
		return nil
	}
	creds, err := requireAuth()
	if err != nil {
		return err
	}
	manifest, err := LoadManifest("")
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	for _, key := range keys {
		path := fmt.Sprintf("/v1/functions/%s/%s/secrets/%s", creds.User.Username, manifest.Name, key)
		if err := client.Delete(path, nil); err != nil {
			return fmt.Errorf("could not unset secret %s: %w", key, err)
		}
		fmt.Printf("✅ Removed secret %s\n", key)
	}
	return nil
}
