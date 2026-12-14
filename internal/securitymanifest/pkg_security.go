package securitymanifest

import (
	"crypto/ed25519"
	"fmt"
)

const (
	SecurityManifestFile  = "security.ffsec"
	SecurityBinaryFile    = "security.ffbin"
	SecuritySignatureFile = "security.sig"
)

type PackageSecurity struct {
	Manifest *SecurityManifest
	Binary   *SecurityBinary
}

func (p *PackageSecurity) Validate() error {
	if p.Manifest != nil {
		if err := ValidateManifest(p.Manifest); err != nil {
			return fmt.Errorf("manifest validation: %w", err)
		}
	}
	if p.Binary != nil {
		if err := p.Binary.Header.Validate(); err != nil {
			return fmt.Errorf("binary header validation: %w", err)
		}
	}
	return nil
}

func (p *PackageSecurity) Sign(priv ed25519.PrivateKey) error {
	if p.Binary != nil {
		// SignBinary modifies the Binary in place
		if err := SignBinary(p.Binary, priv); err != nil {
			return fmt.Errorf("failed to sign binary: %w", err)
		}
		return nil
	}
	return nil
}

func (p *PackageSecurity) Verify(pubKey ed25519.PublicKey) error {
	if p.Binary != nil {
		return p.Binary.Verify(pubKey)
	}
	return fmt.Errorf("no binary to verify")
}

func (p *PackageSecurity) IsSigned() bool {
	return p.Binary != nil && p.Binary.Signature != [64]byte{}
}

type SecurityInfo struct {
	Publisher       string         `json:"publisher"`
	Verified        bool           `json:"verified"`
	Certificate     string         `json:"certificate"`
	SignatureValid  bool           `json:"signature_valid"`
	SecurityLevel   string         `json:"security_level"`
	TrustScore      int            `json:"trust_score"`
	NetworkAccess   NetworkAccess  `json:"network_access"`
	SecretsAccess   SecretsAccess  `json:"secrets_access"`
	SandboxType     SandboxType    `json:"sandbox_type"`
	IsolationLevel  IsolationLevel `json:"isolation_level"`
	ComplianceCerts []string       `json:"compliance_certifications"`
	DataRegions     []string       `json:"data_regions"`
	TenantID        string         `json:"tenant_id,omitempty"`
	OrganizationID  string         `json:"organization_id,omitempty"`
}

func (p *PackageSecurity) ToSecurityInfo() *SecurityInfo {
	if p.Binary == nil {
		return nil
	}
	return &SecurityInfo{
		Publisher:       p.Binary.Header.PublisherID,
		Verified:        p.Binary.Header.CertificateID != "",
		Certificate:     p.Binary.Header.CertificateID,
		SignatureValid:  p.IsSigned(),
		SecurityLevel:   string(p.Binary.Header.RiskLevel),
		TrustScore:      int(p.Binary.Header.RiskLevelToTrustScore()),
		NetworkAccess:   p.Binary.Header.NetworkOutbound,
		SecretsAccess:   p.Binary.Header.SecretsAccess,
		SandboxType:     p.Binary.Header.SandboxType,
		IsolationLevel:  p.Binary.Header.IsolationLevel,
		ComplianceCerts: certsToStrings(p.Binary.Header.Certifications),
		DataRegions:     regionsToStrings(p.Binary.Header.DataRegions),
	}
}

func certsToStrings(certs []ComplianceCertification) []string {
	result := make([]string, len(certs))
	for i, c := range certs {
		result[i] = string(c)
	}
	return result
}

func regionsToStrings(regions []DataRegion) []string {
	result := make([]string, len(regions))
	for i, r := range regions {
		result[i] = string(r)
	}
	return result
}

func NewPackageSecurity(m *SecurityManifest) (*PackageSecurity, error) {
	if err := ValidateManifest(m); err != nil {
		return nil, err
	}

	binary, err := ManifestToBinary(m)
	if err != nil {
		return nil, fmt.Errorf("convert manifest to binary: %w", err)
	}

	return &PackageSecurity{
		Manifest: m,
		Binary:   binary,
	}, nil
}

func (h *BinaryHeader) Validate() error {
	if h.FormatVersion != SchemaVersionFFBIN {
		return fmt.Errorf("unsupported format version: %d", h.FormatVersion)
	}
	return nil
}

func (h *BinaryHeader) RiskLevelToTrustScore() int {
	switch h.RiskLevel {
	case RiskLevelMinimal:
		return 100
	case RiskLevelLow:
		return 80
	case RiskLevelMedium:
		return 60
	case RiskLevelHigh:
		return 40
	case RiskLevelCritical:
		return 20
	default:
		return 50
	}
}

func Verify(sb *SecurityBinary, pubKey ed25519.PublicKey) error {
	return sb.Verify(pubKey)
}
