package commands

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

var billingCmd = &cobra.Command{
	Use:     "billing",
	Aliases: []string{"plan"},
	Short:   "View billing, usage, and manage your subscription",
	Long: `View your subscription, usage rollups, and available plans.

Plan changes (upgrade/downgrade) are handled through the Stripe billing portal:
  ff billing portal

Commands:
  ff billing show      Current subscription (default)
  ff billing usage     Usage rollups for a date range
  ff billing plans     Available plans and pricing
  ff billing portal    Open / print a Stripe billing portal URL
  ff billing cancel    Cancel the current subscription`,
	Example: `  ff billing
  ff billing show
  ff billing usage --start 2026-01-01 --end 2026-01-31
  ff billing plans
  ff billing portal
  ff billing cancel`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runBillingShow(WantJSON())
	},
	SilenceUsage: true,
}

func init() {
	billingCmd.AddCommand(newBillingShowCmd())
	billingCmd.AddCommand(newBillingUsageCmd())
	billingCmd.AddCommand(newBillingPlansCmd())
	billingCmd.AddCommand(newBillingPortalCmd())
	billingCmd.AddCommand(newBillingCancelCmd())
}

func BillingCmd() *cobra.Command {
	return billingCmd
}

// Subscription is the platform's billing.SubscriptionResponse.
type Subscription struct {
	ID                 string `json:"id"`
	TenantID           string `json:"tenant_id"`
	Plan               string `json:"plan"`
	Status             string `json:"status"`
	CurrentPeriodStart string `json:"current_period_start,omitempty"`
	CurrentPeriodEnd   string `json:"current_period_end,omitempty"`
	CancelAtPeriodEnd  bool   `json:"cancel_at_period_end"`
	CanceledAt         string `json:"canceled_at,omitempty"`
	TrialEnd           string `json:"trial_end,omitempty"`
	IsTrialing         bool   `json:"is_trialing"`
	TrialDaysRemaining int    `json:"trial_days_remaining"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
	PaymentMethod      *struct {
		Brand    string `json:"brand"`
		Last4    string `json:"last4"`
		ExpMonth int    `json:"exp_month"`
		ExpYear  int    `json:"exp_year"`
	} `json:"payment_method,omitempty"`
}

func newBillingShowCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:     "show",
		Aliases: []string{"status", "info"},
		Short:   "Show current subscription",
		Long:    `Display the current subscription from GET /v1/billing/subscription.`,
		Example: `  ff billing show
  ff billing show --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBillingShow(asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runBillingShow(asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	var sub Subscription
	if err := client.Get("/v1/billing/subscription", &sub); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "404") || strings.Contains(msg, "No subscription found") {
			if asJSON || WantJSON() {
				printJSON(map[string]any{"plan": "free", "status": "none", "subscription": nil})
				return nil
			}
			fmt.Println("No active subscription (free plan).")
			fmt.Println("   → View available plans: ff billing plans")
			fmt.Println("   → Manage billing:       ff billing portal")
			return nil
		}
		return fmt.Errorf("could not fetch subscription: %w", err)
	}

	if asJSON || WantJSON() {
		printJSON(sub)
		return nil
	}

	plan := sub.Plan
	if plan == "" {
		plan = "free"
	}
	fmt.Printf("\n💳 Subscription\n")
	fmt.Println(strings.Repeat("─", 50))
	fmt.Printf("  Plan:     %s\n", plan)
	fmt.Printf("  Status:   %s\n", sub.Status)
	if sub.CurrentPeriodStart != "" || sub.CurrentPeriodEnd != "" {
		fmt.Printf("  Period:   %s → %s\n", sub.CurrentPeriodStart, sub.CurrentPeriodEnd)
	}
	if sub.CancelAtPeriodEnd {
		fmt.Printf("  ⚠️  Cancels at period end\n")
	}
	if sub.IsTrialing {
		fmt.Printf("  Trial:    %d day(s) remaining\n", sub.TrialDaysRemaining)
	}
	if sub.PaymentMethod != nil {
		fmt.Printf("  Payment:  %s •••• %s (%02d/%d)\n", sub.PaymentMethod.Brand, sub.PaymentMethod.Last4, sub.PaymentMethod.ExpMonth, sub.PaymentMethod.ExpYear)
	}
	fmt.Printf("\n  Manage: ff billing portal\n\n")
	return nil
}

type usageRollup struct {
	EventType     string `json:"event_type"`
	PeriodDate    string `json:"period_date"`
	TotalQuantity int64  `json:"total_quantity"`
}

type usageResponse struct {
	Usage []usageRollup `json:"usage"`
	Start string        `json:"start"`
	End   string        `json:"end"`
}

func newBillingUsageCmd() *cobra.Command {
	var asJSON bool
	var start string
	var end string
	cmd := &cobra.Command{
		Use:   "usage",
		Short: "Show usage rollups for a date range",
		Long: `Show usage rollups from GET /v1/billing/usage.

Dates are YYYY-MM-DD. If omitted, the API defaults to the last 30 days.`,
		Example: `  ff billing usage
  ff billing usage --start 2026-01-01 --end 2026-01-31
  ff billing usage --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBillingUsage(start, end, asJSON)
		},
	}
	cmd.Flags().StringVar(&start, "start", "", "Start date (YYYY-MM-DD)")
	cmd.Flags().StringVar(&end, "end", "", "End date (YYYY-MM-DD)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runBillingUsage(start, end string, asJSON bool) error {
	if start != "" {
		if _, err := time.Parse("2006-01-02", start); err != nil {
			return fmt.Errorf("--start %q must be YYYY-MM-DD", start)
		}
	}
	if end != "" {
		if _, err := time.Parse("2006-01-02", end); err != nil {
			return fmt.Errorf("--end %q must be YYYY-MM-DD", end)
		}
	}
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	q := url.Values{}
	if start != "" {
		q.Set("start", start)
	}
	if end != "" {
		q.Set("end", end)
	}
	path := "/v1/billing/usage"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}

	var resp usageResponse
	if err := client.Get(path, &resp); err != nil {
		return fmt.Errorf("could not fetch usage: %w", err)
	}

	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}

	fmt.Printf("\n📊 Usage (%s → %s)\n", resp.Start, resp.End)
	fmt.Println(strings.Repeat("─", 50))
	if len(resp.Usage) == 0 {
		fmt.Println("  No usage recorded in this range.")
		fmt.Println()
		return nil
	}

	totals := map[string]int64{}
	for _, u := range resp.Usage {
		totals[u.EventType] += u.TotalQuantity
	}
	types := make([]string, 0, len(totals))
	for k := range totals {
		types = append(types, k)
	}
	sort.Strings(types)
	for _, t := range types {
		fmt.Printf("  %-28s %s\n", t, formatNumber(totals[t]))
	}

	fmt.Printf("\n  Daily rows (%d):\n", len(resp.Usage))
	for _, u := range resp.Usage {
		date := u.PeriodDate
		if len(date) >= 10 {
			date = date[:10]
		}
		fmt.Printf("    %s  %-24s %s\n", date, u.EventType, formatNumber(u.TotalQuantity))
	}
	fmt.Println()
	return nil
}

type billingPlan struct {
	ID                    string  `json:"id"`
	Name                  string  `json:"name"`
	Description           string  `json:"description"`
	PriceCents            int     `json:"price_cents"`
	PriceMonthly          float64 `json:"price_monthly"`
	PriceAnnual           float64 `json:"price_annual,omitempty"`
	Currency              string  `json:"currency"`
	BillingCycle          string  `json:"billing_cycle"`
	TierType              string  `json:"tier_type"`
	TrialDays             int     `json:"trial_days"`
	MaxAgents             int     `json:"max_agents"`
	MaxFunctions          int     `json:"max_functions"`
	MaxExecutionsPerMonth int     `json:"max_executions_per_month"`
	IsActive              bool    `json:"is_active"`
}

type plansResponse struct {
	Plans       []billingPlan `json:"plans"`
	Description string        `json:"description"`
}

func newBillingPlansCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "plans",
		Short: "List available plans and pricing",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBillingPlans(asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runBillingPlans(asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	var resp plansResponse
	if err := client.Get("/v1/billing/plans", &resp); err != nil {
		return fmt.Errorf("could not fetch plans: %w", err)
	}

	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}

	fmt.Printf("\n📋 Plans\n")
	fmt.Println(strings.Repeat("─", 60))
	for _, p := range resp.Plans {
		if !p.IsActive {
			continue
		}
		price := "custom"
		if p.PriceMonthly > 0 {
			price = fmt.Sprintf("$%.0f/mo", p.PriceMonthly)
			if p.PriceAnnual > 0 {
				price += fmt.Sprintf(" ($%.0f/yr)", p.PriceAnnual)
			}
		} else if p.PriceCents == 0 {
			price = "free"
		}
		fmt.Printf("  %-18s %-24s %s\n", p.Name, price, p.TierType)
		if p.MaxFunctions > 0 || p.MaxExecutionsPerMonth > 0 {
			fmt.Printf("    functions: %d, executions/mo: %d", p.MaxFunctions, p.MaxExecutionsPerMonth)
			if p.TrialDays > 0 {
				fmt.Printf(", trial: %d days", p.TrialDays)
			}
			fmt.Println()
		}
	}
	if resp.Description != "" {
		fmt.Printf("\n  %s\n", resp.Description)
	}
	fmt.Printf("\n  Change plans: ff billing portal\n\n")
	return nil
}

func newBillingPortalCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "portal",
		Short: "Create a Stripe billing portal session",
		Long:  `Create a Stripe billing portal session and print the URL where you can upgrade, downgrade, update payment details, or view invoices.`,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBillingPortal(asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runBillingPortal(asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	var resp struct {
		URL string `json:"url"`
	}
	if err := client.Post("/v1/billing/portal-session", map[string]any{}, &resp); err != nil {
		return fmt.Errorf("could not create billing portal session: %w", err)
	}
	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}
	if resp.URL == "" {
		return fmt.Errorf("billing portal session returned no URL")
	}
	fmt.Printf("🔗 Billing portal URL:\n%s\n", resp.URL)
	return nil
}

func newBillingCancelCmd() *cobra.Command {
	var immediately bool
	var force bool
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "cancel",
		Short: "Cancel the current subscription",
		Long: `Cancel the current subscription. By default the cancellation takes effect
at the end of the current billing period; use --immediately to cancel now.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBillingCancel(immediately, force, asJSON)
		},
	}
	cmd.Flags().BoolVar(&immediately, "immediately", false, "Cancel immediately instead of at period end")
	cmd.Flags().BoolVar(&force, "force", false, "Skip confirmation prompt")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runBillingCancel(immediately, force, asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	if !force && !YesMode && IsInteractive() {
		when := "at the end of the billing period"
		if immediately {
			when = "immediately"
		}
		if !PromptConfirm(fmt.Sprintf("Cancel subscription %s?", when), false) {
			fmt.Println("Aborted.")
			return nil
		}
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	var resp struct {
		Message string `json:"message"`
	}
	if err := client.Post("/v1/billing/subscription/cancel", map[string]any{"immediately": immediately}, &resp); err != nil {
		return fmt.Errorf("could not cancel subscription: %w", err)
	}
	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}
	if resp.Message == "" {
		resp.Message = "Subscription cancelled"
	}
	fmt.Printf("✅ %s\n", resp.Message)
	return nil
}
