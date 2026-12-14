package commands

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

func newVaultAICmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ai-connections",
		Short: "Manage AI provider connections",
		Long:  "Create, list, update, and delete AI provider connections (OpenAI, Anthropic, MiniMax, etc.)",
	}
	cmd.AddCommand(
		newVaultAIListCmd(),
		newVaultAICreateCmd(),
		newVaultAIUpdateCmd(),
		newVaultAIDeleteCmd(),
	)
	return cmd
}

type AIConnectionInfo struct {
	ID                   string   `json:"id"`
	Provider             string   `json:"provider"`
	AuthType             string   `json:"auth_type"`
	Name                 string   `json:"name"`
	Status               string   `json:"status"`
	Models               []string `json:"models"`
	Priority             int      `json:"priority"`
	IsDefault            bool     `json:"is_default"`
	HasAPIKey            bool     `json:"has_api_key"`
	TokenBalance         float64  `json:"token_balance,omitempty"`
	MonthlyBudgetCents   int      `json:"monthly_budget_cents,omitempty"`
}

func newVaultAIListCmd() *cobra.Command {
	var provider string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List AI connections",
		RunE: func(cmd *cobra.Command, args []string) error {
			creds, err := requireAuth()
			if err != nil {
				return err
			}
			client, err := NewAPIClient()
			if err != nil {
				return err
			}

			path := "/v1/vault/ai-connections"
			if provider != "" {
				path = path + "?provider=" + provider
			}

			var result struct {
				Connections []AIConnectionInfo `json:"connections"`
				Total       int              `json:"total"`
			}
			if err := client.Get(path, &result); err != nil {
				return fmt.Errorf("could not fetch AI connections: %w", err)
			}

			if len(result.Connections) == 0 {
				fmt.Println("No AI connections found.")
				fmt.Println("   → Use: ff secrets vault ai-connections create")
				return nil
			}

			fmt.Printf("AI Connections for %s:\n\n", creds.User.Username)
			for _, c := range result.Connections {
				status := "✓"
				if c.Status != "active" {
					status = "✗"
				}
				budget := ""
				if c.MonthlyBudgetCents > 0 {
					budget = fmt.Sprintf(" (budget: $%.2f/mo)", float64(c.MonthlyBudgetCents)/100)
				}
				defaultMark := ""
				if c.IsDefault {
					defaultMark = " [default]"
				}
				fmt.Printf("  %s %s/%s%s%s\n", status, c.Provider, c.Name, defaultMark, budget)
			}
			fmt.Printf("\n%d connection(s)\n", len(result.Connections))
			return nil
		},
	}
	cmd.Flags().StringVar(&provider, "provider", "", "Filter by provider (openai, anthropic, minimax, etc.)")
	return cmd
}

func newVaultAICreateCmd() *cobra.Command {
	var (
		provider         string
		authType         string
		name             string
		apiKey           string
		models           []string
		priority         int
		isDefault        bool
		monthlyBudget    float64
	)
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create an AI connection",
		RunE: func(cmd *cobra.Command, args []string) error {
			if provider == "" {
				return fmt.Errorf("--provider is required (openai, anthropic, minimax, mimo)")
			}
			if authType == "" {
				authType = "api_key"
			}

			_, err := requireAuth()
			if err != nil {
				return err
			}
			client, err := NewAPIClient()
			if err != nil {
				return err
			}

			body := map[string]interface{}{
				"provider":   provider,
				"auth_type": authType,
				"priority":  priority,
				"is_default": isDefault,
			}
			if name != "" {
				body["name"] = name
			}
			if apiKey != "" {
				body["api_key"] = apiKey
			}
			if len(models) > 0 {
				body["models"] = models
			}
			if monthlyBudget > 0 {
				body["monthly_budget_cents"] = int(monthlyBudget * 100)
			}

			var result AIConnectionInfo
			path := "/v1/vault/ai-connections"
			if err := client.Post(path, body, &result); err != nil {
				return fmt.Errorf("could not create AI connection: %w", err)
			}

			fmt.Printf("✅ Created AI connection: %s/%s\n", result.Provider, result.Name)
			fmt.Printf("   ID: %s\n", result.ID)
			return nil
		},
	}
	cmd.Flags().StringVar(&provider, "provider", "", "AI provider (required)")
	cmd.Flags().StringVar(&authType, "auth-type", "api_key", "Auth type (api_key, token_plan, oauth, subscription)")
	cmd.Flags().StringVar(&name, "name", "", "Connection name")
	cmd.Flags().StringVar(&apiKey, "api-key", "", "API key (will be encrypted)")
	cmd.Flags().StringSliceVar(&models, "models", nil, "Enabled models")
	cmd.Flags().IntVar(&priority, "priority", 1, "Priority (lower = preferred)")
	cmd.Flags().BoolVar(&isDefault, "default", false, "Set as default connection")
	cmd.Flags().Float64Var(&monthlyBudget, "budget", 0, "Monthly budget in dollars")
	cmd.MarkFlagRequired("provider")
	return cmd
}

func newVaultAIUpdateCmd() *cobra.Command {
	var (
		id              string
		name            string
		apiKey          string
		models          []string
		priority        int
		isDefault       bool
		monthlyBudget   float64
		status          string
	)
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update an AI connection",
		RunE: func(cmd *cobra.Command, args []string) error {
			if id == "" {
				return fmt.Errorf("--id is required")
			}
			client, err := NewAPIClient()
			if err != nil {
				return err
			}

			body := map[string]interface{}{}
			if name != "" {
				body["name"] = name
			}
			if apiKey != "" {
				body["api_key"] = apiKey
			}
			if len(models) > 0 {
				body["models"] = models
			}
			if priority > 0 {
				body["priority"] = priority
			}
			if cmd.Flags().Changed("default") {
				body["is_default"] = isDefault
			}
			if monthlyBudget > 0 {
				body["monthly_budget_cents"] = int(monthlyBudget * 100)
			}
			if status != "" {
				body["status"] = status
			}

			var result AIConnectionInfo
			path := fmt.Sprintf("/v1/vault/ai-connections/%s", id)
			if err := client.Patch(path, body, &result); err != nil {
				return fmt.Errorf("could not update AI connection: %w", err)
			}

			fmt.Printf("✅ Updated AI connection: %s/%s\n", result.Provider, result.Name)
			return nil
		},
	}
	cmd.Flags().StringVar(&id, "id", "", "Connection ID (required)")
	cmd.Flags().StringVar(&name, "name", "", "Connection name")
	cmd.Flags().StringVar(&apiKey, "api-key", "", "New API key")
	cmd.Flags().StringSliceVar(&models, "models", nil, "Enabled models")
	cmd.Flags().IntVar(&priority, "priority", 0, "Priority")
	cmd.Flags().BoolVar(&isDefault, "default", false, "Set as default")
	cmd.Flags().Float64Var(&monthlyBudget, "budget", 0, "Monthly budget in dollars")
	cmd.Flags().StringVar(&status, "status", "", "Status (active, inactive, error)")
	cmd.MarkFlagRequired("id")
	return cmd
}

func newVaultAIDeleteCmd() *cobra.Command {
	var id string
	cmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete an AI connection",
		RunE: func(cmd *cobra.Command, args []string) error {
			if id == "" {
				return fmt.Errorf("--id is required")
			}
			if !confirm(fmt.Sprintf("Delete AI connection %s?", id)) {
				fmt.Println("Cancelled.")
				os.Exit(0)
			}

			client, err := NewAPIClient()
			if err != nil {
				return err
			}

			path := fmt.Sprintf("/v1/vault/ai-connections/%s", id)
			if err := client.Delete(path, nil); err != nil {
				return fmt.Errorf("could not delete AI connection: %w", err)
			}

			fmt.Printf("✅ Deleted AI connection: %s\n", id)
			return nil
		},
	}
	cmd.Flags().StringVar(&id, "id", "", "Connection ID (required)")
	cmd.MarkFlagRequired("id")
	return cmd
}

func confirm(msg string) bool {
	fmt.Printf("%s [y/N] ", msg)
	var response string
	fmt.Scanln(&response)
	return response == "y" || response == "Y"
}
