package commands

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/securitymanifest"
)

func NewSecVerifyCmd() *cobra.Command {
	var publicKeyPath string
	var policyPath string
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:   "verify <artifact.ffbin>",
		Short: "Verify signature on .ffbin",
		Long: `Verify the Ed25519 signature on a .ffbin security binary.

Verifies that:
1. The .ffbin has a valid magic number and schema version
2. The signature is valid against the provided public key
3. The manifest is properly encoded
4. Optionally evaluates against a policy file

Examples:
  ff sec verify security.ffbin --key public.pem
  ff sec verify security.ffbin --key public.pem --policy policy.ffpolicy`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			binPath := args[0]

			if publicKeyPath == "" {
				return fmt.Errorf("public key required (--key)")
			}

			pubKey, err := securitymanifest.LoadPublicKeyFromPEM(publicKeyPath)
			if err != nil {
				return fmt.Errorf("failed to load public key: %w", err)
			}

			binary, err := securitymanifest.Decode(binPath)
			if err != nil {
				return fmt.Errorf("failed to decode binary: %w", err)
			}

			manifest, err := securitymanifest.GetManifest(binary)
			if err != nil {
				return fmt.Errorf("failed to get manifest: %w", err)
			}

			result := &VerificationResult{
				Valid:    true,
				File:     binPath,
				Manifest: manifest,
			}

			// Verify signature
			if binary.Signature == [64]byte{} {
				result.Valid = false
				result.SignatureValid = false
				result.Errors = append(result.Errors, "binary is not signed")
			} else {
				if err := binary.Verify(pubKey); err != nil {
					result.Valid = false
					result.SignatureValid = false
					result.Errors = append(result.Errors, fmt.Sprintf("signature verification failed: %v", err))
				} else {
					result.SignatureValid = true
				}
			}

			// Policy evaluation
			if policyPath != "" {
				policy, err := securitymanifest.ParsePolicyFromFile(policyPath)
				if err != nil {
					return fmt.Errorf("failed to parse policy: %w", err)
				}

				violations := policy.Evaluate(manifest)
				if len(violations) > 0 {
					result.Valid = false
					result.PolicyViolations = violations
				}
				result.PolicyName = policy.Name
				result.PolicyPassed = len(violations) == 0
			}

			// Output
			if jsonOutput {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(result)
			}

			// Human-readable output
			if result.Valid {
				fmt.Printf("✓ %s: VALID\n", binPath)
			} else {
				fmt.Printf("✗ %s: INVALID\n", binPath)
			}

			fmt.Printf("  Publisher: %s\n", manifest.GetPublisherID())
			fmt.Printf("  Version:  %s\n", manifest.Version)

			if result.SignatureValid {
				fmt.Println("  Signature: VALID")
			} else if !result.Valid {
				fmt.Println("  Signature: INVALID")
			}

			if policyPath != "" {
				if result.PolicyPassed {
					fmt.Printf("  Policy (%s): PASSED\n", result.PolicyName)
				} else {
					fmt.Printf("  Policy (%s): FAILED (%d violations)\n", result.PolicyName, len(result.PolicyViolations))
					for _, v := range result.PolicyViolations {
						fmt.Printf("    - [%s] %s\n", v.Severity, v.Description)
					}
				}
			}

			if len(result.Errors) > 0 {
				fmt.Println("  Errors:")
				for _, e := range result.Errors {
					fmt.Printf("    - %s\n", e)
				}
			}

			if result.Valid {
				fmt.Println("\nVerification successful.")
			} else {
				fmt.Println("\nVerification FAILED.")
				os.Exit(1)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&publicKeyPath, "key", "", "Public key for verification (PEM format, required)")
	cmd.Flags().StringVar(&policyPath, "policy", "", "Policy file for evaluation (.ffpolicy)")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Output as JSON")

	return cmd
}

type VerificationResult struct {
	Valid             bool                                `json:"valid"`
	File              string                              `json:"file"`
	Manifest          *securitymanifest.SecurityManifest   `json:"manifest"`
	SignatureValid    bool                               `json:"signature_valid"`
	PolicyPassed      bool                               `json:"policy_passed"`
	PolicyName        string                             `json:"policy_name,omitempty"`
	PolicyViolations  []securitymanifest.PolicyViolation `json:"policy_violations,omitempty"`
	Errors           []string                           `json:"errors,omitempty"`
}
