package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/securitymanifest"
)

func NewSecPolicyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "policy",
		Short: "Security policy operations",
		Long: `Security policy operations for evaluating manifests against organizational rules.

Policy files (.ffpolicy) define organizational security requirements
that artifacts must meet before installation or execution.

Examples:
  ff sec policy evaluate security.ffbin --policy enterprise.ffpolicy
  ff sec policy validate policy.ffpolicy`,
	}

	cmd.AddCommand(
		NewSecPolicyEvaluateCmd(),
		NewSecPolicyValidateCmd(),
	)

	return cmd
}

func NewSecPolicyEvaluateCmd() *cobra.Command {
	var policyPath string
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:   "evaluate [<artifact.ffbin>|<artifact.ffsec>]",
		Short: "Evaluate artifact against policy",
		Long: `Evaluate a security manifest against a policy file.

Checks the artifact against all rules in the policy and reports
any violations found.

Examples:
  ff sec policy evaluate security.ffbin --policy policy.ffpolicy
  ff sec policy evaluate security.ffsec --policy policy.ffpolicy`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			manifestPath := args[0]

			if policyPath == "" {
				return fmt.Errorf("policy file required (--policy)")
			}

			// Parse the policy
			policy, err := securitymanifest.ParsePolicyFromFile(policyPath)
			if err != nil {
				return fmt.Errorf("failed to parse policy: %w", err)
			}

			// Parse the manifest (handle both .ffsec and .ffbin)
			var manifest *securitymanifest.SecurityManifest
			ext := filepath.Ext(manifestPath)
			if ext == ".ffbin" || isBinaryFile(manifestPath) {
				binary, err := securitymanifest.Decode(manifestPath)
				if err != nil {
					return fmt.Errorf("failed to decode binary: %w", err)
				}
				manifest, err = securitymanifest.GetManifest(binary)
				if err != nil {
					return fmt.Errorf("failed to get manifest from binary: %w", err)
				}
			} else {
				manifest, err = securitymanifest.ParseFromFile(manifestPath)
				if err != nil {
					return fmt.Errorf("failed to parse manifest: %w", err)
				}
			}

			// Evaluate
			violations := policy.Evaluate(manifest)

			result := &PolicyEvalResult{
				PolicyName: policy.Name,
				PolicyVer:  policy.Version,
				Manifest:   manifestPath,
				Allowed:    len(violations) == 0,
				Violations: violations,
				RuleCount:  len(policy.Rules),
			}

			if jsonOutput {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(result)
			}

			// Human-readable output
			fmt.Printf("Policy: %s (v%s)\n", result.PolicyName, result.PolicyVer)
			fmt.Printf("Manifest: %s\n\n", manifestPath)

			if result.Allowed {
				fmt.Printf("✓ EVALUATION: ALLOWED (%d rules passed)\n", result.RuleCount)
			} else {
				fmt.Printf("✗ EVALUATION: DENIED (%d violations)\n", len(violations))
			}

			if len(violations) > 0 {
				fmt.Println("\nViolations:")
				for i, v := range violations {
					fmt.Printf("  %d. [%s] %s\n", i+1, v.Severity, v.Description)
					fmt.Printf("      Rule: %s\n", v.Rule)
				}
			}

			if !result.Allowed {
				os.Exit(1)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&policyPath, "policy", "", "Policy file (.ffpolicy, required)")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Output as JSON")

	_ = cmd.MarkFlagRequired("policy")

	return cmd
}

func NewSecPolicyValidateCmd() *cobra.Command {
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:   "validate <policy.ffpolicy>",
		Short: "Validate a policy file",
		Long: `Validate the syntax and structure of a policy file.

Checks that the policy file is valid YAML/JSON and conforms to
the policy schema with at least one rule.

Examples:
  ff sec policy validate enterprise.ffpolicy`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			policyPath := args[0]

			policy, err := securitymanifest.ParsePolicyFromFile(policyPath)
			if err != nil {
				return fmt.Errorf("policy validation failed: %w", err)
			}

			result := &PolicyValidateResult{
				PolicyName: policy.Name,
				PolicyVer:  policy.Version,
				Valid:      true,
				RuleCount:  len(policy.Rules),
				Rules:      make([]PolicyRuleInfo, len(policy.Rules)),
			}

			for i, rule := range policy.Rules {
				result.Rules[i] = PolicyRuleInfo{
					Index: i,
					Kind:  string(rule.Kind),
				}
				if rule.Deny != nil {
					result.Rules[i].Summary = summarizeDenyRule(rule.Deny)
				}
				if rule.Allow != nil {
					result.Rules[i].Summary = summarizeAllowRule(rule.Allow)
				}
				if rule.Require != nil {
					result.Rules[i].Summary = summarizeRequireRule(rule.Require)
				}
			}

			if jsonOutput {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(result)
			}

			// Human-readable output
			fmt.Printf("✓ Policy VALID: %s\n", policyPath)
			fmt.Printf("  Name:    %s\n", result.PolicyName)
			fmt.Printf("  Version: %s\n", result.PolicyVer)
			fmt.Printf("  Rules:   %d\n", result.RuleCount)

			fmt.Println("\nRule Summary:")
			for _, r := range result.Rules {
				fmt.Printf("  %d. [%s] %s\n", r.Index+1, r.Kind, r.Summary)
			}

			return nil
		},
	}

	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Output as JSON")

	return cmd
}

type PolicyEvalResult struct {
	PolicyName string                             `json:"policy_name"`
	PolicyVer  string                             `json:"policy_version"`
	Manifest   string                             `json:"manifest"`
	Allowed    bool                               `json:"allowed"`
	Violations []securitymanifest.PolicyViolation `json:"violations,omitempty"`
	RuleCount  int                                `json:"rule_count"`
}

type PolicyValidateResult struct {
	PolicyName string           `json:"policy_name"`
	PolicyVer  string           `json:"policy_version"`
	Valid      bool             `json:"valid"`
	RuleCount  int              `json:"rule_count"`
	Rules      []PolicyRuleInfo `json:"rules"`
}

type PolicyRuleInfo struct {
	Index   int    `json:"index"`
	Kind    string `json:"kind"`
	Summary string `json:"summary"`
}

func summarizeDenyRule(r *securitymanifest.DenyRule) string {
	if r.UnsignedPackages {
		return "deny unsigned packages"
	}
	if r.NetworkAccess {
		return "deny network access"
	}
	if r.FilesystemWriteAccess {
		return "deny filesystem write"
	}
	if r.SecretsAccess {
		return "deny secrets access"
	}
	if r.MinIsolationLevel != "" {
		return "deny below " + r.MinIsolationLevel + " isolation"
	}
	if r.UnverifiedPublishers {
		return "deny unverified publishers"
	}
	return "deny rule"
}

func summarizeAllowRule(r *securitymanifest.AllowRule) string {
	if len(r.ArtifactTypes) > 0 {
		return "allow " + joinStrings(r.ArtifactTypes, ", ")
	}
	if len(r.Publishers) > 0 {
		return "allow from " + joinStrings(r.Publishers, ", ")
	}
	return "allow rule"
}

func summarizeRequireRule(r *securitymanifest.RequireRule) string {
	if r.PublisherVerified {
		return "require verified publisher"
	}
	if r.VulnerabilityScan {
		return "require vulnerability scan"
	}
	if r.AuditLogs {
		return "require audit logs"
	}
	if r.MinIsolationLevel != "" {
		return "require " + r.MinIsolationLevel + " isolation"
	}
	if r.MaxRiskLevel != "" {
		return "require max risk " + r.MaxRiskLevel
	}
	return "require rule"
}
