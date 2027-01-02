package securitymanifest

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/fxamacker/cbor/v2"

	"gopkg.in/yaml.v3"
)

var (
	ErrInvalidYAML     = errors.New("invalid YAML format")
	ErrInvalidJSON     = errors.New("invalid JSON format")
	ErrInvalidManifest = errors.New("invalid security manifest")
	ErrMissingVersion  = errors.New("missing required version field")
)

func ParseYAML(data []byte) (*SecurityManifest, error) {
	var manifest SecurityManifest
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidYAML, err)
	}

	if err := ValidateManifest(&manifest); err != nil {
		return nil, err
	}

	return &manifest, nil
}

func ParseJSON(data []byte) (*SecurityManifest, error) {
	var manifest SecurityManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}

	if err := ValidateManifest(&manifest); err != nil {
		return nil, err
	}

	return &manifest, nil
}

func ParseFromFile(path string) (*SecurityManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	ext := filepath.Ext(path)
	switch ext {
	case ".yaml", ".yml":
		return ParseYAML(data)
	case ".json":
		return ParseJSON(data)
	case ".ffsec":
		if looksLikeJSON(data) {
			return ParseJSON(data)
		}
		return ParseYAML(data)
	default:
		if looksLikeJSON(data) {
			return ParseJSON(data)
		}
		return ParseYAML(data)
	}
}

func looksLikeJSON(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

func ValidateManifest(sm *SecurityManifest) error {
	if sm.Version == "" {
		return fmt.Errorf("%w: version is required", ErrInvalidManifest)
	}
	return nil
}

func ManifestToBinary(sm *SecurityManifest) (*SecurityBinary, error) {
	if err := ValidateManifest(sm); err != nil {
		return nil, err
	}

	unixNow := time.Now().Unix()
	if unixNow < 0 {
		unixNow = 0
	}
	now := uint64(unixNow)

	header := BinaryHeader{
		FormatVersion:    SchemaVersionFFBIN,
		ManifestVersion:  sm.Version,
		ID:               sm.GetPublisherID(),
		PublisherID:      sm.GetPublisherID(),
		SigningAlgorithm: sm.GetSigningAlgorithm(),
	}

	if sm.Identity != nil && sm.Identity.Publisher != nil {
		header.CertificateID = sm.Identity.Publisher.Certificate
	}

	if sm.Identity != nil && sm.Identity.Signing != nil {
		header.KeyID = sm.Identity.Signing.KeyID
	}

	if sm.Artifact != nil {
		header.ArtifactTypes = sm.Artifact.Type
		if sm.Artifact.Integrity != nil {
			header.IntegrityAlgo = sm.Artifact.Integrity.Algorithm
			if sm.Artifact.Integrity.Hash != nil {
				header.ArtifactHash = sm.Artifact.Integrity.Hash.Value
			}
		}
	}

	header.CreatedAt = now
	if sm.ExpiresAt != "" {
		if expTime, err := parseTime(sm.ExpiresAt); err == nil {
			sec := expTime.Unix()
			if sec < 0 {
				sec = 0
			}
			header.ExpiresAt = uint64(sec)
		}
	}

	if sm.Permissions != nil {
		if sm.Permissions.Network != nil {
			header.NetworkOutbound = sm.Permissions.Network.Outbound
			header.NetworkInbound = sm.Permissions.Network.Inbound
		}
		if sm.Permissions.Filesystem != nil {
			header.FilesystemRead = sm.Permissions.Filesystem.Read
			header.FilesystemWrite = sm.Permissions.Filesystem.Write
		}
		if sm.Permissions.Secrets != nil {
			header.SecretsAccess = sm.Permissions.Secrets.Access
		}
	}

	if sm.Runtime != nil {
		if sm.Runtime.Sandbox != nil {
			header.SandboxType = sm.Runtime.Sandbox.Type
		}
		if sm.Runtime.Isolation != nil {
			header.IsolationLevel = sm.Runtime.Isolation.Level
		}
	}

	header.RiskLevel = sm.GetRiskLevel()

	if sm.Compliance != nil {
		header.Certifications = sm.Compliance.Certifications
		header.DataRegions = sm.Compliance.DataRegions
	}

	if sm.Monitoring != nil {
		if sm.Monitoring.Telemetry != nil {
			header.Telemetry = sm.Monitoring.Telemetry.Enabled
		}
		if sm.Monitoring.AuditLogs != nil {
			header.AuditLogs = sm.Monitoring.AuditLogs.Enabled
		}
	}

	fullManifestJSON, err := json.Marshal(sm)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal full manifest: %w", err)
	}

	var permissionsJSON []byte
	if sm.Permissions != nil {
		permissionsJSON, err = json.Marshal(sm.Permissions)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal permissions: %w", err)
		}
	}

	var complianceJSON []byte
	if sm.Compliance != nil {
		complianceJSON, err = json.Marshal(sm.Compliance)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal compliance: %w", err)
		}
	}

	metadataSHA := sha256.Sum256(fullManifestJSON)
	header.MetadataSHA256 = fmt.Sprintf("%x", metadataSHA)

	payload := BinaryPayload{
		FullManifestJSON: fullManifestJSON,
		PermissionsJSON:  permissionsJSON,
		ComplianceJSON:   complianceJSON,
	}

	var magic [4]byte
	copy(magic[:], MagicFFBIN)

	return &SecurityBinary{
		Magic:         magic,
		SchemaVersion: SchemaVersionFFBIN,
		Header:        header,
		Payload:       payload,
	}, nil
}

func Encode(sb *SecurityBinary) ([]byte, error) {
	var buf bytes.Buffer

	buf.Write(sb.Magic[:])

	schemaVerBytes := [4]byte{
		byte((sb.SchemaVersion >> 24) & 0xff),
		byte((sb.SchemaVersion >> 16) & 0xff),
		byte((sb.SchemaVersion >> 8) & 0xff),
		byte(sb.SchemaVersion & 0xff),
	}
	buf.Write(schemaVerBytes[:])

	headerBytes, err := cbor.Marshal(sb.Header)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal header: %w", err)
	}

	headerLenBytes := [4]byte{
		byte((len(headerBytes) >> 24) & 0xff),
		byte((len(headerBytes) >> 16) & 0xff),
		byte((len(headerBytes) >> 8) & 0xff),
		byte(len(headerBytes) & 0xff),
	}
	buf.Write(headerLenBytes[:])

	buf.Write(headerBytes)

	payloadBytes, err := cbor.Marshal(sb.Payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal payload: %w", err)
	}

	buf.Write(payloadBytes)

	buf.Write(sb.Signature[:])

	return buf.Bytes(), nil
}

func WriteBinary(path string, sb *SecurityBinary) error {
	data, err := Encode(sb)
	if err != nil {
		return err
	}

	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("failed to write binary file: %w", err)
	}

	return nil
}

func WriteYAML(path string, sm *SecurityManifest) error {
	data, err := yaml.Marshal(sm)
	if err != nil {
		return fmt.Errorf("failed to marshal YAML: %w", err)
	}

	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("failed to write YAML file: %w", err)
	}

	return nil
}

func WriteJSON(path string, sm *SecurityManifest) error {
	data, err := json.MarshalIndent(sm, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal JSON: %w", err)
	}

	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("failed to write JSON file: %w", err)
	}

	return nil
}

func ComputeBinaryHash(data []byte) string {
	h := sha256.Sum256(data)
	return fmt.Sprintf("%x", h)
}

func ComputeManifestHash(sm *SecurityManifest) (string, error) {
	data, err := json.Marshal(sm)
	if err != nil {
		return "", fmt.Errorf("failed to marshal manifest: %w", err)
	}
	h := sha256.Sum256(data)
	return fmt.Sprintf("%x", h), nil
}

func parseTime(s string) (time.Time, error) {
	formats := []string{
		time.RFC3339,
		"2006-01-02T15:04:05Z",
		"2006-01-02",
	}

	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t, nil
		}
	}

	return time.Time{}, fmt.Errorf("cannot parse time: %s", s)
}

type BuildConfig struct {
	SourcePath     string
	OutputPath     string
	SigningKeyPath string
	Format         string
	Overwrite      bool
}

type BuildResult struct {
	ManifestPath string
	BinaryPath   string
	ManifestHash string
	BinaryHash   string
	SignatureHex string
}

func BuildFromYAML(sourcePath string, cfg *BuildConfig) (*BuildResult, error) {
	sm, err := ParseFromFile(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("failed to parse source: %w", err)
	}

	if cfg.SigningKeyPath != "" {
		keyData, err := os.ReadFile(cfg.SigningKeyPath)
		if err != nil {
			return nil, fmt.Errorf("failed to read signing key: %w", err)
		}

		var privKeyBytes []byte
		if bytes.HasPrefix(keyData, []byte("-----BEGIN")) {
			privKeyBytes, _, err = loadPrivateKeyFromPEM(keyData)
			if err != nil {
				return nil, fmt.Errorf("failed to parse private key: %w", err)
			}
		} else {
			privKeyBytes = keyData
		}

		if err := SignManifest(sm, privKeyBytes); err != nil {
			return nil, fmt.Errorf("failed to sign manifest: %w", err)
		}
	}

	manifestHash, err := ComputeManifestHash(sm)
	if err != nil {
		return nil, fmt.Errorf("failed to compute manifest hash: %w", err)
	}

	if cfg.OutputPath == "" {
		cfg.OutputPath = stripExt(sourcePath) + FFBinExtension
	}

	if err := WriteBinary(cfg.OutputPath, &SecurityBinary{}); err != nil {
		return nil, fmt.Errorf("failed to write binary: %w", err)
	}

	sb, err := ManifestToBinary(sm)
	if err != nil {
		return nil, fmt.Errorf("failed to convert to binary: %w", err)
	}

	if cfg.SigningKeyPath != "" {
		keyData, _ := os.ReadFile(cfg.SigningKeyPath)
		var privKeyBytes []byte
		if bytes.HasPrefix(keyData, []byte("-----BEGIN")) {
			privKeyBytes, _, _ = loadPrivateKeyFromPEM(keyData)
		} else {
			privKeyBytes = keyData
		}
		if err := SignBinary(sb, privKeyBytes); err != nil {
			return nil, fmt.Errorf("failed to sign binary: %w", err)
		}
	}

	data, err := Encode(sb)
	if err != nil {
		return nil, fmt.Errorf("failed to encode binary: %w", err)
	}

	if err := os.WriteFile(cfg.OutputPath, data, 0600); err != nil {
		return nil, fmt.Errorf("failed to write output: %w", err)
	}

	return &BuildResult{
		ManifestPath: sourcePath,
		BinaryPath:   cfg.OutputPath,
		ManifestHash: manifestHash,
		BinaryHash:   ComputeBinaryHash(data),
	}, nil
}

func stripExt(path string) string {
	if ext := filepath.Ext(path); ext != "" {
		return path[:len(path)-len(ext)]
	}
	return path
}
