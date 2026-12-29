package commands

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/spf13/cobra"
)

func NewDNACmd() *cobra.Command {
	var asJSON bool
	var evolution bool
	var verify string
	var version string
	var algorithm string
	var schema string
	cmd := &cobra.Command{
		Use:   "dna [author/name]",
		Short: "View function DNA fingerprint, provenance, lineage and verification",
		Long: `Inspect the DNA fingerprint of a function — a deterministic digest derived
from the function identity and its published digests (source, artifact,
content) — together with verification, SLSA provenance, SBOM, signature
evidence, and version lineage.

Endpoints (require FUNCTION_DNA_ENABLED=true on the deployment; otherwise 404):
  GET /v1/functions/{author}/{name}/dna[?version=]
  GET /v1/functions/{author}/{name}/dna/evolution
  GET /v1/functions/{author}/{name}/dna/verify?digest=&version=&algorithm=&schema=

Use --verify <digest> to check a pinned digest, or --evolution to show the
version lineage. Without flags the current fingerprint + evidence is shown.`,
		Example: `  ff dna
  ff dna alice/my-fn
  ff dna alice/my-fn --version 1.2.0
  ff dna alice/my-fn --evolution
  ff dna alice/my-fn --verify <digest>
  ff dna alice/my-fn --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDNA(args, version, evolution, verify, algorithm, schema, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVar(&version, "version", "", "Specific function version (default: current)")
	cmd.Flags().BoolVar(&evolution, "evolution", false, "Show version lineage (dna/evolution)")
	cmd.Flags().StringVar(&verify, "verify", "", "Verify a pinned digest (dna/verify?digest=...)")
	cmd.Flags().StringVar(&algorithm, "algorithm", "", "Expected fingerprint algorithm (with --verify)")
	cmd.Flags().StringVar(&schema, "schema", "", "Expected fingerprint schema (with --verify)")
	return cmd
}

// ── response types (mirror internal/api/handlers/dnaprovenance) ─────────────

type DNAFunction struct {
	ID            string  `json:"id"`
	Ref           string  `json:"ref"`
	Author        string  `json:"author"`
	Name          string  `json:"name"`
	Version       string  `json:"version"`
	Runtime       string  `json:"runtime,omitempty"`
	Visibility    string  `json:"visibility"`
	TrustScore    float64 `json:"trust_score"`
	TrustTier     string  `json:"trust_tier,omitempty"`
	LatestVersion string  `json:"latest_version,omitempty"`
	LatestStable  string  `json:"latest_stable_version,omitempty"`
}

type DNACompleteness struct {
	Present       []string `json:"present"`
	Missing       []string `json:"missing"`
	Verifiable    bool     `json:"verifiable"`
	Authoritative string   `json:"authoritative,omitempty"`
}

type DNAFingerprint struct {
	Schema       string          `json:"schema"`
	Algorithm    string          `json:"algorithm"`
	Digest       string          `json:"digest"`
	FunctionID   string          `json:"function_id"`
	Author       string          `json:"author"`
	Name         string          `json:"name"`
	Version      string          `json:"version"`
	Runtime      string          `json:"runtime"`
	Ref          string          `json:"ref"`
	SourceHash   string          `json:"source_hash,omitempty"`
	ArtifactHash string          `json:"artifact_hash,omitempty"`
	ContentHash  string          `json:"content_hash,omitempty"`
	Completeness DNACompleteness `json:"completeness"`
}

type DNAVerification struct {
	Recorded            bool   `json:"recorded"`
	ContentHashVerified bool   `json:"content_hash_verified"`
	SignatureVerified   bool   `json:"signature_verified"`
	MalwareScanned      bool   `json:"malware_scanned"`
	MalwareStatus       string `json:"malware_status,omitempty"`
	OverallStatus       string `json:"overall_status,omitempty"`
	BlockReason         string `json:"block_reason,omitempty"`
}

type DNAProvenance struct {
	Available       bool   `json:"available"`
	SLSALevel       int    `json:"slsa_level,omitempty"`
	ProvenanceType  string `json:"provenance_type,omitempty"`
	BuiltBy         string `json:"built_by,omitempty"`
	BuildStartedAt  string `json:"build_started_at,omitempty"`
	BuildFinishedAt string `json:"build_finished_at,omitempty"`
}

type DNASBOM struct {
	Available bool   `json:"available"`
	Format    string `json:"format,omitempty"`
	SPDXSha   string `json:"spdx_sha256,omitempty"`
}

type DNASignature struct {
	Algorithm  string `json:"algorithm"`
	KeyID      string `json:"key_id,omitempty"`
	SignedBy   string `json:"signed_by,omitempty"`
	SignedAt   string `json:"signed_at,omitempty"`
	VerifiedAt string `json:"verified_at,omitempty"`
	IsValid    bool   `json:"is_valid"`
}

type DNAFingerprintResponse struct {
	Function               DNAFunction     `json:"function"`
	Fingerprint            DNAFingerprint  `json:"fingerprint"`
	ContentHashSource      string          `json:"content_hash_source"`
	ContentHashConsistency string          `json:"content_hash_consistency"`
	StoredContentHash      string          `json:"stored_content_hash,omitempty"`
	Verification           DNAVerification `json:"verification"`
	Provenance             DNAProvenance   `json:"provenance"`
	SBOM                   DNASBOM         `json:"sbom"`
	Signatures             []DNASignature  `json:"signatures"`
	GeneratedAt            string          `json:"generated_at"`
}

type DNALineageNode struct {
	Version                string `json:"version"`
	ParentVersion          string `json:"parent_version,omitempty"`
	IsStable               bool   `json:"is_stable"`
	IsDeprecated           bool   `json:"is_deprecated"`
	DeprecationDate        string `json:"deprecation_date,omitempty"`
	SunsetDate             string `json:"sunset_date,omitempty"`
	ReleaseNotes           string `json:"release_notes,omitempty"`
	Fingerprint            string `json:"fingerprint,omitempty"`
	ContentHashSource      string `json:"content_hash_source,omitempty"`
	ContentHashConsistency string `json:"content_hash_consistency,omitempty"`
	IsCurrent              bool   `json:"is_current"`
}

type DNAEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type DNALineageResponse struct {
	FunctionID       string           `json:"function_id"`
	Ref              string           `json:"ref"`
	CurrentVersion   string           `json:"current_version,omitempty"`
	Nodes            []DNALineageNode `json:"nodes"`
	Edges            []DNAEdge        `json:"edges"`
	LineageAvailable bool             `json:"lineage_available"`
	Note             string           `json:"note,omitempty"`
	GeneratedAt      string           `json:"generated_at"`
}

type DNAVerifyResponse struct {
	Ref                    string          `json:"ref"`
	Version                string          `json:"version"`
	Match                  bool            `json:"match"`
	Status                 string          `json:"status"`
	ExpectedDigest         string          `json:"expected_digest"`
	RecomputedDigest       string          `json:"recomputed_digest"`
	ExpectedSchema         string          `json:"expected_schema"`
	CurrentSchema          string          `json:"current_schema"`
	Algorithm              string          `json:"algorithm"`
	ContentHashSource      string          `json:"content_hash_source"`
	ContentHashConsistency string          `json:"content_hash_consistency"`
	Completeness           DNACompleteness `json:"completeness"`
	GeneratedAt            string          `json:"generated_at"`
}

func runDNA(args []string, version string, evolution bool, verify, algorithm, schema string, asJSON bool) error {
	author, name, err := resolveAuthorName(args)
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	base := fmt.Sprintf("/v1/functions/%s/%s/dna", url.PathEscape(author), url.PathEscape(name))

	switch {
	case verify != "":
		q := url.Values{}
		q.Set("digest", verify)
		if version != "" {
			q.Set("version", version)
		}
		if algorithm != "" {
			q.Set("algorithm", algorithm)
		}
		if schema != "" {
			q.Set("schema", schema)
		}
		var resp DNAVerifyResponse
		if err := client.Get(base+"/verify?"+q.Encode(), &resp); err != nil {
			return dnaError("verify", err)
		}
		if asJSON || WantJSON() {
			printJSON(resp)
			return nil
		}
		printDNAVerify(author, name, resp)
		return nil

	case evolution:
		var resp DNALineageResponse
		if err := client.Get(base+"/evolution", &resp); err != nil {
			return dnaError("evolution", err)
		}
		if asJSON || WantJSON() {
			printJSON(resp)
			return nil
		}
		printDNAEvolution(author, name, resp)
		return nil

	default:
		path := base
		if version != "" {
			path += "?version=" + url.QueryEscape(version)
		}
		var resp DNAFingerprintResponse
		if err := client.Get(path, &resp); err != nil {
			return dnaError("fingerprint", err)
		}
		if asJSON || WantJSON() {
			printJSON(resp)
			return nil
		}
		printDNAFingerprint(author, name, resp)
		return nil
	}
}

func dnaError(action string, err error) error {
	msg := err.Error()
	if strings.Contains(msg, "404") || strings.Contains(strings.ToLower(msg), "not registered") || strings.Contains(strings.ToLower(msg), "not found") {
		return fmt.Errorf("could not fetch DNA %s: %w\n   → The DNA provenance surface may be disabled on this deployment (requires FUNCTION_DNA_ENABLED=true)", action, err)
	}
	return fmt.Errorf("could not fetch DNA %s: %w", action, err)
}

func printDNAFingerprint(author, name string, r DNAFingerprintResponse) {
	fp := r.Fingerprint
	fmt.Printf("\n🧬 DNA: %s/%s\n", author, name)
	fmt.Println(strings.Repeat("─", 62))
	if r.Function.Version != "" {
		fmt.Printf("  Version:     %s\n", r.Function.Version)
	}
	if r.Function.Runtime != "" {
		fmt.Printf("  Runtime:     %s\n", r.Function.Runtime)
	}
	fmt.Printf("  Digest:      %s\n", fp.Digest)
	fmt.Printf("  Algorithm:   %s\n", fp.Algorithm)
	fmt.Printf("  Schema:      %s\n", fp.Schema)
	if fp.ContentHash != "" {
		fmt.Printf("  Content:     %s\n", fp.ContentHash)
	}
	if fp.ArtifactHash != "" {
		fmt.Printf("  Artifact:    %s\n", fp.ArtifactHash)
	}
	if fp.SourceHash != "" {
		fmt.Printf("  Source:      %s\n", fp.SourceHash)
	}
	fmt.Printf("  Hash source: %s (consistency: %s, verifiable: %v)\n",
		r.ContentHashSource, r.ContentHashConsistency, fp.Completeness.Verifiable)
	if len(fp.Completeness.Present) > 0 {
		fmt.Printf("  Complete:    present=%s missing=%s authoritative=%s\n",
			strings.Join(fp.Completeness.Present, ","),
			strings.Join(fp.Completeness.Missing, ","),
			fp.Completeness.Authoritative)
	}

	v := r.Verification
	if v.Recorded {
		fmt.Printf("\n🔒 Verification\n")
		fmt.Printf("  Overall: %s  content_hash=%v signature=%v malware=%v",
			v.OverallStatus, v.ContentHashVerified, v.SignatureVerified, v.MalwareScanned)
		if v.MalwareStatus != "" {
			fmt.Printf(" (%s)", v.MalwareStatus)
		}
		fmt.Println()
		if v.BlockReason != "" {
			fmt.Printf("  Blocked: %s\n", v.BlockReason)
		}
	}

	fmt.Printf("\n📦 Supply chain\n")
	if r.Provenance.Available {
		fmt.Printf("  Provenance: SLSA level %d (%s)", r.Provenance.SLSALevel, r.Provenance.ProvenanceType)
		if r.Provenance.BuiltBy != "" {
			fmt.Printf(", built by %s", r.Provenance.BuiltBy)
		}
		fmt.Println()
	} else {
		fmt.Printf("  Provenance: unavailable\n")
	}
	if r.SBOM.Available {
		fmt.Printf("  SBOM:       %s (%s)\n", r.SBOM.Format, r.SBOM.SPDXSha)
	} else {
		fmt.Printf("  SBOM:       unavailable\n")
	}
	if len(r.Signatures) == 0 {
		fmt.Printf("  Signatures: none\n")
	} else {
		fmt.Printf("  Signatures: %d\n", len(r.Signatures))
		for _, s := range r.Signatures {
			valid := "invalid"
			if s.IsValid {
				valid = "valid"
			}
			fmt.Printf("    %s %s key=%s by=%s\n", valid, s.Algorithm, s.KeyID, s.SignedBy)
		}
	}
	fmt.Println()
}

func printDNAEvolution(author, name string, r DNALineageResponse) {
	fmt.Printf("\n🧬 DNA Evolution: %s/%s\n", author, name)
	fmt.Println(strings.Repeat("─", 62))
	if r.CurrentVersion != "" {
		fmt.Printf("  Current: %s\n", r.CurrentVersion)
	}
	if !r.LineageAvailable {
		fmt.Println("  ℹ️  Lineage graph not populated for this function.")
	}
	if r.Note != "" {
		fmt.Printf("  Note: %s\n", r.Note)
	}
	if len(r.Nodes) == 0 {
		fmt.Println("  No version nodes found.")
		fmt.Println()
		return
	}
	fmt.Printf("\n  %-14s  %-16s  %-8s  %-8s  %s\n", "VERSION", "FINGERPRINT", "CURRENT", "STABLE", "NOTES")
	for _, n := range r.Nodes {
		fp := n.Fingerprint
		if len(fp) > 14 {
			fp = fp[:14]
		}
		if fp == "" {
			fp = "-"
		}
		cur := ""
		if n.IsCurrent {
			cur = "yes"
		}
		stable := ""
		if n.IsStable {
			stable = "yes"
		}
		note := n.ReleaseNotes
		if n.IsDeprecated {
			note = "[deprecated] " + note
		}
		if n.ParentVersion != "" {
			note = "parent=" + n.ParentVersion + " " + note
		}
		fmt.Printf("  v%-13s  %-16s  %-8s  %-8s  %s\n", n.Version, fp, cur, stable, truncateString(note, 48))
	}
	if len(r.Edges) > 0 {
		fmt.Printf("\n  Edges (%d):\n", len(r.Edges))
		for _, e := range r.Edges {
			fmt.Printf("    %s → %s\n", e.From, e.To)
		}
	}
	fmt.Println()
}

func printDNAVerify(author, name string, r DNAVerifyResponse) {
	fmt.Printf("\n🧬 DNA Verify: %s/%s\n", author, name)
	fmt.Println(strings.Repeat("─", 62))
	result := "❌ MISMATCH"
	if r.Match {
		result = "✅ MATCH"
	}
	fmt.Printf("  Result:        %s (%s)\n", result, r.Status)
	if r.Version != "" {
		fmt.Printf("  Version:       %s\n", r.Version)
	}
	fmt.Printf("  Expected:      %s\n", r.ExpectedDigest)
	fmt.Printf("  Recomputed:    %s\n", r.RecomputedDigest)
	fmt.Printf("  Algorithm:     %s\n", r.Algorithm)
	if r.ExpectedSchema != "" || r.CurrentSchema != "" {
		fmt.Printf("  Schema:        expected=%s current=%s\n", r.ExpectedSchema, r.CurrentSchema)
	}
	fmt.Printf("  Consistency:   %s (%s)\n", r.ContentHashConsistency, r.ContentHashSource)
	fmt.Println()
}
