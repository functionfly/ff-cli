package commands

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/securitymanifest"
)

func NewSecInspectCmd() *cobra.Command {
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:   "inspect <artifact.ffsec|.ffbin>",
		Short: "Inspect security manifest or binary",
		Long: `Display metadata from a .ffsec or .ffbin security manifest.

For .ffsec (YAML), parses and displays all fields.
For .ffbin (binary), decodes the CBOR header and displays metadata.

Examples:
  ff sec inspect security.ffsec
  ff sec inspect security.ffbin
  ff sec inspect security.ffbin --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := args[0]

			ext := filepath.Ext(path)

			var manifest *securitymanifest.SecurityManifest
			var inspectResult *InspectOutput

			if ext == ".ffbin" || isBinaryFile(path) {
				binary, err := securitymanifest.Decode(path)
				if err != nil {
					return fmt.Errorf("failed to decode binary: %w", err)
				}

				m, err := securitymanifest.GetManifest(binary)
				if err != nil {
					return fmt.Errorf("failed to get manifest from binary: %w", err)
				}
				manifest = m

				inspectResult = &InspectOutput{
					Source:        path,
					Type:          "binary",
					Format:        "ffbin",
					SchemaVersion: binary.SchemaVersion,
					HasSignature:  binary.Signature != [64]byte{},
				}

				if binary.Header.CreatedAt > 0 {
					sec := binary.Header.CreatedAt
					if sec > math.MaxInt64 {
						sec = math.MaxInt64
					}
					inspectResult.CreatedAt = time.Unix(int64(sec), 0)
				}
				if binary.Header.ExpiresAt > 0 {
					sec := binary.Header.ExpiresAt
					if sec > math.MaxInt64 {
						sec = math.MaxInt64
					}
					inspectResult.ExpiresAt = time.Unix(int64(sec), 0)
				}

				// Extract binary-specific info
				inspectResult.Binary = &BinaryInfo{
					Magic:           string(binary.Magic[:]),
					HeaderSize:      len(fmt.Sprintf("%v", binary.Header)),
					RiskLevel:       string(binary.Header.RiskLevel),
					IsolationLevel:  string(binary.Header.IsolationLevel),
					SandboxType:     string(binary.Header.SandboxType),
					NetworkOutbound: string(binary.Header.NetworkOutbound),
					NetworkInbound:  string(binary.Header.NetworkInbound),
					SecretsAccess:   string(binary.Header.SecretsAccess),
					Telemetry:       binary.Header.Telemetry,
					AuditLogs:       binary.Header.AuditLogs,
				}
			} else {
				// Parse as .ffsec YAML/JSON
				var err error
				manifest, err = securitymanifest.ParseFromFile(path)
				if err != nil {
					return fmt.Errorf("failed to parse manifest: %w", err)
				}

				inspectResult = &InspectOutput{
					Source: path,
					Type:   "manifest",
					Format: "ffsec",
				}
			}

			inspectResult.Manifest = manifest

			// Build common fields from manifest
			if manifest.Identity != nil {
				if manifest.Identity.Publisher != nil {
					inspectResult.PublisherID = manifest.Identity.Publisher.ID
					inspectResult.CertificateID = manifest.Identity.Publisher.Certificate
				}
				if manifest.Identity.Signing != nil {
					inspectResult.SigningAlgorithm = string(manifest.Identity.Signing.Algorithm)
					inspectResult.KeyID = manifest.Identity.Signing.KeyID
				}
			}

			if manifest.Artifact != nil {
				inspectResult.ArtifactTypes = manifest.Artifact.Type
				if manifest.Artifact.Integrity != nil {
					inspectResult.IntegrityAlgo = string(manifest.Artifact.Integrity.Algorithm)
					if manifest.Artifact.Integrity.Hash != nil {
						inspectResult.ArtifactHash = manifest.Artifact.Integrity.Hash.Value
					}
				}
			}

			inspectResult.RiskLevel = string(manifest.GetRiskLevel())

			if manifest.Permissions != nil {
				if manifest.Permissions.Network != nil {
					inspectResult.NetworkOutbound = string(manifest.Permissions.Network.Outbound)
					inspectResult.NetworkInbound = string(manifest.Permissions.Network.Inbound)
				}
				if manifest.Permissions.Secrets != nil {
					inspectResult.SecretsAccess = string(manifest.Permissions.Secrets.Access)
				}
			}

			if manifest.Runtime != nil {
				if manifest.Runtime.Sandbox != nil {
					inspectResult.SandboxType = string(manifest.Runtime.Sandbox.Type)
				}
				if manifest.Runtime.Isolation != nil {
					inspectResult.IsolationLevel = string(manifest.Runtime.Isolation.Level)
				}
			}

			if manifest.Monitoring != nil {
				if manifest.Monitoring.Telemetry != nil {
					inspectResult.Telemetry = manifest.Monitoring.Telemetry.Enabled
				}
				if manifest.Monitoring.AuditLogs != nil {
					inspectResult.AuditLogs = manifest.Monitoring.AuditLogs.Enabled
				}
			}

			if manifest.Compliance != nil {
				inspectResult.Certifications = manifest.Compliance.Certifications
				inspectResult.DataRegions = manifest.Compliance.DataRegions
			}

			if jsonOutput {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(inspectResult)
			}

			// Human-readable output
			fmt.Printf("Security Manifest: %s\n", path)
			fmt.Printf("Type: %s (%s)\n", inspectResult.Type, inspectResult.Format)

			if inspectResult.SchemaVersion > 0 {
				fmt.Printf("Schema Version: %d\n", inspectResult.SchemaVersion)
			}

			fmt.Println()
			fmt.Println("=== Identity ===")
			fmt.Printf("Publisher:   %s\n", inspectResult.PublisherID)
			fmt.Printf("Certificate: %s\n", inspectResult.CertificateID)
			if inspectResult.SigningAlgorithm != "" {
				fmt.Printf("Signing:     %s (key: %s)\n", inspectResult.SigningAlgorithm, inspectResult.KeyID)
			}

			fmt.Println()
			fmt.Println("=== Artifact ===")
			if len(inspectResult.ArtifactTypes) > 0 {
				fmt.Printf("Types:       %v\n", inspectResult.ArtifactTypes)
			}
			if inspectResult.IntegrityAlgo != "" {
				fmt.Printf("Integrity:   %s\n", inspectResult.IntegrityAlgo)
			}
			if inspectResult.ArtifactHash != "" {
				hash := inspectResult.ArtifactHash
				if len(hash) > 32 {
					hash = hash[:32] + "..."
				}
				fmt.Printf("Hash:        %s\n", hash)
			}

			fmt.Println()
			fmt.Println("=== Security ===")
			fmt.Printf("Risk Level:     %s\n", inspectResult.RiskLevel)
			fmt.Printf("Network Out:    %s\n", inspectResult.NetworkOutbound)
			fmt.Printf("Network In:     %s\n", inspectResult.NetworkInbound)
			fmt.Printf("Secrets Access: %s\n", inspectResult.SecretsAccess)
			fmt.Printf("Sandbox:        %s\n", inspectResult.SandboxType)
			fmt.Printf("Isolation:      %s\n", inspectResult.IsolationLevel)

			fmt.Println()
			fmt.Println("=== Monitoring ===")
			fmt.Printf("Telemetry:  %v\n", inspectResult.Telemetry)
			fmt.Printf("Audit Logs: %v\n", inspectResult.AuditLogs)

			if len(inspectResult.Certifications) > 0 {
				fmt.Println()
				fmt.Println("=== Compliance ===")
				fmt.Printf("Certifications: %v\n", inspectResult.Certifications)
				fmt.Printf("Data Regions:   %v\n", inspectResult.DataRegions)
			}

			if inspectResult.Binary != nil {
				fmt.Println()
				fmt.Println("=== Binary Info ===")
				fmt.Printf("Magic:       %s\n", inspectResult.Binary.Magic)
				fmt.Printf("Signed:      %v\n", inspectResult.HasSignature)
			}

			fmt.Println()
			fmt.Println("=== Timestamps ===")
			if !inspectResult.CreatedAt.IsZero() {
				fmt.Printf("Created: %s\n", inspectResult.CreatedAt.Format(time.RFC3339))
			}
			if !inspectResult.ExpiresAt.IsZero() {
				fmt.Printf("Expires: %s\n", inspectResult.ExpiresAt.Format(time.RFC3339))
			}

			if manifest.SecurityContact != nil {
				fmt.Println()
				fmt.Println("=== Security Contact ===")
				fmt.Printf("Email: %s\n", manifest.SecurityContact.Email)
			}

			return nil
		},
	}

	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Output as JSON")

	return cmd
}

func isBinaryFile(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	if len(data) >= 4 {
		return string(data[:4]) == "FFBN"
	}
	return false
}

type InspectOutput struct {
	Source           string                                     `json:"source"`
	Type             string                                     `json:"type"`
	Format           string                                     `json:"format"`
	SchemaVersion    uint32                                     `json:"schema_version,omitempty"`
	PublisherID      string                                     `json:"publisher_id"`
	CertificateID    string                                     `json:"certificate_id"`
	SigningAlgorithm string                                     `json:"signing_algorithm,omitempty"`
	KeyID            string                                     `json:"key_id,omitempty"`
	ArtifactTypes    []securitymanifest.ArtifactType            `json:"artifact_types,omitempty"`
	IntegrityAlgo    string                                     `json:"integrity_algorithm,omitempty"`
	ArtifactHash     string                                     `json:"artifact_hash,omitempty"`
	RiskLevel        string                                     `json:"risk_level"`
	NetworkOutbound  string                                     `json:"network_outbound"`
	NetworkInbound   string                                     `json:"network_inbound"`
	SecretsAccess    string                                     `json:"secrets_access"`
	SandboxType      string                                     `json:"sandbox_type"`
	IsolationLevel   string                                     `json:"isolation_level"`
	Telemetry        bool                                       `json:"telemetry"`
	AuditLogs        bool                                       `json:"audit_logs"`
	Certifications   []securitymanifest.ComplianceCertification `json:"certifications,omitempty"`
	DataRegions      []securitymanifest.DataRegion              `json:"data_regions,omitempty"`
	HasSignature     bool                                       `json:"has_signature,omitempty"`
	CreatedAt        time.Time                                  `json:"created_at,omitempty"`
	ExpiresAt        time.Time                                  `json:"expires_at,omitempty"`
	Manifest         *securitymanifest.SecurityManifest         `json:"manifest,omitempty"`
	Binary           *BinaryInfo                                `json:"binary,omitempty"`
}

type BinaryInfo struct {
	Magic           string `json:"magic"`
	HeaderSize      int    `json:"header_size"`
	RiskLevel       string `json:"risk_level"`
	IsolationLevel  string `json:"isolation_level"`
	SandboxType     string `json:"sandbox_type"`
	NetworkOutbound string `json:"network_outbound"`
	NetworkInbound  string `json:"network_inbound"`
	SecretsAccess   string `json:"secrets_access"`
	Telemetry       bool   `json:"telemetry"`
	AuditLogs       bool   `json:"audit_logs"`
}
