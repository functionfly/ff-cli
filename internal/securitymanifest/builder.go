package securitymanifest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type ManifestBuilder struct {
	manifest *SecurityManifest
}

func NewManifestBuilder() *ManifestBuilder {
	return &ManifestBuilder{
		manifest: &SecurityManifest{
			Version:  "1.0",
			Kind:     SecurityManifestKind,
			Metadata: make(map[string]interface{}),
		},
	}
}

func (b *ManifestBuilder) WithVersion(version string) *ManifestBuilder {
	b.manifest.Version = version
	return b
}

func (b *ManifestBuilder) WithPublisher(id, certificate string) *ManifestBuilder {
	if b.manifest.Identity == nil {
		b.manifest.Identity = &Identity{}
	}
	if b.manifest.Identity.Publisher == nil {
		b.manifest.Identity.Publisher = &Publisher{}
	}
	b.manifest.Identity.Publisher.ID = id
	b.manifest.Identity.Publisher.Certificate = certificate
	return b
}

func (b *ManifestBuilder) WithSigning(keyID string, algo SigningAlgorithm) *ManifestBuilder {
	if b.manifest.Identity == nil {
		b.manifest.Identity = &Identity{}
	}
	if b.manifest.Identity.Signing == nil {
		b.manifest.Identity.Signing = &Signing{}
	}
	b.manifest.Identity.Signing.KeyID = keyID
	b.manifest.Identity.Signing.Algorithm = algo
	return b
}

func (b *ManifestBuilder) WithSecurityContact(email string) *ManifestBuilder {
	b.manifest.SecurityContact = &SecurityContact{
		Email: email,
	}
	return b
}

func (b *ManifestBuilder) WithResponseSLA(critical, high, medium string) *ManifestBuilder {
	if b.manifest.SecurityContact == nil {
		b.manifest.SecurityContact = &SecurityContact{}
	}
	b.manifest.SecurityContact.ResponseSLA = &ResponseSLA{
		Critical: critical,
		High:     high,
		Medium:   medium,
	}
	return b
}

func (b *ManifestBuilder) WithDisclosurePolicy(policy DisclosurePolicy, url string) *ManifestBuilder {
	if b.manifest.SecurityContact == nil {
		b.manifest.SecurityContact = &SecurityContact{}
	}
	b.manifest.SecurityContact.Disclosure = &Disclosure{
		Policy: policy,
		URL:    url,
	}
	return b
}

func (b *ManifestBuilder) WithArtifactTypes(types ...ArtifactType) *ManifestBuilder {
	if b.manifest.Artifact == nil {
		b.manifest.Artifact = &Artifact{}
	}
	b.manifest.Artifact.Type = types
	return b
}

func (b *ManifestBuilder) WithIntegrity(algo IntegrityAlgorithm, hash string) *ManifestBuilder {
	if b.manifest.Artifact == nil {
		b.manifest.Artifact = &Artifact{}
	}
	b.manifest.Artifact.Integrity = &Integrity{
		Algorithm: algo,
		Hash: &HashInfo{
			Value: hash,
		},
	}
	return b
}

func (b *ManifestBuilder) WithNetworkPermissions(outbound, inbound NetworkAccess) *ManifestBuilder {
	if b.manifest.Permissions == nil {
		b.manifest.Permissions = &Permissions{}
	}
	b.manifest.Permissions.Network = &NetworkPermissions{
		Outbound: outbound,
		Inbound:  inbound,
	}
	return b
}

func (b *ManifestBuilder) WithFilesystemPermissions(read, write []FilesystemAccess) *ManifestBuilder {
	if b.manifest.Permissions == nil {
		b.manifest.Permissions = &Permissions{}
	}
	b.manifest.Permissions.Filesystem = &FilesystemPermissions{
		Read:  read,
		Write: write,
	}
	return b
}

func (b *ManifestBuilder) WithSecretsAccess(access SecretsAccess) *ManifestBuilder {
	if b.manifest.Permissions == nil {
		b.manifest.Permissions = &Permissions{}
	}
	b.manifest.Permissions.Secrets = &SecretsPermissions{
		Access: access,
	}
	return b
}

func (b *ManifestBuilder) WithSandbox(sandboxType SandboxType, wasm bool) *ManifestBuilder {
	if b.manifest.Runtime == nil {
		b.manifest.Runtime = &Runtime{}
	}
	b.manifest.Runtime.Sandbox = &SandboxConfig{
		Type: sandboxType,
		WASM: wasm,
	}
	return b
}

func (b *ManifestBuilder) WithIsolation(level IsolationLevel) *ManifestBuilder {
	if b.manifest.Runtime == nil {
		b.manifest.Runtime = &Runtime{}
	}
	if b.manifest.Runtime.Isolation == nil {
		b.manifest.Runtime.Isolation = &IsolationConfig{}
	}
	b.manifest.Runtime.Isolation.Level = level
	return b
}

func (b *ManifestBuilder) WithResourceLimits(memoryMB, timeoutMS int) *ManifestBuilder {
	if b.manifest.Runtime == nil {
		b.manifest.Runtime = &Runtime{}
	}
	b.manifest.Runtime.Resources = &ResourceLimits{
		MemoryMB:  memoryMB,
		TimeoutMS: timeoutMS,
	}
	return b
}

func (b *ManifestBuilder) WithDependencies(verifiedOnly, requiredSignatures bool) *ManifestBuilder {
	b.manifest.Dependencies = &Dependencies{
		VerifiedOnly:       verifiedOnly,
		RequiredSignatures: requiredSignatures,
	}
	return b
}

func (b *ManifestBuilder) WithMonitoring(telemetry, auditLogs bool) *ManifestBuilder {
	b.manifest.Monitoring = &Monitoring{
		Telemetry: &TelemetryConfig{
			Enabled: telemetry,
		},
		AuditLogs: &AuditLogConfig{
			Enabled: auditLogs,
		},
	}
	return b
}

func (b *ManifestBuilder) WithCompliance(certs []ComplianceCertification, regions []DataRegion) *ManifestBuilder {
	b.manifest.Compliance = &Compliance{
		Certifications: certs,
		DataRegions:    regions,
	}
	return b
}

func (b *ManifestBuilder) WithIncidentResponse(statusURL, advisoriesURL string) *ManifestBuilder {
	b.manifest.IncidentResponse = &IncidentResponse{
		StatusPage: &StatusPageConfig{
			URL: statusURL,
		},
		Advisories: &AdvisoriesConfig{
			Feed: &FeedConfig{
				URL: advisoriesURL,
			},
		},
	}
	return b
}

func (b *ManifestBuilder) WithVulnerability(id string, severity Severity, title string) *ManifestBuilder {
	b.manifest.Vulnerabilities = append(b.manifest.Vulnerabilities, Vulnerability{
		ID:       id,
		Severity: severity,
		Title:    title,
	})
	return b
}

func (b *ManifestBuilder) WithMetadata(key string, value interface{}) *ManifestBuilder {
	if b.manifest.Metadata == nil {
		b.manifest.Metadata = make(map[string]interface{})
	}
	b.manifest.Metadata[key] = value
	return b
}

func (b *ManifestBuilder) Build() *SecurityManifest {
	b.manifest.CreatedAt = time.Now().Format(time.RFC3339)
	b.manifest.UpdatedAt = b.manifest.CreatedAt
	return b.manifest
}

func ComputeArtifactHash(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func ComputeArtifactHashFromFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("failed to read file: %w", err)
	}
	return ComputeArtifactHash(data), nil
}

type BuildSecurityManifestOptions struct {
	Version        string
	PublisherID    string
	CertificateID  string
	SigningKeyID   string
	ArtifactTypes  []ArtifactType
	Hash           string
	NetworkOut     NetworkAccess
	NetworkIn      NetworkAccess
	FSRead         []FilesystemAccess
	FSWrite        []FilesystemAccess
	SecretsAccess  SecretsAccess
	Isolation      IsolationLevel
	Sandbox        SandboxType
	Telemetry      bool
	AuditLogs      bool
	Certifications []ComplianceCertification
	DataRegions    []DataRegion
}

func BuildSecurityManifest(opts *BuildSecurityManifestOptions) *SecurityManifest {
	sm := &SecurityManifest{
		Version: "1.0",
		Kind:    SecurityManifestKind,
		Identity: &Identity{
			Publisher: &Publisher{
				ID:          opts.PublisherID,
				Certificate: opts.CertificateID,
			},
			Signing: &Signing{
				KeyID:     opts.SigningKeyID,
				Algorithm: AlgorithmEd25519,
			},
		},
		Artifact: &Artifact{
			Type: opts.ArtifactTypes,
			Integrity: &Integrity{
				Algorithm: IntegrityAlgoSHA256,
				Hash: &HashInfo{
					Value: opts.Hash,
				},
			},
		},
		Permissions: &Permissions{
			Network: &NetworkPermissions{
				Outbound: opts.NetworkOut,
				Inbound:  opts.NetworkIn,
			},
			Filesystem: &FilesystemPermissions{
				Read:  opts.FSRead,
				Write: opts.FSWrite,
			},
			Secrets: &SecretsPermissions{
				Access: opts.SecretsAccess,
			},
		},
		Runtime: &Runtime{
			Sandbox: &SandboxConfig{
				Type: opts.Sandbox,
			},
			Isolation: &IsolationConfig{
				Level: opts.Isolation,
			},
		},
		Monitoring: &Monitoring{
			Telemetry: &TelemetryConfig{
				Enabled: opts.Telemetry,
			},
			AuditLogs: &AuditLogConfig{
				Enabled: opts.AuditLogs,
			},
		},
		Compliance: &Compliance{
			Certifications: opts.Certifications,
			DataRegions:    opts.DataRegions,
		},
		CreatedAt: time.Now().Format(time.RFC3339),
		UpdatedAt: time.Now().Format(time.RFC3339),
		Metadata:  make(map[string]interface{}),
	}

	return sm
}

func MustMarshalJSON(v interface{}) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

func MustMarshalYAML(v interface{}) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}
