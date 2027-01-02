package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func NewFCIDoctorCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose broken implant installations for the current tenant",
		Long: `Inspect every implant installed for the current tenant and surface
common issues: expired OAuth tokens, missing permissions, unreachable
base URLs, outdated versions.`,
		Example: `  ff fci doctor`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFCIDoctor()
		},
	}
	return cmd
}

type implantHealth struct {
	ID            string    `json:"id"`
	Version       string    `json:"version"`
	BaseURL       string    `json:"baseUrl"`
	OAuthExpiry   time.Time `json:"oauthExpiry"`
	MissingScopes []string  `json:"missingScopes"`
	Reachable     bool      `json:"reachable"`
	UpdateAvail   string    `json:"updateAvailable"`
}

func runFCIDoctor() error {
	// 1. Stack-health preflight against /api/capabilities/doctor so the
	// CLI surfaces "feature off" vs "service down" cleanly. This is the
	// probe wired in internal/api/routes_capability_doctor.go for the
	// pre-launch Step 3 evidence.
	doctor, derr := fetchDoctorReport()
	if derr != nil {
		fmt.Fprintf(os.Stderr, "doctor preflight: %v\n", derr)
	} else {
		if !doctor.FeatureEnabled {
			fmt.Println("ℹ️  Capability Implants feature is disabled on this orchestrator (CAPABILITY_IMPLANTS_ENABLED=false).")
			fmt.Println("    Local implants cannot be diagnosed until the feature is enabled.")
		} else if !doctor.OK {
			fmt.Println("⚠️  Capability Implants stack is degraded:")
			printDoctorComponents(os.Stdout, doctor)
		}
	}

	// 2. Installed-implant health. Use the correct /api/capabilities/installed
	// endpoint (was incorrectly /api/capabilities?installed=1, which 404s).
	implants, err := fetchInstalledImplants()
	if err != nil {
		return err
	}
	if len(implants) == 0 {
		fmt.Println("No implants installed for the current tenant.")
		return nil
	}

	type finding struct {
		ID      string `json:"id"`
		Level   string `json:"level"`
		Message string `json:"message"`
	}
	var findings []finding

	now := time.Now()
	for _, imp := range implants {
		if !imp.Reachable {
			findings = append(findings, finding{imp.ID, "error", fmt.Sprintf("base URL %s is unreachable", imp.BaseURL)})
		}
		if imp.OAuthExpiry.Before(now) {
			findings = append(findings, finding{imp.ID, "error", fmt.Sprintf("OAuth token expired at %s", imp.OAuthExpiry.Format(time.RFC3339))})
		} else if imp.OAuthExpiry.Before(now.Add(72 * time.Hour)) {
			findings = append(findings, finding{imp.ID, "warn", fmt.Sprintf("OAuth token expires %s", imp.OAuthExpiry.Format(time.RFC3339))})
		}
		for _, scope := range imp.MissingScopes {
			findings = append(findings, finding{imp.ID, "warn", fmt.Sprintf("missing scope: %s", scope)})
		}
		if imp.UpdateAvail != "" {
			findings = append(findings, finding{imp.ID, "info", fmt.Sprintf("update available: %s → %s", imp.Version, imp.UpdateAvail)})
		}
	}

	if WantJSON() {
		out, _ := json.MarshalIndent(struct {
			Implants []implantHealth `json:"implants"`
			Findings []finding       `json:"findings"`
		}{implants, findings}, "", "  ")
		fmt.Println(string(out))
		return nil
	}

	fmt.Printf("🔍 Doctor report (%d implant(s))\n\n", len(implants))
	for _, imp := range implants {
		status := "✅"
		if !imp.Reachable {
			status = "❌"
		}
		fmt.Printf("%s %s @ %s\n", status, imp.ID, imp.Version)
		fmt.Printf("   base:        %s\n", imp.BaseURL)
		fmt.Printf("   reachable:   %t\n", imp.Reachable)
		fmt.Printf("   oauth exp:   %s\n", imp.OAuthExpiry.Format(time.RFC3339))
		if len(imp.MissingScopes) > 0 {
			fmt.Printf("   missing:     %s\n", strings.Join(imp.MissingScopes, ", "))
		}
		if imp.UpdateAvail != "" {
			fmt.Printf("   update:      %s\n", imp.UpdateAvail)
		}
		fmt.Println()
	}
	if len(findings) > 0 {
		fmt.Println("Findings:")
		for _, f := range findings {
			fmt.Printf("  [%s] %s — %s\n", strings.ToUpper(f.Level), f.ID, f.Message)
		}
	} else {
		fmt.Println("✅ All implants healthy.")
	}
	return nil
}

func fetchInstalledImplants() ([]implantHealth, error) {
	base, err := apiBaseURL()
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimRight(base, "/") + "/v1/capabilities/installed"
	req, err := http.NewRequestWithContext(context.Background(), "GET", endpoint, nil)
	if err != nil {
		return nil, err
	}
	if t, err := LoadCredentials(); err == nil && t != nil && t.Token != "" {
		req.Header.Set("Authorization", "Bearer "+t.Token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch implants: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("fetch implants: HTTP %d — %s", resp.StatusCode, string(body))
	}
	var payload []implantHealth
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode implants: %w", err)
	}
	return payload, nil
}

// doctorReport mirrors the JSON body returned by GET /v1/capabilities/doctor.
type doctorReport struct {
	OK             bool           `json:"ok"`
	FeatureEnabled bool           `json:"featureEnabled"`
	Components     map[string]any `json:"components"`
}

func fetchDoctorReport() (doctorReport, error) {
	var report doctorReport
	base, err := apiBaseURL()
	if err != nil {
		return report, err
	}
	endpoint := strings.TrimRight(base, "/") + "/v1/capabilities/doctor"
	req, err := http.NewRequestWithContext(context.Background(), "GET", endpoint, nil)
	if err != nil {
		return report, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return report, fmt.Errorf("fetch doctor: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		body, _ := io.ReadAll(resp.Body)
		return report, fmt.Errorf("doctor: HTTP %d — %s", resp.StatusCode, string(body))
	}
	if err := json.NewDecoder(resp.Body).Decode(&report); err != nil {
		return report, fmt.Errorf("decode doctor: %w", err)
	}
	return report, nil
}

func printDoctorComponents(w io.Writer, r doctorReport) {
	for name, value := range r.Components {
		fmt.Fprintf(w, "    • %s: %v\n", name, value)
	}
}
