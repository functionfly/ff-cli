package securitymanifest

// PROVENANCE
// ----------
// This package is VENDORED from the FunctionFly orchestrator repository
// (github.com/functionfly/functionfly, directory `securitymanifest/`).
//
// WHY IT IS VENDORED
// -------------------
// The orchestrator module is private, so a `replace` directive pointing at a
// developer's absolute local path was the only way to resolve it — and that
// path does not exist in CI, which left the build permanently broken.
//
// WHAT GUARDS AGAINST DRIFT
// -------------------------
// The .ffbin / .ffsec wire format is a CONTRACT shared with the
// orchestrator's publish path (internal/securitypkg). Two things keep the
// copies honest:
//
//  1. The vendored package keeps its upstream golden-vector test file
//     (securitymanifest_test.go) verbatim, so the encoding is pinned by
//     fixed expected bytes rather than by a round-trip that would pass
//     even if both sides drifted together.
//  2. CI runs `scripts/check-securitymanifest-parity.sh`, which compares
//     this directory against the orchestrator's copy and fails when they
//     differ. It is a separate, platform-aware job because the
//     orchestrator repository is private.
//
// When the format changes upstream, change it here in the same commit and
// let the parity job tell you if you missed one.

import (
	"fmt"
	"time"
)

const (
	MagicFFBIN           = "FFBN"
	SchemaVersionFFBIN   = 1
	SecurityManifestKind = "security"
	FFSecExtension       = ".ffsec"
	FFBinExtension       = ".ffbin"
	FFPolicyExtension    = ".ffpolicy"
)

type ArtifactType string

const (
	ArtifactTypeFunction   ArtifactType = "function"
	ArtifactTypeAgent      ArtifactType = "agent"
	ArtifactTypeImplant    ArtifactType = "implant"
	ArtifactTypeWorkflow   ArtifactType = "workflow"
	ArtifactTypeTheme      ArtifactType = "theme"
	ArtifactTypePlugin     ArtifactType = "plugin"
	ArtifactTypeCapability ArtifactType = "capability"
)

type SigningAlgorithm string

const (
	AlgorithmEd25519    SigningAlgorithm = "ed25519"
	AlgorithmECDSA      SigningAlgorithm = "ecdsa"
	AlgorithmHMACSHA256 SigningAlgorithm = "hmac-sha256"
)

type NetworkAccess string

const (
	NetworkAccessNone       NetworkAccess = "none"
	NetworkAccessOutbound   NetworkAccess = "outbound"
	NetworkAccessInbound    NetworkAccess = "inbound"
	NetworkAccessRestricted NetworkAccess = "restricted"
	NetworkAccessFull       NetworkAccess = "full"
)

type FilesystemAccess string

const (
	FilesystemAccessNone      FilesystemAccess = "none"
	FilesystemAccessRead      FilesystemAccess = "read"
	FilesystemAccessWrite     FilesystemAccess = "write"
	FilesystemAccessWorkspace FilesystemAccess = "workspace"
	FilesystemAccessTemp      FilesystemAccess = "temp"
	FilesystemAccessFull      FilesystemAccess = "full"
)

type SecretsAccess string

const (
	SecretsAccessNone  SecretsAccess = "none"
	SecretsAccessRead  SecretsAccess = "read"
	SecretsAccessWrite SecretsAccess = "write"
	SecretsAccessFull  SecretsAccess = "full"
)

type SandboxType string

const (
	SandboxTypeWasm       SandboxType = "wasm"
	SandboxTypeSubprocess SandboxType = "subprocess"
	SandboxTypeLandlock   SandboxType = "landlock"
	SandboxTypeMicrovm    SandboxType = "microvm"
)

type IsolationLevel string

const (
	IsolationLevelNone   IsolationLevel = "none"
	IsolationLevelLow    IsolationLevel = "low"
	IsolationLevelMedium IsolationLevel = "medium"
	IsolationLevelHigh   IsolationLevel = "high"
	IsolationLevelStrict IsolationLevel = "strict"
)

type DisclosurePolicy string

const (
	DisclosureResponsible DisclosurePolicy = "responsible"
	DisclosureCoordinated DisclosurePolicy = "coordinated"
	DisclosurePublic      DisclosurePolicy = "public"
	DisclosureNone        DisclosurePolicy = "none"
)

type Severity string

const (
	SeverityCritical Severity = "critical"
	SeverityHigh     Severity = "high"
	SeverityMedium   Severity = "medium"
	SeverityLow      Severity = "low"
	SeverityInfo     Severity = "info"
)

type IntegrityAlgorithm string

const (
	IntegrityAlgoSHA256 IntegrityAlgorithm = "sha256"
	IntegrityAlgoSHA512 IntegrityAlgorithm = "sha512"
	IntegrityAlgoBLAKE3 IntegrityAlgorithm = "blake3"
)

type PolicyEffect string

const (
	PolicyEffectAllow PolicyEffect = "allow"
	PolicyEffectDeny  PolicyEffect = "deny"
	PolicyEffectAudit PolicyEffect = "audit"
)

type RuleKind string

const (
	RuleKindDeny    RuleKind = "deny"
	RuleKindAllow   RuleKind = "allow"
	RuleKindRequire RuleKind = "require"
)

type ComplianceCertification string

const (
	CertSOC2     ComplianceCertification = "SOC2"
	CertISO27001 ComplianceCertification = "ISO27001"
	CertHIPAA    ComplianceCertification = "HIPAA"
	CertGDPR     ComplianceCertification = "GDPR"
	CertPCIDSS   ComplianceCertification = "PCI-DSS"
	CertFedRAMP  ComplianceCertification = "FedRAMP"
	CertSOC3     ComplianceCertification = "SOC3"
	CertISO9001  ComplianceCertification = "ISO9001"
)

type DataRegion string

const (
	RegionUS     DataRegion = "US"
	RegionEU     DataRegion = "EU"
	RegionAPAC   DataRegion = "APAC"
	RegionUK     DataRegion = "UK"
	RegionCA     DataRegion = "CA"
	RegionAU     DataRegion = "AU"
	RegionJP     DataRegion = "JP"
	RegionGlobal DataRegion = "GLOBAL"
)

type TelemetryLevel string

const (
	TelemetryNone    TelemetryLevel = "none"
	TelemetryMinimal TelemetryLevel = "minimal"
	TelemetryBasic   TelemetryLevel = "basic"
	TelemetryFull    TelemetryLevel = "full"
)

type RiskLevel string

const (
	RiskLevelMinimal  RiskLevel = "minimal"
	RiskLevelLow      RiskLevel = "low"
	RiskLevelMedium   RiskLevel = "medium"
	RiskLevelHigh     RiskLevel = "high"
	RiskLevelCritical RiskLevel = "critical"
)

type Monitoring struct {
	Telemetry *TelemetryConfig `json:"telemetry,omitempty" yaml:"telemetry,omitempty"`
	AuditLogs *AuditLogConfig  `json:"audit_logs,omitempty" yaml:"audit_logs,omitempty"`
}

type TelemetryConfig struct {
	Enabled    bool           `json:"enabled" yaml:"enabled"`
	Level      TelemetryLevel `json:"level,omitempty" yaml:"level,omitempty"`
	Endpoint   string         `json:"endpoint,omitempty" yaml:"endpoint,omitempty"`
	SampleRate float64        `json:"sample_rate,omitempty" yaml:"sample_rate,omitempty"`
}

type AuditLogConfig struct {
	Enabled       bool   `json:"enabled" yaml:"enabled"`
	Format        string `json:"format,omitempty" yaml:"format,omitempty"`
	RetentionDays int    `json:"retention_days,omitempty" yaml:"retention_days,omitempty"`
}

type Identity struct {
	Publisher *Publisher `json:"publisher,omitempty" yaml:"publisher,omitempty"`
	Signing   *Signing   `json:"signing,omitempty" yaml:"signing,omitempty"`
}

type Publisher struct {
	ID          string `json:"id" yaml:"id"`
	Certificate string `json:"certificate,omitempty" yaml:"certificate,omitempty"`
	Name        string `json:"name,omitempty" yaml:"name,omitempty"`
	URL         string `json:"url,omitempty" yaml:"url,omitempty"`
	VerifiedAt  string `json:"verified_at,omitempty" yaml:"verified_at,omitempty"`
}

type Signing struct {
	Algorithm   SigningAlgorithm `json:"algorithm" yaml:"algorithm"`
	Fingerprint string           `json:"fingerprint,omitempty" yaml:"fingerprint,omitempty"`
	KeyID       string           `json:"key_id,omitempty" yaml:"key_id,omitempty"`
	CreatedAt   string           `json:"created_at,omitempty" yaml:"created_at,omitempty"`
	ExpiresAt   string           `json:"expires_at,omitempty" yaml:"expires_at,omitempty"`
}

type SecurityContact struct {
	Email       string       `json:"email" yaml:"email"`
	ResponseSLA *ResponseSLA `json:"response_sla,omitempty" yaml:"response_sla,omitempty"`
	Disclosure  *Disclosure  `json:"disclosure,omitempty" yaml:"disclosure,omitempty"`
	PGPKey      string       `json:"pgp_key,omitempty" yaml:"pgp_key,omitempty"`
}

type ResponseSLA struct {
	Critical string `json:"critical,omitempty" yaml:"critical,omitempty"`
	High     string `json:"high,omitempty" yaml:"high,omitempty"`
	Medium   string `json:"medium,omitempty" yaml:"medium,omitempty"`
	Low      string `json:"low,omitempty" yaml:"low,omitempty"`
}

type Disclosure struct {
	Policy DisclosurePolicy `json:"policy" yaml:"policy"`
	URL    string           `json:"url,omitempty" yaml:"url,omitempty"`
}

type Artifact struct {
	Type      []ArtifactType `json:"type" yaml:"type"`
	Integrity *Integrity     `json:"integrity,omitempty" yaml:"integrity,omitempty"`
	Version   string         `json:"version,omitempty" yaml:"version,omitempty"`
	Purchased string         `json:"purchased,omitempty" yaml:"purchased,omitempty"`
	Committed string         `json:"committed,omitempty" yaml:"committed,omitempty"`
}

type Integrity struct {
	Algorithm IntegrityAlgorithm `json:"algorithm" yaml:"algorithm"`
	Hash      *HashInfo          `json:"hash,omitempty" yaml:"hash,omitempty"`
	Merkle    *MerkleProof       `json:"merkle,omitempty" yaml:"merkle,omitempty"`
}

type HashInfo struct {
	Value     string `json:"value" yaml:"value"`
	Timestamp string `json:"timestamp,omitempty" yaml:"timestamp,omitempty"`
}

type MerkleProof struct {
	Root      string   `json:"root,omitempty" yaml:"root,omitempty"`
	Path      []string `json:"path,omitempty" yaml:"path,omitempty"`
	LeafCount int      `json:"leaf_count,omitempty" yaml:"leaf_count,omitempty"`
}

type Permissions struct {
	Network     *NetworkPermissions    `json:"network,omitempty" yaml:"network,omitempty"`
	Filesystem  *FilesystemPermissions `json:"filesystem,omitempty" yaml:"filesystem,omitempty"`
	Secrets     *SecretsPermissions    `json:"secrets,omitempty" yaml:"secrets,omitempty"`
	Environment []string               `json:"environment,omitempty" yaml:"environment,omitempty"`
	APIs        *APIPermissions        `json:"apis,omitempty" yaml:"apis,omitempty"`
}

type NetworkPermissions struct {
	Outbound  NetworkAccess `json:"outbound,omitempty" yaml:"outbound,omitempty"`
	Inbound   NetworkAccess `json:"inbound,omitempty" yaml:"inbound,omitempty"`
	Allowlist []string      `json:"allowlist,omitempty" yaml:"allowlist,omitempty"`
	Denylist  []string      `json:"denylist,omitempty" yaml:"denylist,omitempty"`
}

type FilesystemPermissions struct {
	Read        []FilesystemAccess `json:"read,omitempty" yaml:"read,omitempty"`
	Write       []FilesystemAccess `json:"write,omitempty" yaml:"write,omitempty"`
	DeniedPaths []string           `json:"denied_paths,omitempty" yaml:"denied_paths,omitempty"`
}

type SecretsPermissions struct {
	Access    SecretsAccess `json:"access,omitempty" yaml:"access,omitempty"`
	Allowlist []string      `json:"allowlist,omitempty" yaml:"allowlist,omitempty"`
}

type APIPermissions struct {
	Allowed []string `json:"allowed,omitempty" yaml:"allowed,omitempty"`
	Denied  []string `json:"denied,omitempty" yaml:"denied,omitempty"`
}

type Dependencies struct {
	VerifiedOnly       bool     `json:"verified_only,omitempty" yaml:"verified_only,omitempty"`
	RequiredSignatures bool     `json:"required_signatures,omitempty" yaml:"required_signatures,omitempty"`
	Allowlist          []string `json:"allowlist,omitempty" yaml:"allowlist,omitempty"`
	Denylist           []string `json:"denylist,omitempty" yaml:"denylist,omitempty"`
	MinSecurityLevel   string   `json:"min_security_level,omitempty" yaml:"min_security_level,omitempty"`
}

type Runtime struct {
	Sandbox   *SandboxConfig   `json:"sandbox,omitempty" yaml:"sandbox,omitempty"`
	Isolation *IsolationConfig `json:"isolation,omitempty" yaml:"isolation,omitempty"`
	Resources *ResourceLimits  `json:"resources,omitempty" yaml:"resources,omitempty"`
}

type SandboxConfig struct {
	Type     SandboxType `json:"type,omitempty" yaml:"type,omitempty"`
	WASM     bool        `json:"wasm,omitempty" yaml:"wasm,omitempty"`
	Landlock bool        `json:"landlock,omitempty" yaml:"landlock,omitempty"`
}

type IsolationConfig struct {
	Level           IsolationLevel `json:"level,omitempty" yaml:"level,omitempty"`
	Namespace       bool           `json:"namespace,omitempty" yaml:"namespace,omitempty"`
	Cgroups         bool           `json:"cgroups,omitempty" yaml:"cgroups,omitempty"`
	Seccomp         bool           `json:"seccomp,omitempty" yaml:"seccomp,omitempty"`
	NoNewPrivileges bool           `json:"no_new_privileges,omitempty" yaml:"no_new_privileges,omitempty"`
}

type ResourceLimits struct {
	MemoryMB         int    `json:"memory_mb,omitempty" yaml:"memory_mb,omitempty"`
	TimeoutMS        int    `json:"timeout_ms,omitempty" yaml:"timeout_ms,omitempty"`
	CPUQuota         int    `json:"cpu_quota,omitempty" yaml:"cpu_quota,omitempty"`
	NetworkBandwidth string `json:"network_bandwidth,omitempty" yaml:"network_bandwidth,omitempty"`
}

type Compliance struct {
	Certifications []ComplianceCertification `json:"certifications,omitempty" yaml:"certifications,omitempty"`
	DataRegions    []DataRegion              `json:"data_regions,omitempty" yaml:"data_regions,omitempty"`
	DataHandling   string                    `json:"data_handling,omitempty" yaml:"data_handling,omitempty"`
}

type IncidentResponse struct {
	StatusPage *StatusPageConfig `json:"status_page,omitempty" yaml:"status_page,omitempty"`
	Advisories *AdvisoriesConfig `json:"advisories,omitempty" yaml:"advisories,omitempty"`
}

type StatusPageConfig struct {
	URL   string `json:"url" yaml:"url"`
	Token string `json:"token,omitempty" yaml:"token,omitempty"`
}

type AdvisoriesConfig struct {
	Feed     *FeedConfig     `json:"feed,omitempty" yaml:"feed,omitempty"`
	Critical []Vulnerability `json:"critical,omitempty" yaml:"critical,omitempty"`
}

type FeedConfig struct {
	URL    string `json:"url" yaml:"url"`
	Type   string `json:"type,omitempty" yaml:"type,omitempty"`
	Format string `json:"format,omitempty" yaml:"format,omitempty"`
}

type Vulnerability struct {
	ID           string   `json:"id" yaml:"id"`
	Severity     Severity `json:"severity" yaml:"severity"`
	Title        string   `json:"title" yaml:"title"`
	Description  string   `json:"description,omitempty" yaml:"description,omitempty"`
	DisclosureAt string   `json:"disclosure_at,omitempty" yaml:"disclosure_at,omitempty"`
	ResolvedAt   string   `json:"resolved_at,omitempty" yaml:"resolved_at,omitempty"`
	CVE          string   `json:"cve,omitempty" yaml:"cve,omitempty"`
	CVSS         float64  `json:"cvss,omitempty" yaml:"cvss,omitempty"`
}

type SecurityManifest struct {
	Version          string                 `json:"version" yaml:"version"`
	Kind             string                 `json:"kind,omitempty" yaml:"kind,omitempty"`
	Identity         *Identity              `json:"identity,omitempty" yaml:"identity,omitempty"`
	SecurityContact  *SecurityContact       `json:"security_contact,omitempty" yaml:"security_contact,omitempty"`
	Artifact         *Artifact              `json:"artifact,omitempty" yaml:"artifact,omitempty"`
	Permissions      *Permissions           `json:"permissions,omitempty" yaml:"permissions,omitempty"`
	Dependencies     *Dependencies          `json:"dependencies,omitempty" yaml:"dependencies,omitempty"`
	Runtime          *Runtime               `json:"runtime,omitempty" yaml:"runtime,omitempty"`
	Monitoring       *Monitoring            `json:"monitoring,omitempty" yaml:"monitoring,omitempty"`
	Compliance       *Compliance            `json:"compliance,omitempty" yaml:"compliance,omitempty"`
	IncidentResponse *IncidentResponse      `json:"incident_response,omitempty" yaml:"incident_response,omitempty"`
	Vulnerabilities  []Vulnerability        `json:"vulnerabilities,omitempty" yaml:"vulnerabilities,omitempty"`
	CreatedAt        string                 `json:"created_at,omitempty" yaml:"created_at,omitempty"`
	UpdatedAt        string                 `json:"updated_at,omitempty" yaml:"updated_at,omitempty"`
	ExpiresAt        string                 `json:"expires_at,omitempty" yaml:"expires_at,omitempty"`
	Metadata         map[string]interface{} `json:"metadata,omitempty" yaml:"metadata,omitempty"`
}

func (sm *SecurityManifest) GetVersion() string {
	return sm.Version
}

func (sm *SecurityManifest) GetKind() string {
	if sm.Kind != "" {
		return sm.Kind
	}
	return SecurityManifestKind
}

func (sm *SecurityManifest) GetPublisherID() string {
	if sm.Identity != nil && sm.Identity.Publisher != nil {
		return sm.Identity.Publisher.ID
	}
	return ""
}

func (sm *SecurityManifest) GetSigningAlgorithm() SigningAlgorithm {
	if sm.Identity != nil && sm.Identity.Signing != nil {
		return sm.Identity.Signing.Algorithm
	}
	return AlgorithmEd25519
}

func (sm *SecurityManifest) GetArtifactTypes() []ArtifactType {
	if sm.Artifact != nil {
		return sm.Artifact.Type
	}
	return nil
}

func (sm *SecurityManifest) HasNetworkAccess() bool {
	if sm.Permissions != nil && sm.Permissions.Network != nil {
		return sm.Permissions.Network.Outbound != NetworkAccessNone ||
			sm.Permissions.Network.Inbound != NetworkAccessNone
	}
	return false
}

func (sm *SecurityManifest) HasFilesystemWriteAccess() bool {
	if sm.Permissions != nil && sm.Permissions.Filesystem != nil {
		for _, access := range sm.Permissions.Filesystem.Write {
			if access == FilesystemAccessFull || access == FilesystemAccessWrite || access == FilesystemAccessTemp {
				return true
			}
		}
	}
	return false
}

func (sm *SecurityManifest) HasSecretsAccess() bool {
	if sm.Permissions != nil && sm.Permissions.Secrets != nil {
		return sm.Permissions.Secrets.Access != SecretsAccessNone
	}
	return false
}

func (sm *SecurityManifest) GetRiskLevel() RiskLevel {
	level := RiskLevelMedium

	if sm.HasNetworkAccess() {
		level = RiskLevelHigh
	}
	if sm.HasFilesystemWriteAccess() {
		level = RiskLevelHigh
	}
	if sm.HasSecretsAccess() {
		level = RiskLevelCritical
	}

	if sm.Runtime != nil && sm.Runtime.Isolation != nil {
		switch sm.Runtime.Isolation.Level {
		case IsolationLevelStrict, IsolationLevelHigh:
			level = RiskLevelLow
		case IsolationLevelMedium:
			if level == RiskLevelCritical {
				level = RiskLevelMedium
			}
		case IsolationLevelNone:
			level = RiskLevelCritical
		}
	}

	return level
}

type SecurityBinary struct {
	Magic         [4]byte
	SchemaVersion uint32
	Header        BinaryHeader
	Payload       BinaryPayload
	Signature     [64]byte
}

type BinaryHeader struct {
	FormatVersion    uint32                    `cbor:"1,keyasint"`
	ManifestVersion  string                    `cbor:"2,keyasint"`
	ID               string                    `cbor:"3,keyasint"`
	PublisherID      string                    `cbor:"4,keyasint"`
	CertificateID    string                    `cbor:"5,keyasint"`
	SigningAlgorithm SigningAlgorithm          `cbor:"6,keyasint"`
	KeyID            string                    `cbor:"7,keyasint"`
	ArtifactTypes    []ArtifactType            `cbor:"8,keyasint"`
	IntegrityAlgo    IntegrityAlgorithm        `cbor:"9,keyasint"`
	ArtifactHash     string                    `cbor:"10,keyasint"`
	CreatedAt        uint64                    `cbor:"11,keyasint"`
	ExpiresAt        uint64                    `cbor:"12,keyasint"`
	NetworkOutbound  NetworkAccess             `cbor:"13,keyasint"`
	NetworkInbound   NetworkAccess             `cbor:"14,keyasint"`
	FilesystemRead   []FilesystemAccess        `cbor:"15,keyasint"`
	FilesystemWrite  []FilesystemAccess        `cbor:"16,keyasint"`
	SecretsAccess    SecretsAccess             `cbor:"17,keyasint"`
	IsolationLevel   IsolationLevel            `cbor:"18,keyasint"`
	SandboxType      SandboxType               `cbor:"19,keyasint"`
	RiskLevel        RiskLevel                 `cbor:"20,keyasint"`
	Certifications   []ComplianceCertification `cbor:"21,keyasint"`
	DataRegions      []DataRegion              `cbor:"22,keyasint"`
	Telemetry        bool                      `cbor:"23,keyasint"`
	AuditLogs        bool                      `cbor:"24,keyasint"`
	MetadataSHA256   string                    `cbor:"25,keyasint"`
}

type BinaryPayload struct {
	FullManifestJSON []byte `cbor:"1,keyasint"`
	PermissionsJSON  []byte `cbor:"2,keyasint"`
	ComplianceJSON   []byte `cbor:"3,keyasint"`
}

func (sb *SecurityBinary) WithoutSignature() []byte {
	data := make([]byte, 0, 4+4+4+sb.Header.Size()+len(sb.Payload.FullManifestJSON)+len(sb.Payload.PermissionsJSON)+len(sb.Payload.ComplianceJSON))

	var magic [4]byte
	copy(magic[:], MagicFFBIN)

	data = append(data, magic[:]...)

	schemaVerBytes := [4]byte{
		byte((sb.SchemaVersion >> 24) & 0xff),
		byte((sb.SchemaVersion >> 16) & 0xff),
		byte((sb.SchemaVersion >> 8) & 0xff),
		byte(sb.SchemaVersion & 0xff),
	}
	data = append(data, schemaVerBytes[:]...)

	return data
}

func (h *BinaryHeader) Size() int {
	return 200
}

type SecurityPolicy struct {
	Version     string          `json:"version" yaml:"version"`
	Name        string          `json:"name,omitempty" yaml:"name,omitempty"`
	Description string          `json:"description,omitempty" yaml:"description,omitempty"`
	Rules       []PolicyRule    `json:"rules" yaml:"rules"`
	Metadata    *PolicyMetadata `json:"metadata,omitempty" yaml:"metadata,omitempty"`
}

type PolicyMetadata struct {
	CreatedAt    string `json:"created_at,omitempty" yaml:"created_at,omitempty"`
	UpdatedAt    string `json:"updated_at,omitempty" yaml:"updated_at,omitempty"`
	Organization string `json:"organization,omitempty" yaml:"organization,omitempty"`
	Enforced     bool   `json:"enforced,omitempty" yaml:"enforced,omitempty"`
}

type PolicyRule struct {
	Kind    RuleKind     `json:"kind" yaml:"kind"`
	Deny    *DenyRule    `json:"deny,omitempty" yaml:"deny,omitempty"`
	Allow   *AllowRule   `json:"allow,omitempty" yaml:"allow,omitempty"`
	Require *RequireRule `json:"require,omitempty" yaml:"require,omitempty"`
}

type DenyRule struct {
	UnsignedPackages      bool     `json:"unsigned_packages,omitempty" yaml:"unsigned_packages,omitempty"`
	UnverifiedPublishers  bool     `json:"unverified_publishers,omitempty" yaml:"unverified_publishers,omitempty"`
	NetworkAccess         bool     `json:"network_access,omitempty" yaml:"network_access,omitempty"`
	FilesystemWriteAccess bool     `json:"filesystem_write_access,omitempty" yaml:"filesystem_write_access,omitempty"`
	SecretsAccess         bool     `json:"secrets_access,omitempty" yaml:"secrets_access,omitempty"`
	UnscannedCode         bool     `json:"unscanned_code,omitempty" yaml:"unscanned_code,omitempty"`
	MinIsolationLevel     string   `json:"min_isolation_level,omitempty" yaml:"min_isolation_level,omitempty"`
	RiskLevelAbove        string   `json:"risk_level_above,omitempty" yaml:"risk_level_above,omitempty"`
	ArtifactTypes         []string `json:"artifact_types,omitempty" yaml:"artifact_types,omitempty"`
	Publishers            []string `json:"publishers,omitempty" yaml:"publishers,omitempty"`
}

type AllowRule struct {
	ArtifactTypes   []string `json:"artifact_types,omitempty" yaml:"artifact_types,omitempty"`
	Publishers      []string `json:"publishers,omitempty" yaml:"publishers,omitempty"`
	Signatures      []string `json:"signatures,omitempty" yaml:"signatures,omitempty"`
	NetworkAccess   []string `json:"network_access,omitempty" yaml:"network_access,omitempty"`
	IsolationLevels []string `json:"isolation_levels,omitempty" yaml:"isolation_levels,omitempty"`
}

type RequireRule struct {
	PublisherVerified     bool     `json:"publisher_verified,omitempty" yaml:"publisher_verified,omitempty"`
	VulnerabilityScan     bool     `json:"vulnerability_scan,omitempty" yaml:"vulnerability_scan,omitempty"`
	DependencySignatures  bool     `json:"dependency_signatures,omitempty" yaml:"dependency_signatures,omitempty"`
	AuditLogs             bool     `json:"audit_logs,omitempty" yaml:"audit_logs,omitempty"`
	Telemetry             bool     `json:"telemetry,omitempty" yaml:"telemetry,omitempty"`
	SecurityManifest      bool     `json:"security_manifest,omitempty" yaml:"security_manifest,omitempty"`
	MinIsolationLevel     string   `json:"min_isolation_level,omitempty" yaml:"min_isolation_level,omitempty"`
	Compliance            []string `json:"compliance,omitempty" yaml:"compliance,omitempty"`
	DataRegions           []string `json:"data_regions,omitempty" yaml:"data_regions,omitempty"`
	MaxRiskLevel          string   `json:"max_risk_level,omitempty" yaml:"max_risk_level,omitempty"`
	AllowedCertifications []string `json:"allowed_certifications,omitempty" yaml:"allowed_certifications,omitempty"`
}

type PolicyViolation struct {
	Rule        string   `json:"rule"`
	Kind        RuleKind `json:"kind"`
	Description string   `json:"description"`
	Severity    Severity `json:"severity"`
}

func (p *SecurityPolicy) Evaluate(manifest *SecurityManifest) []PolicyViolation {
	violations := make([]PolicyViolation, 0)

	for i, rule := range p.Rules {
		switch rule.Kind {
		case RuleKindDeny:
			if rule.Deny != nil {
				violations = append(violations, p.evaluateDenyRule(i, rule.Deny, manifest)...)
			}
		case RuleKindRequire:
			if rule.Require != nil {
				violations = append(violations, p.evaluateRequireRule(i, rule.Require, manifest)...)
			}
		}
	}

	return violations
}

func (p *SecurityPolicy) evaluateDenyRule(idx int, rule *DenyRule, manifest *SecurityManifest) []PolicyViolation {
	violations := make([]PolicyViolation, 0)
	ruleID := fmt.Sprintf("deny_rule_%d", idx)

	if rule.UnsignedPackages && manifest.Identity == nil {
		violations = append(violations, PolicyViolation{
			Rule:        ruleID,
			Kind:        RuleKindDeny,
			Description: "Package has no security identity but policy requires signatures",
			Severity:    SeverityHigh,
		})
	}

	if rule.UnverifiedPublishers && manifest.Identity != nil && manifest.Identity.Publisher != nil {
		if manifest.Identity.Publisher.Certificate == "" {
			violations = append(violations, PolicyViolation{
				Rule:        ruleID,
				Kind:        RuleKindDeny,
				Description: "Publisher has no certificate but policy requires verification",
				Severity:    SeverityHigh,
			})
		}
	}

	if rule.NetworkAccess && manifest.HasNetworkAccess() {
		violations = append(violations, PolicyViolation{
			Rule:        ruleID,
			Kind:        RuleKindDeny,
			Description: "Package has network access but policy denies it",
			Severity:    SeverityCritical,
		})
	}

	if rule.FilesystemWriteAccess && manifest.HasFilesystemWriteAccess() {
		violations = append(violations, PolicyViolation{
			Rule:        ruleID,
			Kind:        RuleKindDeny,
			Description: "Package has filesystem write access but policy denies it",
			Severity:    SeverityCritical,
		})
	}

	if rule.SecretsAccess && manifest.HasSecretsAccess() {
		violations = append(violations, PolicyViolation{
			Rule:        ruleID,
			Kind:        RuleKindDeny,
			Description: "Package has secrets access but policy denies it",
			Severity:    SeverityCritical,
		})
	}

	if rule.MinIsolationLevel != "" && manifest.Runtime != nil && manifest.Runtime.Isolation != nil {
		if !isIsolationLevelAtLeast(string(manifest.Runtime.Isolation.Level), rule.MinIsolationLevel) {
			violations = append(violations, PolicyViolation{
				Rule:        ruleID,
				Kind:        RuleKindDeny,
				Description: fmt.Sprintf("Package isolation level is below minimum required: %s", rule.MinIsolationLevel),
				Severity:    SeverityHigh,
			})
		}
	}

	return violations
}

func (p *SecurityPolicy) evaluateRequireRule(idx int, rule *RequireRule, manifest *SecurityManifest) []PolicyViolation {
	violations := make([]PolicyViolation, 0)
	ruleID := fmt.Sprintf("require_rule_%d", idx)

	if rule.PublisherVerified {
		if manifest.Identity == nil || manifest.Identity.Publisher == nil || manifest.Identity.Publisher.Certificate == "" {
			violations = append(violations, PolicyViolation{
				Rule:        ruleID,
				Kind:        RuleKindRequire,
				Description: "Policy requires verified publisher but none found",
				Severity:    SeverityHigh,
			})
		}
	}

	if rule.VulnerabilityScan {
		if len(manifest.Vulnerabilities) > 0 {
			hasUnresolved := false
			for _, v := range manifest.Vulnerabilities {
				if v.ResolvedAt == "" {
					hasUnresolved = true
					break
				}
			}
			if hasUnresolved {
				violations = append(violations, PolicyViolation{
					Rule:        ruleID,
					Kind:        RuleKindRequire,
					Description: "Policy requires vulnerability scan but unresolved vulnerabilities exist",
					Severity:    SeverityHigh,
				})
			}
		}
	}

	if rule.MinIsolationLevel != "" && manifest.Runtime != nil && manifest.Runtime.Isolation != nil {
		if !isIsolationLevelAtLeast(string(manifest.Runtime.Isolation.Level), rule.MinIsolationLevel) {
			violations = append(violations, PolicyViolation{
				Rule: ruleID,
				Kind: RuleKindRequire,
				Description: fmt.Sprintf("Policy requires minimum isolation level %s but package has %s",
					rule.MinIsolationLevel, manifest.Runtime.Isolation.Level),
				Severity: SeverityHigh,
			})
		}
	}

	if rule.MaxRiskLevel != "" {
		riskLevel := manifest.GetRiskLevel()
		if isRiskLevelAbove(string(riskLevel), rule.MaxRiskLevel) {
			violations = append(violations, PolicyViolation{
				Rule: ruleID,
				Kind: RuleKindRequire,
				Description: fmt.Sprintf("Policy requires max risk level %s but package has %s",
					rule.MaxRiskLevel, riskLevel),
				Severity: SeverityMedium,
			})
		}
	}

	return violations
}

func isIsolationLevelAtLeast(current, minimum string) bool {
	levels := map[string]int{
		"none":   0,
		"low":    1,
		"medium": 2,
		"high":   3,
		"strict": 4,
	}

	c, ok := levels[current]
	if !ok {
		return false
	}
	m, ok := levels[minimum]
	if !ok {
		return false
	}

	return c >= m
}

func isRiskLevelAbove(current, maximum string) bool {
	levels := map[string]int{
		"minimal":  0,
		"low":      1,
		"medium":   2,
		"high":     3,
		"critical": 4,
	}

	c, ok := levels[current]
	if !ok {
		return false
	}
	m, ok := levels[maximum]
	if !ok {
		return false
	}

	return c > m
}

type VerificationResult struct {
	Valid            bool              `json:"valid"`
	PublisherID      string            `json:"publisher_id,omitempty"`
	CertificateValid bool              `json:"certificate_valid,omitempty"`
	SignatureValid   bool              `json:"signature_valid,omitempty"`
	ManifestValid    bool              `json:"manifest_valid,omitempty"`
	PermissionsOK    bool              `json:"permissions_ok,omitempty"`
	DependenciesOK   bool              `json:"dependencies_ok,omitempty"`
	PolicyViolations []PolicyViolation `json:"policy_violations,omitempty"`
	Errors           []string          `json:"errors,omitempty"`
	Warnings         []string          `json:"warnings,omitempty"`
	VerifiedAt       time.Time         `json:"verified_at"`
}
