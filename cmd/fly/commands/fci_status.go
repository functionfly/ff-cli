package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func NewFCIStatusCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show installed implants for the current tenant",
		Long: `List every implant installed for the current tenant with its
version, health, last-action timestamp, OAuth expiry, and any
available updates.`,
		Example: `  ff fci status
  ff fci status --json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFCIStatus()
		},
	}
	return cmd
}

type implantStatus struct {
	ID          string    `json:"id"`
	Version     string    `json:"version"`
	Health      string    `json:"health"`
	LastAction  time.Time `json:"lastAction"`
	OAuthExpiry time.Time `json:"oauthExpiry"`
	UpdateAvail string    `json:"updateAvailable"`
	ActionsRun  int64     `json:"actionsRun"`
}

func runFCIStatus() error {
	base, err := apiBaseURL()
	if err != nil {
		return err
	}
	endpoint := strings.TrimRight(base, "/") + "/v1/capabilities/installed"
	req, err := http.NewRequestWithContext(context.Background(), "GET", endpoint, nil)
	if err != nil {
		return err
	}
	if c, err := LoadCredentials(); err == nil && c != nil && c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetch status: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("fetch status: HTTP %d — %s", resp.StatusCode, string(body))
	}

	var payload struct {
		Implants []implantStatus `json:"implants"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return fmt.Errorf("decode: %w", err)
	}

	if WantJSON() {
		out, _ := json.MarshalIndent(payload, "", "  ")
		fmt.Println(string(out))
		return nil
	}

	if len(payload.Implants) == 0 {
		fmt.Println("No implants installed.")
		return nil
	}

	fmt.Printf("%-24s %-10s %-8s %-22s %-22s %s\n", "ID", "VERSION", "HEALTH", "LAST ACTION", "OAUTH EXPIRES", "UPDATE")
	fmt.Println(strings.Repeat("─", 110))
	for _, i := range payload.Implants {
		update := "—"
		if i.UpdateAvail != "" {
			update = i.UpdateAvail
		}
		fmt.Printf("%-24s %-10s %-8s %-22s %-22s %s\n",
			truncateID(i.ID, 24),
			truncateID(i.Version, 10),
			truncateID(i.Health, 8),
			i.LastAction.Format("2006-01-02 15:04:05"),
			i.OAuthExpiry.Format("2006-01-02 15:04:05"),
			update,
		)
	}
	return nil
}

func truncateID(s string, max int) string {
	if len(s) <= max {
		return s
	}
	if max <= 3 {
		return s[:max]
	}
	return s[:max-1] + "…"
}
