package commands

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newVaultProvidersCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "providers",
		Short: "List supported AI providers",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := NewAPIClient()
			if err != nil {
				return err
			}

			var result struct {
				Providers []struct {
					Name        string   `json:"name"`
					AuthMethods []string `json:"auth_methods"`
				} `json:"providers"`
			}
			if err := client.Get("/v1/vault/ai-providers", &result); err != nil {
				return fmt.Errorf("could not fetch providers: %w", err)
			}

			fmt.Println("Supported AI Providers:")
			for _, p := range result.Providers {
				fmt.Printf("  %s\n", p.Name)
				if len(p.AuthMethods) > 0 {
					fmt.Printf("    Auth: ")
					for i, m := range p.AuthMethods {
						if i > 0 {
							fmt.Print(", ")
						}
						fmt.Print(m)
					}
					fmt.Println()
				}
			}
			return nil
		},
	}
	return cmd
}

func newVaultListCmd() *cobra.Command {
	var namespace string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List vault secrets",
		RunE: func(cmd *cobra.Command, args []string) error {
			creds, err := requireAuth()
			if err != nil {
				return err
			}
			client, err := NewAPIClient()
			if err != nil {
				return err
			}

			path := "/v1/vault/secrets"
			if namespace != "" {
				path = path + "?namespace=" + namespace
			}

			var secrets []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				SecretType  string `json:"secret_type"`
				Status      string `json:"status"`
				ZKMode      bool   `json:"zk_mode"`
				CreatedAt   string `json:"created_at"`
				LastUsedAt  string `json:"last_used_at,omitempty"`
			}
			if err := client.Get(path, &secrets); err != nil {
				return fmt.Errorf("could not fetch secrets: %w", err)
			}

			if len(secrets) == 0 {
				fmt.Println("No secrets in vault.")
				fmt.Println("   → Use: ff secrets vault set NAME=VALUE")
				return nil
			}

			fmt.Printf("Secrets for %s:\n\n", creds.User.Username)
			for _, s := range secrets {
				zk := ""
				if s.ZKMode {
					zk = " [ZK]"
				}
				lastUsed := ""
				if s.LastUsedAt != "" {
					lastUsed = fmt.Sprintf(" (last used: %s)", s.LastUsedAt)
				}
				fmt.Printf("  🔒 %s%s - %s%s\n", s.Name, zk, s.SecretType, lastUsed)
			}
			fmt.Printf("\n%d secret(s)\n", len(secrets))
			return nil
		},
	}
	cmd.Flags().StringVar(&namespace, "namespace", "", "Filter by namespace")
	return cmd
}
