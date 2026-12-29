package commands

import (
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

var userCmd = &cobra.Command{
	Use:     "user",
	Aliases: []string{"profile"},
	Short:   "Manage user profile",
	Long: `View and update your user profile settings.

Update your username, email, and other account settings. Some changes
may require re-authentication.`,
	Example: `  ff user show
  ff user update --username new-name
  ff user update --email new@example.com
  ff user settings`,
	SilenceUsage: true,
}

func init() {
	userCmd.AddCommand(newUserShowCmd())
	userCmd.AddCommand(newUserUpdateCmd())
	userCmd.AddCommand(newUserSettingsCmd())
}

func UserCmd() *cobra.Command {
	return userCmd
}

// UserProfile mirrors the GET /v1/users/me response (camelCase dates,
// "avatar" rather than "avatar_url").
type UserProfile struct {
	ID          string `json:"id"`
	TenantID    string `json:"tenantId,omitempty"`
	Username    string `json:"username"`
	Name        string `json:"name,omitempty"`
	Email       string `json:"email"`
	Avatar      string `json:"avatar,omitempty"`
	Plan        string `json:"plan,omitempty"`
	Bio         string `json:"bio,omitempty"`
	Location    string `json:"location,omitempty"`
	Website     string `json:"website,omitempty"`
	JobTitle    string `json:"jobTitle,omitempty"`
	CompanyName string `json:"companyName,omitempty"`
	Role        string `json:"role,omitempty"`
	CreatedAt   string `json:"createdAt,omitempty"`
	UpdatedAt   string `json:"updatedAt,omitempty"`
}

func newUserShowCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:     "show",
		Aliases: []string{"info", "get"},
		Short:   "Show current user profile",
		Long:    `Display the current user's profile information from the API.`,
		Example: `  ff user show
  ff user show --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUserShow(asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runUserShow(asJSON bool) error {
	creds, err := requireAuth()
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	var profile UserProfile
	if err := client.Get("/v1/users/me", &profile); err != nil {
		return fmt.Errorf("could not fetch profile: %w", err)
	}

	if asJSON || WantJSON() {
		printJSON(profile)
		return nil
	}

	fmt.Printf("\n👤 %s\n", profile.Username)
	fmt.Println(strings.Repeat("─", 50))
	fmt.Printf("  ID:       %s\n", profile.ID)
	fmt.Printf("  Email:    %s\n", profile.Email)
	if provider := creds.User.Provider; provider != "" {
		fmt.Printf("  Provider: %s\n", provider)
	}
	if profile.Plan != "" {
		fmt.Printf("  Plan:     %s\n", planDisplayName(profile.Plan))
	} else if creds.User.Plan != "" {
		fmt.Printf("  Plan:     %s\n", planDisplayName(creds.User.Plan))
	}
	if profile.Avatar != "" {
		fmt.Printf("  Avatar:   %s\n", profile.Avatar)
	}
	if profile.CompanyName != "" {
		fmt.Printf("  Company:  %s\n", profile.CompanyName)
	}
	if profile.Bio != "" {
		fmt.Printf("  Bio:      %s\n", profile.Bio)
	}
	if profile.Website != "" {
		fmt.Printf("  Website:  %s\n", profile.Website)
	}
	if profile.Location != "" {
		fmt.Printf("  Location: %s\n", profile.Location)
	}
	if profile.Role != "" {
		fmt.Printf("  Role:     %s\n", profile.Role)
	}
	fmt.Printf("  Namespace: fx://%s/*\n", profile.Username)
	if profile.CreatedAt != "" {
		fmt.Printf("  Created:  %s\n", profile.CreatedAt)
	}

	fmt.Println()
	return nil
}

func newUserUpdateCmd() *cobra.Command {
	var username string
	var email string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update user profile",
		Long: `Update your username. Changing the username updates your public
namespace (fx://username/*). The API does not accept email changes through
this endpoint — manage your email in the account dashboard.`,
		Example: `  ff user update --username new-name
  ff user update --username new-name --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUserUpdate(username, email, asJSON)
		},
	}
	cmd.Flags().StringVar(&username, "username", "", "New username")
	cmd.Flags().StringVar(&email, "email", "", "Not supported by the API (kept for compatibility; returns an error)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runUserUpdate(username, email string, asJSON bool) error {
	if email != "" {
		return fmt.Errorf("--email is not supported by PATCH /v1/users/me; change your email in the account dashboard")
	}
	if username == "" {
		return fmt.Errorf("specify --username")
	}

	_, err := requireAuth()
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	body := map[string]interface{}{"username": username}

	var resp struct {
		Message string      `json:"message"`
		User    UserProfile `json:"user"`
	}
	if err := client.Patch("/v1/users/me", body, &resp); err != nil {
		return fmt.Errorf("could not update profile: %w", err)
	}

	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}

	fmt.Printf("✅ Profile updated\n")
	if resp.User.Username != "" {
		fmt.Printf("   Username:  %s\n", resp.User.Username)
		fmt.Printf("   Namespace: fx://%s/*\n", resp.User.Username)
	}
	return nil
}

func newUserSettingsCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "settings",
		Short: "View and manage account settings",
		Long:  `Display current account settings and preferences.`,
		Example: `  ff user settings
  ff user settings --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUserSettings(asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// UserSettingsResponse mirrors GET /v1/users/me/settings.
type UserSettingsResponse struct {
	ID        string                 `json:"id"`
	Username  string                 `json:"username"`
	Name      string                 `json:"name,omitempty"`
	Email     string                 `json:"email,omitempty"`
	Avatar    string                 `json:"avatar,omitempty"`
	Bio       string                 `json:"bio,omitempty"`
	CreatedAt string                 `json:"createdAt,omitempty"`
	Settings  map[string]interface{} `json:"settings"`
}

func runUserSettings(asJSON bool) error {
	_, err := requireAuth()
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	var payload UserSettingsResponse
	if err := client.Get("/v1/users/me/settings", &payload); err != nil {
		return fmt.Errorf("could not fetch settings: %w", err)
	}

	if asJSON || WantJSON() {
		printJSON(payload)
		return nil
	}

	fmt.Printf("\n⚙️  Account Settings\n")
	fmt.Println(strings.Repeat("─", 50))
	if payload.Username != "" {
		fmt.Printf("  Username: %s\n", payload.Username)
	}
	if payload.Email != "" {
		fmt.Printf("  Email:    %s\n", payload.Email)
	}
	if len(payload.Settings) > 0 {
		fmt.Println()
		keys := make([]string, 0, len(payload.Settings))
		for k := range payload.Settings {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := payload.Settings[k]
			var shown string
			switch tv := v.(type) {
			case bool:
				shown = boolLabel(tv)
			case string:
				shown = tv
			default:
				shown = fmt.Sprintf("%v", v)
			}
			fmt.Printf("  %-30s %s\n", k, shown)
		}
	}
	fmt.Printf("\n  Manage settings at: https://functionfly.com/settings\n")
	fmt.Println()
	return nil
}

func boolLabel(v bool) string {
	if v {
		return "✅ on"
	}
	return "❌ off"
}
