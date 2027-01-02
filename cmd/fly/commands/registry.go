package commands

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/version"
)

// doOnce performs a single request attempt with the standard auth headers
// and returns status + raw body WITHOUT converting non-2xx into errors and
// WITHOUT retries. Used by deploy: the endpoint opens a deployment pipeline,
// so automatic retries could open duplicates, and a 422 carries the preflight
// report the CLI must display.
func (c *APIClient) doOnce(req *http.Request) (int, []byte, error) {
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("User-Agent", "ff-cli/"+version.Short())
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("network error: %w\n   → Check your internet connection", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("could not read response: %w", err)
	}
	return resp.StatusCode, body, nil
}

// Registry Phase 1 CLI surface (functionfly plan: "CLI contract").
//
//   ff registry search   — unified catalog search (GET /v1/catalog/search)
//   ff registry info     — package page data + readiness (GET /v1/catalog/entries, /v1/trust/readiness)
//   ff registry install  — resolve @scope/name, fetch source, materialize under ~/.ff/registry
//   ff registry deploy   — one-click deploy with preflight (POST /v1/registry/deploy)
//
// All endpoints are registered in the functionfly repo (routes_catalog.go,
// routes_registry.go) — this file must not drift from them (the endpoint
// contract tests guard the known phantom-path class).

// ── wire types (mirror the catalog API responses) ──────────────────────────

type catalogEntryView struct {
	Scope         string   `json:"scope"`
	Name          string   `json:"name"`
	Address       string   `json:"address"`
	Kind          string   `json:"kind"`
	Domain        string   `json:"domain"`
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	Tags          []string `json:"tags"`
	LatestVersion string   `json:"latest_version"`
	Visibility    string   `json:"visibility"`
	VerifiedLevel string   `json:"verified_level"`
	PricingModel  string   `json:"pricing_model"`
	Price         float64  `json:"price"`
	InstallCount  int64    `json:"install_count"`
}

type catalogVersionView struct {
	Version        string          `json:"version"`
	Manifest       json.RawMessage `json:"manifest"`
	ArtifactDigest string          `json:"artifact_digest"`
	ArtifactSize   int64           `json:"artifact_size"`
	MediaType      string          `json:"media_type"`
	RuntimeCompat  []string        `json:"runtime_compat"`
	Capabilities   []string        `json:"capabilities"`
	PublishedAt    string          `json:"published_at"`
}

type catalogEntryResponse struct {
	Entry         catalogEntryView    `json:"entry"`
	LatestVersion *catalogVersionView `json:"latest_version"`
}

type catalogVersionsResponse struct {
	Versions []catalogVersionView `json:"versions"`
}

type catalogSearchResponse struct {
	Items   []catalogEntryView `json:"items"`
	Total   int64              `json:"total"`
	HasMore bool               `json:"has_more"`
}

type preflightCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

type preflightReport struct {
	Ready  bool             `json:"ready"`
	Checks []preflightCheck `json:"checks"`
}

type readinessFacets struct {
	PublisherIdentity *struct {
		Scope         string `json:"scope"`
		ScopeKind     string `json:"scope_kind"`
		VerifiedLevel string `json:"verified_level"`
	} `json:"publisher_identity"`
	ArtifactAttestation *struct {
		DigestPresent       bool   `json:"digest_present"`
		ContentHashVerified bool   `json:"content_hash_verified"`
		SignatureVerified   bool   `json:"signature_verified"`
		OverallStatus       string `json:"overall_status"`
	} `json:"artifact_attestation"`
	DependencyGraph *struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	} `json:"dependency_graph"`
	CapabilityManifest *struct {
		Capabilities []string `json:"capabilities"`
	} `json:"capability_manifest"`
	TrustEvaluation *struct {
		TrustScore float64 `json:"trust_score"`
		TrustTier  string  `json:"trust_tier"`
	} `json:"trust_evaluation"`
	PreflightCheck *preflightReport `json:"preflight_check"`
}

type readinessResponse struct {
	Scope     string           `json:"scope"`
	Name      string           `json:"name"`
	Address   string           `json:"address"`
	Version   string           `json:"version"`
	Facets    readinessFacets  `json:"facets"`
	Preflight *preflightReport `json:"preflight"`
	Note      string           `json:"note"`
}

type deployResponse struct {
	Ready       bool            `json:"ready"`
	Preflight   preflightReport `json:"preflight"`
	PipelineID  string          `json:"pipeline_id"`
	Environment string          `json:"environment"`
}

type sourceResponse struct {
	SourceCode string `json:"source_code"`
	Version    string `json:"version"`
	Runtime    string `json:"runtime"`
}

// ── address parsing ────────────────────────────────────────────────────────

// packageRef is a parsed @scope/name[@version] reference.
type packageRef struct {
	Scope   string
	Name    string
	Version string // "" = latest
}

func (r packageRef) Address() string { return "@" + r.Scope + "/" + r.Name }

// parsePackageRef accepts "@scope/name", "scope/name", and
// "@scope/name@1.2.3" (the trailing @version is split on the LAST '@' so the
// leading scope marker is never confused with it).
func parsePackageRef(raw string) (packageRef, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "@")
	version := ""
	if at := strings.LastIndex(s, "@"); at >= 0 {
		version = s[at+1:]
		s = s[:at]
	}
	parts := strings.Split(s, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return packageRef{}, fmt.Errorf("invalid package reference %q — expected @scope/name (e.g. @functionfly/http)", raw)
	}
	if version == "" && strings.Contains(raw[strings.LastIndex(raw, "/")+1:], "@") {
		// "@scope/name@" — empty version is a typo, not "latest"
		if strings.HasSuffix(strings.TrimSpace(raw), "@") {
			return packageRef{}, fmt.Errorf("empty version in %q", raw)
		}
	}
	return packageRef{Scope: strings.ToLower(parts[0]), Name: parts[1], Version: version}, nil
}

// ── command group ──────────────────────────────────────────────────────────

// NewRegistryCmd builds `ff registry`.
func NewRegistryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "registry",
		Short: "Discover, install, and deploy packages from the FunctionFly Registry",
		Long: `Work with the FunctionFly Registry — the unified catalog of functions,
agents, compute capsules, runtimes, integrations, templates, and components.

  ff registry search [query]     Search the catalog (filter with --kind/--domain)
  ff registry info @scope/name   Package metadata, versions, and readiness report
  ff registry install @scope/name  Resolve and materialize a package locally
  ff registry deploy @scope/name   Preflight and open a deployment pipeline`,
	}
	cmd.AddCommand(
		newRegistrySearchCmd(),
		newRegistryInfoCmd(),
		newRegistryInstallCmd(),
		newRegistryDeployCmd(),
	)
	return cmd
}

// ── ff registry search ─────────────────────────────────────────────────────

func newRegistrySearchCmd() *cobra.Command {
	var kind, domain string
	var limit int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "search [query]",
		Short: "Search the unified registry catalog",
		Example: "  ff registry search\n" +
			"  ff registry search http\n" +
			"  ff registry search --kind function --domain utilities\n" +
			"  ff registry search --json",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			if len(args) > 0 {
				query = args[0]
			}
			client, err := NewAPIClient()
			if err != nil {
				return err
			}
			params := url.Values{}
			if query != "" {
				params.Set("q", query)
			}
			if kind != "" {
				params.Set("kind", kind)
			}
			if domain != "" {
				params.Set("domain", domain)
			}
			params.Set("limit", fmt.Sprintf("%d", limit))
			var resp catalogSearchResponse
			if err := client.Get("/v1/catalog/search?"+params.Encode(), &resp); err != nil {
				return fmt.Errorf("catalog search failed: %w", err)
			}
			if asJSON || WantJSON() {
				printJSON(resp)
				return nil
			}
			if len(resp.Items) == 0 {
				fmt.Println("No packages match.")
				return nil
			}
			fmt.Printf("%-34s %-11s %-16s %-10s %s\n", "ADDRESS", "KIND", "DOMAIN", "VERSION", "INSTALLS")
			for _, item := range resp.Items {
				fmt.Printf("%-34s %-11s %-16s %-10s %d\n",
					item.Address, item.Kind, item.Domain, orDash(item.LatestVersion), item.InstallCount)
			}
			fmt.Printf("\n%d package(s)", resp.Total)
			if resp.HasMore {
				fmt.Printf(" (more available — narrow with --kind/--domain or a query)")
			}
			fmt.Println()
			return nil
		},
	}
	cmd.Flags().StringVar(&kind, "kind", "", "Filter by kind: function, agent, capsule, runtime, integration, template, component")
	cmd.Flags().StringVar(&domain, "domain", "", "Filter by functional domain (e.g. utilities, ai-ml, integrations)")
	cmd.Flags().IntVar(&limit, "limit", 20, "Maximum results (1-100)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ── ff registry info ───────────────────────────────────────────────────────

func newRegistryInfoCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:     "info @scope/name",
		Short:   "Show package metadata and its deployment readiness report",
		Example: "  ff registry info @functionfly/http\n  ff registry info @functionfly/http --json",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := parsePackageRef(args[0])
			if err != nil {
				return err
			}
			client, err := NewAPIClient()
			if err != nil {
				return err
			}
			base := fmt.Sprintf("/v1/catalog/entries/%s/%s", url.PathEscape(ref.Scope), url.PathEscape(ref.Name))

			var entry catalogEntryResponse
			if err := client.Get(base, &entry); err != nil {
				return fmt.Errorf("package not found (it may be private): %w", err)
			}
			var readiness readinessResponse
			readinessErr := client.Get(fmt.Sprintf("/v1/trust/readiness/%s/%s",
				url.PathEscape(ref.Scope), url.PathEscape(ref.Name)), &readiness)

			if asJSON || WantJSON() {
				printJSON(map[string]any{"entry": entry, "readiness": readiness, "readiness_error": errString(readinessErr)})
				return nil
			}

			e := entry.Entry
			fmt.Printf("%s  (%s)\n", e.Address, e.Kind)
			if e.Title != "" {
				fmt.Printf("%s\n", e.Title)
			}
			if e.Description != "" {
				fmt.Printf("\n%s\n", e.Description)
			}
			fmt.Printf("\nDomain: %s   Visibility: %s   Verified: %s\n", e.Domain, e.Visibility, e.VerifiedLevel)
			if e.LatestVersion != "" {
				fmt.Printf("Latest: %s\n", e.LatestVersion)
			}
			if entry.LatestVersion != nil && entry.LatestVersion.ArtifactDigest != "" {
				fmt.Printf("Digest: %s\n", entry.LatestVersion.ArtifactDigest)
			}
			if len(e.Tags) > 0 {
				fmt.Printf("Tags:   %s\n", strings.Join(e.Tags, ", "))
			}

			if readinessErr != nil {
				fmt.Printf("\nReadiness: unavailable (%v)\n", readinessErr)
				return nil
			}
			fmt.Printf("\nDeployment readiness — %s\n", readiness.Address)
			if readiness.Note != "" {
				fmt.Printf("%s\n", readiness.Note)
			}
			printPreflightChecks(readiness.Facets.PreflightCheck)
			if a := readiness.Facets.ArtifactAttestation; a != nil {
				fmt.Printf("\nAttestation: digest=%t content_hash=%t signature=%t status=%s\n",
					a.DigestPresent, a.ContentHashVerified, a.SignatureVerified, orDash(a.OverallStatus))
			}
			if g := readiness.Facets.DependencyGraph; g != nil {
				fmt.Printf("Dependency graph: %s\n", g.Status)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ── ff registry install ────────────────────────────────────────────────────

// recordInstallCount posts one install event for a package to
// POST /v1/catalog/entries/{scope}/{name}/install.
//
// It deliberately uses doOnce (no retries): the endpoint counts every call,
// so the CLI's retry loop would turn one 5xx-after-write into two counts.
// Best-effort by contract — the local materialization already succeeded, and
// a telemetry failure must never surface as an install failure.
func recordInstallCount(client *APIClient, base string) {
	fullURL, err := client.joinPath(base + "/install")
	if err != nil {
		return
	}
	req, err := http.NewRequestWithContext(context.Background(), "POST", fullURL, bytes.NewReader([]byte(`{}`)))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	_, _, _ = client.doOnce(req)
}

// installLockfile is what `ff registry install` materializes next to the
// package: the resolved identity, the catalog's artifact digest, and the
// locally computed source hash as separate facts (they hash different
// domains, so the CLI never claims one proves the other).
type installLockfile struct {
	Address        string    `json:"address"`
	Scope          string    `json:"scope"`
	Name           string    `json:"name"`
	Version        string    `json:"version"`
	Kind           string    `json:"kind"`
	Runtime        string    `json:"runtime,omitempty"`
	ArtifactDigest string    `json:"artifact_digest,omitempty"`
	SourceSHA256   string    `json:"source_sha256,omitempty"`
	Capabilities   []string  `json:"capabilities,omitempty"`
	InstalledAt    time.Time `json:"installed_at"`
	Source         string    `json:"source_file,omitempty"`
}

func newRegistryInstallCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "install @scope/name[@version]",
		Short: "Resolve a package from the registry and materialize it locally",
		Long: `Resolve @scope/name (optionally pinned to an exact version), fetch its
source for function packages, verify what can be verified, and write the
package plus an install lockfile under ~/.ff/registry/<scope>/<name>/<version>/.

The lockfile records the catalog's artifact digest and the local source hash
separately: they cover different bytes, so a match is reported as verified and
a mismatch as recorded, never as a failed proof.`,
		Example: "  ff registry install @functionfly/http\n  ff registry install @functionfly/http@1.2.0",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := parsePackageRef(args[0])
			if err != nil {
				return err
			}
			client, err := NewAPIClient()
			if err != nil {
				return err
			}
			base := fmt.Sprintf("/v1/catalog/entries/%s/%s", url.PathEscape(ref.Scope), url.PathEscape(ref.Name))
			var entry catalogEntryResponse
			if err := client.Get(base, &entry); err != nil {
				return fmt.Errorf("package not found (it may be private): %w", err)
			}
			version := ref.Version
			if version == "" {
				version = entry.Entry.LatestVersion
			}
			if version == "" {
				return fmt.Errorf("%s has no published version", ref.Address())
			}

			var versions catalogVersionsResponse
			if err := client.Get(base+"/versions", &versions); err != nil {
				return fmt.Errorf("could not list versions: %w", err)
			}
			var chosen *catalogVersionView
			for i := range versions.Versions {
				if versions.Versions[i].Version == version {
					chosen = &versions.Versions[i]
					break
				}
			}
			if chosen == nil {
				return fmt.Errorf("version %s not found for %s", version, ref.Address())
			}

			dir := filepath.Join(ffHomeDir(), "registry", ref.Scope, ref.Name, version)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return fmt.Errorf("could not create install dir: %w", err)
			}

			lock := installLockfile{
				Address:        ref.Address(),
				Scope:          ref.Scope,
				Name:           ref.Name,
				Version:        version,
				Kind:           entry.Entry.Kind,
				ArtifactDigest: chosen.ArtifactDigest,
				Capabilities:   chosen.Capabilities,
				InstalledAt:    time.Now().UTC(),
			}
			if len(chosen.RuntimeCompat) > 0 {
				lock.Runtime = chosen.RuntimeCompat[0]
			}

			// Function packages: fetch source for the resolved version.
			if entry.Entry.Kind == "function" {
				var src sourceResponse
				srcPath := fmt.Sprintf("/v1/functions/%s/%s/source?version=%s",
					url.PathEscape(ref.Scope), url.PathEscape(ref.Name), url.QueryEscape(version))
				if err := client.Get(srcPath, &src); err != nil {
					return fmt.Errorf("could not fetch source (private or unavailable): %w", err)
				}
				sourceFile := "source"
				if err := os.WriteFile(filepath.Join(dir, sourceFile), []byte(src.SourceCode), 0o644); err != nil {
					return fmt.Errorf("could not write source: %w", err)
				}
				sum := sha256.Sum256([]byte(src.SourceCode))
				lock.SourceSHA256 = hex.EncodeToString(sum[:])
				lock.Source = sourceFile
			}

			if len(chosen.Manifest) > 0 {
				if err := os.WriteFile(filepath.Join(dir, "manifest.json"), chosen.Manifest, 0o644); err != nil {
					return fmt.Errorf("could not write manifest: %w", err)
				}
			}
			lockBytes, err := json.MarshalIndent(lock, "", "  ")
			if err != nil {
				return err
			}
			lockPath := filepath.Join(dir, "ff-install.json")
			if _, err := os.Stat(lockPath); err == nil && !force {
				return fmt.Errorf("already installed at %s (use --force to reinstall)", dir)
			}
			if err := os.WriteFile(lockPath, lockBytes, 0o644); err != nil {
				return fmt.Errorf("could not write lockfile: %w", err)
			}

			// Record the distribution install against the catalog counter.
			// Single-shot by construction (doOnce, no retries): the counter
			// adds one per call, so the retry loop would double-count a
			// 5xx-after-write. Best-effort — telemetry never fails a
			// completed install.
			recordInstallCount(client, base)

			if WantJSON() {
				printJSON(map[string]any{"installed": dir, "lockfile": lock})
				return nil
			}
			fmt.Printf("Installed %s → %s\n", lock.Address+"@"+version, dir)
			if lock.ArtifactDigest != "" {
				fmt.Printf("  artifact digest: %s\n", lock.ArtifactDigest)
			}
			if lock.SourceSHA256 != "" {
				fmt.Printf("  source sha256:   %s\n", lock.SourceSHA256)
				if lock.ArtifactDigest == "sha256:"+lock.SourceSHA256 {
					fmt.Println("  ✓ source hash matches the artifact digest")
				} else {
					fmt.Println("  (digest and source hash cover different bytes — both recorded)")
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "Reinstall even if already present")
	return cmd
}

// ── ff registry deploy ─────────────────────────────────────────────────────

func newRegistryDeployCmd() *cobra.Command {
	var version, environment string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "deploy @scope/name",
		Short: "Preflight a package version and open a deployment pipeline",
		Long: `Run the registry deploy preflight (runtime gate, artifact digest,
signature, malware scan, verification level), then open a staged deployment
pipeline with the checks that passed. Warnings never block; failures do.`,
		Example: "  ff registry deploy @functionfly/http\n  ff registry deploy @functionfly/http@1.2.0 --env preview",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := parsePackageRef(args[0])
			if err != nil {
				return err
			}
			client, err := NewAPIClient()
			if err != nil {
				return err
			}
			body := map[string]string{
				"scope": ref.Scope,
				"name":  ref.Name,
			}
			if ref.Version != "" {
				body["version"] = ref.Version
			}
			if version != "" {
				body["version"] = version
			}
			if environment != "" {
				body["environment"] = environment
			}

			// Single-shot request: /v1/registry/deploy opens a pipeline, so it
			// must never be retried automatically (a retry would open a second
			// pipeline). Preflight failures arrive as 422 WITH the report body.
			fullURL, err := client.joinPath("/v1/registry/deploy")
			if err != nil {
				return err
			}
			data, err := json.Marshal(body)
			if err != nil {
				return err
			}
			req, err := http.NewRequestWithContext(context.Background(), "POST", fullURL, bytes.NewReader(data))
			if err != nil {
				return err
			}
			req.Header.Set("Content-Type", "application/json")
			status, respBody, err := client.doOnce(req)
			if err != nil {
				return fmt.Errorf("deploy failed: %w", err)
			}

			if status == 422 {
				var blocked struct {
					Ready     bool            `json:"ready"`
					Preflight preflightReport `json:"preflight"`
				}
				if json.Unmarshal(respBody, &blocked) == nil && len(blocked.Preflight.Checks) > 0 {
					if asJSON || WantJSON() {
						printJSON(blocked)
					} else {
						fmt.Println("Preflight failed — deploy blocked:")
						fmt.Println()
						printPreflightChecks(&blocked.Preflight)
					}
					return fmt.Errorf("preflight failed for %s", ref.Address())
				}
			}
			if status < 200 || status >= 300 {
				return fmt.Errorf("deploy failed (HTTP %d): %s", status, strings.TrimSpace(string(respBody)))
			}

			var resp deployResponse
			if err := json.Unmarshal(respBody, &resp); err != nil {
				return fmt.Errorf("unexpected deploy response: %w", err)
			}
			if asJSON || WantJSON() {
				printJSON(resp)
				return nil
			}
			fmt.Printf("Preflight passed for %s\n", ref.Address())
			printPreflightChecks(&resp.Preflight)
			fmt.Printf("\nPipeline %s opened (environment: %s)\n", resp.PipelineID, resp.Environment)
			return nil
		},
	}
	cmd.Flags().StringVar(&version, "version", "", "Exact version to deploy (default: latest)")
	cmd.Flags().StringVar(&environment, "env", "", "Target environment (default: development)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// ── shared helpers ─────────────────────────────────────────────────────────

func printPreflightChecks(report *preflightReport) {
	if report == nil {
		return
	}
	for _, c := range report.Checks {
		glyph := map[string]string{"pass": "✓", "warn": "⚠", "fail": "✗", "skipped": "·"}[c.Status]
		if glyph == "" {
			glyph = "?"
		}
		fmt.Printf("  %s %-16s %s\n", glyph, c.Name, c.Detail)
	}
	if report.Ready {
		fmt.Println("  → ready to deploy (warnings above never block)")
	} else {
		fmt.Println("  → not ready (failures above block deployment)")
	}
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
