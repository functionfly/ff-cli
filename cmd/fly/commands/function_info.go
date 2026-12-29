package commands

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func newFunctionInfoCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "info [author/name]",
		Short: "Show detailed function information",
		Long: `Display an aggregated view of a deployed function: metadata, active
version, version history, usage stats (24h), trust score, and review count.

This is a single-pane view combining data from the public registry endpoints:
  GET /v1/functions/{author}/{name}
  GET /v1/functions/{author}/{name}/versions
  GET /v1/functions/{author}/{name}/stats
  GET /v1/functions/{author}/{name}/trust
  GET /v1/functions/{author}/{name}/reviews`,
		Example: `  ff function info
  ff function info alice/my-fn
  ff function info alice/my-fn --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFunctionInfo(args, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// FunctionMetadata mirrors the payload of GET /v1/functions/{author}/{name}
// (registry.RegistryFunction.ToInfoWithRating).
type FunctionMetadata struct {
	ID                 string   `json:"id"`
	Author             string   `json:"author"`
	Name               string   `json:"name"`
	Version            string   `json:"version"`
	Visibility         string   `json:"visibility"`
	Runtime            string   `json:"runtime"`
	Title              string   `json:"title,omitempty"`
	Description        string   `json:"description,omitempty"`
	Category           string   `json:"category,omitempty"`
	Purpose            string   `json:"purpose,omitempty"`
	Company            string   `json:"company,omitempty"`
	Tags               []string `json:"tags,omitempty"`
	PricePerCall       float64  `json:"price_per_call"`
	PopularityScore    float64  `json:"popularity_score"`
	ReliabilityScore   float64  `json:"reliability_score"`
	DeterministicScore float64  `json:"deterministic_score"`
	OverallScore       float64  `json:"overall_score"`
	TotalRatings       int      `json:"total_ratings"`
	Deterministic      bool     `json:"deterministic"`
	CacheTTL           int      `json:"cache_ttl"`
	TimeoutMS          int      `json:"timeout_ms"`
	MemoryMB           int      `json:"memory_mb"`
	SideEffects        string   `json:"side_effects,omitempty"`
	Idempotent         bool     `json:"idempotent"`
	Verified           bool     `json:"verified"`
	LikeCount          int      `json:"like_count"`
	RemixCount         int      `json:"remix_count"`
	CreatedAt          string   `json:"created_at,omitempty"`
	UpdatedAt          string   `json:"updated_at,omitempty"`
}

// FunctionVersion mirrors the publicFunctionVersion returned by
// GET /v1/functions/{author}/{name}/versions.
type FunctionVersion struct {
	ID                string  `json:"id"`
	FunctionID        string  `json:"function_id"`
	Version           string  `json:"version"`
	VersionState      string  `json:"version_state"`
	Runtime           string  `json:"runtime"`
	TimeoutMs         int     `json:"timeout_ms"`
	MemoryMB          int     `json:"memory_mb"`
	Deterministic     bool    `json:"deterministic"`
	CacheTTL          int     `json:"cache_ttl"`
	SideEffects       string  `json:"side_effects"`
	Idempotent        bool    `json:"idempotent"`
	ContentHash       string  `json:"content_hash"`
	SourceHash        string  `json:"source_hash"`
	BundleSize        int32   `json:"bundle_size"`
	PublishedAt       string  `json:"published_at"`
	UpdatedAt         string  `json:"updated_at"`
	IsActive          bool    `json:"is_active"`
	PlacementMode     string  `json:"placement_mode"`
	EdgePreWarm       bool    `json:"edge_pre_warm"`
	DeprecationReason string  `json:"deprecation_reason,omitempty"`
	ReplacedByVersion string  `json:"replaced_by_version,omitempty"`
	MigrationGuide    string  `json:"migration_guide,omitempty"`
	ArchivedAt        *string `json:"archived_at,omitempty"`
}

// FunctionReview mirrors storage/registry.RegistryFunctionReview.
type FunctionReview struct {
	ID        string `json:"id"`
	Stars     int    `json:"stars"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Username  string `json:"username,omitempty"`
	UserName  string `json:"user_name,omitempty"`
	CreatedAt string `json:"created_at"`
}

// FunctionReviewsResponse mirrors GET /v1/functions/{author}/{name}/reviews.
type FunctionReviewsResponse struct {
	OK      bool             `json:"ok"`
	Reviews []FunctionReview `json:"reviews"`
	Total   int              `json:"total"`
	Limit   int              `json:"limit"`
	Offset  int              `json:"offset"`
}

// FunctionInfo is the aggregated single-pane view.
type FunctionInfo struct {
	Function FunctionMetadata         `json:"function"`
	Versions []FunctionVersion        `json:"versions,omitempty"`
	Stats    *StatsResponse           `json:"stats,omitempty"`
	Trust    *TrustScoreResponse      `json:"trust,omitempty"`
	Reviews  *FunctionReviewsResponse `json:"reviews,omitempty"`
}

func runFunctionInfo(args []string, asJSON bool) error {
	author, name, err := resolveAuthorName(args)
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	info := FunctionInfo{}

	// 1. Function metadata (required)
	var fn FunctionMetadata
	fnPath := fmt.Sprintf("/v1/functions/%s/%s", author, name)
	if err := client.Get(fnPath, &fn); err != nil {
		return fmt.Errorf("could not fetch function info: %w", err)
	}
	if fn.Author == "" {
		fn.Author = author
	}
	if fn.Name == "" {
		fn.Name = name
	}
	info.Function = fn

	// 2. Versions (public endpoint returns a bare JSON array; non-fatal)
	var versions []FunctionVersion
	verPath := fmt.Sprintf("/v1/functions/%s/%s/versions", author, name)
	if err := client.Get(verPath, &versions); err == nil {
		info.Versions = versions
	}

	// 3. Stats (fixed 24h window; non-fatal)
	var stats StatsResponse
	statsPath := fmt.Sprintf("/v1/functions/%s/%s/stats", author, name)
	if err := client.Get(statsPath, &stats); err == nil {
		info.Stats = &stats
	}

	// 4. Trust score (non-fatal)
	var trust TrustScoreResponse
	trustPath := fmt.Sprintf("/v1/functions/%s/%s/trust", author, name)
	if err := client.Get(trustPath, &trust); err == nil {
		info.Trust = &trust
	}

	// 5. Reviews (non-fatal)
	var reviews FunctionReviewsResponse
	reviewsPath := fmt.Sprintf("/v1/functions/%s/%s/reviews?limit=5&offset=0", author, name)
	if err := client.Get(reviewsPath, &reviews); err == nil {
		info.Reviews = &reviews
	}

	if asJSON || WantJSON() {
		printJSON(info)
		return nil
	}

	printFunctionInfo(info)
	return nil
}

func printFunctionInfo(info FunctionInfo) {
	fn := info.Function
	fmt.Printf("\n📦 %s/%s\n", fn.Author, fn.Name)
	fmt.Println(strings.Repeat("─", 60))

	// Metadata
	fmt.Printf("  ID:            %s\n", fn.ID)
	if fn.Version != "" {
		fmt.Printf("  Version:       %s\n", fn.Version)
	}
	if fn.Visibility != "" {
		fmt.Printf("  Visibility:    %s\n", fn.Visibility)
	}
	if fn.Runtime != "" {
		fmt.Printf("  Runtime:       %s\n", fn.Runtime)
	}
	if fn.Title != "" {
		fmt.Printf("  Title:         %s\n", fn.Title)
	}
	if fn.Description != "" {
		fmt.Printf("  Description:   %s\n", fn.Description)
	}
	if fn.Category != "" {
		fmt.Printf("  Category:      %s\n", fn.Category)
	}
	if fn.Deterministic {
		fmt.Printf("  Deterministic: yes\n")
	}
	if fn.Idempotent {
		fmt.Printf("  Idempotent:    yes\n")
	}
	if fn.SideEffects != "" {
		fmt.Printf("  Side effects:  %s\n", fn.SideEffects)
	}
	if fn.TimeoutMS > 0 {
		fmt.Printf("  Timeout:       %d ms\n", fn.TimeoutMS)
	}
	if fn.MemoryMB > 0 {
		fmt.Printf("  Memory:        %d MB\n", fn.MemoryMB)
	}
	if fn.CacheTTL > 0 {
		fmt.Printf("  Cache TTL:     %d s\n", fn.CacheTTL)
	}
	if fn.Verified {
		fmt.Printf("  Verified:      yes\n")
	}
	if fn.LikeCount > 0 || fn.RemixCount > 0 {
		fmt.Printf("  Likes/remixes: %d / %d\n", fn.LikeCount, fn.RemixCount)
	}
	if fn.UpdatedAt != "" {
		fmt.Printf("  Updated:       %s\n", fn.UpdatedAt)
	}

	// Trust score
	if info.Trust != nil {
		t := info.Trust
		fmt.Printf("\n🔒 Trust Score\n")
		fmt.Printf("  Score: %.1f/100", t.TrustScore)
		if t.TrustTier != "" {
			fmt.Printf(" (%s)", t.TrustTier)
		}
		fmt.Println()
		if t.IsVerified {
			fmt.Printf("  Verified: yes")
			if t.VerificationLevel != "" {
				fmt.Printf(" (%s)", t.VerificationLevel)
			}
			fmt.Println()
		}
		if t.Metrics.TotalCalls > 0 {
			fmt.Printf("  Calls (window): %d  success: %.1f%%  p95: %dms\n",
				t.Metrics.TotalCalls, t.Metrics.SuccessRate, t.Metrics.P95LatencyMs)
		}
	}

	// Stats (24h)
	if info.Stats != nil {
		s := info.Stats
		fmt.Printf("\n📊 Stats (last 24h)\n")
		fmt.Printf("  Calls:        %s\n", formatNumber(s.TotalCalls))
		fmt.Printf("  Success rate: %.2f%%\n", successRatePercent(s.SuccessRate))
		fmt.Printf("  Avg latency:  %.0f ms\n", s.AvgLatencyMs)
		if s.P95LatencyMs > 0 {
			fmt.Printf("  P95 latency:  %.0f ms\n", s.P95LatencyMs)
		}
	}

	// Reviews
	if info.Reviews != nil && info.Reviews.Total > 0 {
		r := info.Reviews
		fmt.Printf("\n⭐ Reviews (%d total)\n", r.Total)
		for i, rev := range r.Reviews {
			if i >= 3 {
				break
			}
			who := rev.Username
			if who == "" {
				who = rev.UserName
			}
			title := rev.Title
			if title == "" {
				title = truncateString(rev.Body, 60)
			}
			fmt.Printf("  %d★ %s — %s\n", rev.Stars, who, title)
		}
	}

	// Versions
	if len(info.Versions) > 0 {
		fmt.Printf("\n📋 Versions (%d)\n", len(info.Versions))
		for _, v := range info.Versions {
			active := ""
			if v.IsActive {
				active = " ← active"
			}
			hash := v.ContentHash
			if hash == "" {
				hash = v.SourceHash
			}
			if len(hash) > 8 {
				hash = hash[:8]
			}
			deployed := v.PublishedAt
			if len(deployed) > 10 {
				deployed = deployed[:10]
			}
			state := v.VersionState
			if state == "" {
				state = "-"
			}
			fmt.Printf("  v%-10s  %-10s  %s  %s%s\n", v.Version, state, hash, deployed, active)
		}
	}

	fmt.Println()
}

func scoreToGrade(score float64) string {
	switch {
	case score >= 90:
		return "A"
	case score >= 80:
		return "B"
	case score >= 70:
		return "C"
	case score >= 60:
		return "D"
	default:
		return "F"
	}
}
