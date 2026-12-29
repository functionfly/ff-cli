package commands

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

var notifyCmd = &cobra.Command{
	Use:     "notifications",
	Aliases: []string{"notify", "alerts"},
	Short:   "View and manage in-app notifications",
	Long: `View and manage your FunctionFly notifications.

The platform exposes in-app notifications only (there is no webhook endpoint
management API):
  GET    /v1/notifications?limit=&offset=&status=&category=&unread_only=true
  GET    /v1/notifications/unread-count
  PATCH  /v1/notifications/{id}/read
  POST   /v1/notifications/read-all
  PATCH  /v1/notifications/{id}            {"status":"archived"}
  DELETE /v1/notifications/{id}`,
	Example: `  ff notifications list
  ff notifications list --unread
  ff notifications unread
  ff notifications read <id>
  ff notifications read-all
  ff notifications archive <id>
  ff notifications delete <id>`,
	SilenceUsage: true,
}

func init() {
	notifyCmd.AddCommand(newNotifyListCmd())
	notifyCmd.AddCommand(newNotifyUnreadCmd())
	notifyCmd.AddCommand(newNotifyReadCmd())
	notifyCmd.AddCommand(newNotifyReadAllCmd())
	notifyCmd.AddCommand(newNotifyArchiveCmd())
	notifyCmd.AddCommand(newNotifyDeleteCmd())
}

func NotifyCmd() *cobra.Command {
	return notifyCmd
}

// Notification mirrors the platform's notification.Notification.
type Notification struct {
	ID        string                 `json:"id"`
	UserID    string                 `json:"user_id"`
	Type      string                 `json:"type"`
	Category  string                 `json:"category"`
	Title     string                 `json:"title"`
	Body      string                 `json:"body"`
	Data      map[string]interface{} `json:"data,omitempty"`
	Channels  []string               `json:"channels,omitempty"`
	Priority  string                 `json:"priority"`
	Status    string                 `json:"status"`
	ReadAt    string                 `json:"read_at,omitempty"`
	SentAt    string                 `json:"sent_at,omitempty"`
	ExpiresAt string                 `json:"expires_at,omitempty"`
	CreatedAt string                 `json:"created_at"`
	UpdatedAt string                 `json:"updated_at"`
}

type NotificationListResponse struct {
	Notifications []Notification `json:"notifications"`
	Total         int            `json:"total"`
	UnreadCount   int            `json:"unread_count"`
}

// --- list ---

func newNotifyListCmd() *cobra.Command {
	var asJSON bool
	var limit int
	var offset int
	var status string
	var category string
	var unreadOnly bool
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List notifications",
		Long:    `List notifications from GET /v1/notifications.`,
		Example: `  ff notifications list
  ff notifications list --unread
  ff notifications list --category security --limit 50
  ff notifications list --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNotifyList(limit, offset, status, category, unreadOnly, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().IntVar(&limit, "limit", 20, "Notifications to return (1-100)")
	cmd.Flags().IntVar(&offset, "offset", 0, "Offset for pagination")
	cmd.Flags().StringVar(&status, "status", "", "Filter by status (e.g. read, sent, archived)")
	cmd.Flags().StringVar(&category, "category", "", "Filter by category (system, security, billing, deployment, ...)")
	cmd.Flags().BoolVar(&unreadOnly, "unread", false, "Only show unread notifications")
	return cmd
}

func runNotifyList(limit, offset int, status, category string, unreadOnly, asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	q := url.Values{}
	q.Set("limit", strconv.Itoa(limit))
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	if status != "" {
		q.Set("status", status)
	}
	if category != "" {
		q.Set("category", category)
	}
	if unreadOnly {
		q.Set("unread_only", "true")
	}
	var resp NotificationListResponse
	if err := client.Get("/v1/notifications?"+q.Encode(), &resp); err != nil {
		return fmt.Errorf("could not list notifications: %w", err)
	}
	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}
	if len(resp.Notifications) == 0 {
		fmt.Println("No notifications.")
		return nil
	}
	fmt.Printf("\n🔔 Notifications (%d shown, %d unread)\n\n", len(resp.Notifications), resp.UnreadCount)
	for _, n := range resp.Notifications {
		read := " "
		if n.ReadAt != "" {
			read = "•"
		}
		ts := shortTime(n.CreatedAt)
		title := truncateString(n.Title, 60)
		fmt.Printf("  %s %-10s %-12s %-10s %s  %s\n", read, n.ID, n.Category, n.Priority, shortTime(ts), title)
		if n.Body != "" && !asJSON {
			fmt.Printf("      %s\n", truncateString(strings.ReplaceAll(n.Body, "\n", " "), 100))
		}
	}
	fmt.Println()
	return nil
}

// --- unread ---

func newNotifyUnreadCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "unread",
		Short: "Show unread notification counts",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNotifyUnread(asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runNotifyUnread(asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	var resp struct {
		Total      int            `json:"total"`
		Unread     int            `json:"unread"`
		ByCategory map[string]int `json:"byCategory"`
	}
	if err := client.Get("/v1/notifications/unread-count", &resp); err != nil {
		return fmt.Errorf("could not fetch unread count: %w", err)
	}
	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}
	fmt.Printf("Unread: %d (total: %d)\n", resp.Unread, resp.Total)
	if len(resp.ByCategory) > 0 {
		fmt.Println("By category:")
		for _, k := range []string{"trust", "revenue", "issues", "messages", "security"} {
			if v, ok := resp.ByCategory[k]; ok {
				fmt.Printf("  %-10s %d\n", k, v)
			}
		}
	}
	return nil
}

// --- read ---

func newNotifyReadCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "read <id>",
		Short: "Mark a notification as read",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNotifyMarkRead(args[0], asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runNotifyMarkRead(id string, asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	var resp map[string]string
	if err := client.Patch("/v1/notifications/"+url.PathEscape(id)+"/read", map[string]any{}, &resp); err != nil {
		return fmt.Errorf("could not mark notification %s as read: %w", id, err)
	}
	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}
	fmt.Printf("✅ Marked %s as read\n", id)
	return nil
}

func newNotifyReadAllCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "read-all",
		Short: "Mark all notifications as read",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNotifyMarkAllRead(asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runNotifyMarkAllRead(asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	var resp map[string]string
	if err := client.Post("/v1/notifications/read-all", map[string]any{}, &resp); err != nil {
		return fmt.Errorf("could not mark all notifications as read: %w", err)
	}
	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}
	fmt.Println("✅ Marked all notifications as read")
	return nil
}

// --- archive ---

func newNotifyArchiveCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "archive <id>",
		Short: "Archive a notification",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNotifyArchive(args[0], asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runNotifyArchive(id string, asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	var resp map[string]string
	if err := client.Patch("/v1/notifications/"+url.PathEscape(id), map[string]any{"status": "archived"}, &resp); err != nil {
		return fmt.Errorf("could not archive notification %s: %w", id, err)
	}
	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}
	fmt.Printf("✅ Archived %s\n", id)
	return nil
}

// --- delete ---

func newNotifyDeleteCmd() *cobra.Command {
	var force bool
	var asJSON bool
	cmd := &cobra.Command{
		Use:     "delete <id>",
		Aliases: []string{"rm"},
		Short:   "Delete a notification",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNotifyDelete(args[0], force, asJSON)
		},
	}
	cmd.Flags().BoolVarP(&force, "force", "f", false, "Skip confirmation")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runNotifyDelete(id string, force, asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	if !force && !YesMode && IsInteractive() {
		if !PromptConfirm(fmt.Sprintf("Delete notification %s?", id), false) {
			fmt.Println("Aborted.")
			return nil
		}
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	var resp map[string]string
	if err := client.Delete("/v1/notifications/"+url.PathEscape(id), &resp); err != nil {
		return fmt.Errorf("could not delete notification %s: %w", id, err)
	}
	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}
	fmt.Printf("✅ Deleted notification %s\n", id)
	return nil
}
