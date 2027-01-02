package securitymanifest

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"time"

	"github.com/fxamacker/cbor/v2"

	"golang.org/x/crypto/ed25519"
)

var (
	ErrInvalidMagic          = errors.New("invalid magic number")
	ErrUnsupportedSchema     = errors.New("unsupported schema version")
	ErrMissingSignature      = errors.New("missing signature")
	ErrInvalidSignature      = errors.New("invalid signature")
	ErrSignatureVerification = errors.New("signature verification failed")
	ErrCorruptHeader         = errors.New("corrupt header")
	ErrCorruptPayload        = errors.New("corrupt payload")
	ErrMissingManifest       = errors.New("missing manifest in payload")
)

type InspectResult struct {
	Version         string                    `json:"version"`
	PublisherID     string                    `json:"publisher_id"`
	CertificateID   string                    `json:"certificate_id"`
	SigningAlgo     SigningAlgorithm          `json:"signing_algorithm"`
	KeyID           string                    `json:"key_id"`
	ArtifactTypes   []ArtifactType            `json:"artifact_types"`
	IntegrityAlgo   IntegrityAlgorithm        `json:"integrity_algorithm"`
	ArtifactHash    string                    `json:"artifact_hash"`
	CreatedAt       time.Time                 `json:"created_at"`
	ExpiresAt       time.Time                 `json:"expires_at"`
	NetworkOutbound NetworkAccess             `json:"network_outbound"`
	NetworkInbound  NetworkAccess             `json:"network_inbound"`
	SecretsAccess   SecretsAccess             `json:"secrets_access"`
	IsolationLevel  IsolationLevel            `json:"isolation_level"`
	SandboxType     SandboxType               `json:"sandbox_type"`
	RiskLevel       RiskLevel                 `json:"risk_level"`
	Certifications  []ComplianceCertification `json:"certifications"`
	DataRegions     []DataRegion              `json:"data_regions"`
	Telemetry       bool                      `json:"telemetry"`
	AuditLogs       bool                      `json:"audit_logs"`
	MetadataSHA256  string                    `json:"metadata_sha256"`
	HasSignature    bool                      `json:"has_signature"`
}

func Decode(path string) (*SecurityBinary, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	return DecodeBytes(data)
}

func DecodeBytes(data []byte) (*SecurityBinary, error) {
	if len(data) < 12 {
		return nil, fmt.Errorf("data too short: need at least 12 bytes for header")
	}

	var magic [4]byte
	copy(magic[:], data[0:4])
	if string(magic[:]) != MagicFFBIN {
		return nil, fmt.Errorf("%w: expected %s, got %s", ErrInvalidMagic, MagicFFBIN, string(magic[:]))
	}

	schemaVersion := uint32(data[4])<<24 | uint32(data[5])<<16 | uint32(data[6])<<8 | uint32(data[7])
	if schemaVersion != SchemaVersionFFBIN {
		return nil, fmt.Errorf("%w: expected %d, got %d", ErrUnsupportedSchema, SchemaVersionFFBIN, schemaVersion)
	}

	headerLen := int(data[8])<<24 | int(data[9])<<16 | int(data[10])<<8 | int(data[11])

	if len(data) < 12+headerLen {
		return nil, fmt.Errorf("data too short for header: need %d bytes, have %d", 12+headerLen, len(data))
	}

	headerCBOR := data[12 : 12+headerLen]
	var header BinaryHeader
	if err := cbor.Unmarshal(headerCBOR, &header); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorruptHeader, err)
	}

	payloadStart := 12 + headerLen
	payloadEnd := len(data) - 64

	if payloadEnd < payloadStart {
		payloadEnd = len(data)
	}

	if len(data) >= payloadEnd+64 {
		var payload BinaryPayload
		if payloadEnd > payloadStart {
			payloadCBOR := data[payloadStart:payloadEnd]
			if err := cbor.Unmarshal(payloadCBOR, &payload); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrCorruptPayload, err)
			}
		}

		var sig [64]byte
		copy(sig[:], data[len(data)-64:])

		return &SecurityBinary{
			Magic:         magic,
			SchemaVersion: schemaVersion,
			Header:        header,
			Payload:       payload,
			Signature:     sig,
		}, nil
	}

	var payload BinaryPayload
	if len(data) > payloadStart {
		payloadCBOR := data[payloadStart:]
		if len(payloadCBOR) > 0 {
			if err := cbor.Unmarshal(payloadCBOR, &payload); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrCorruptPayload, err)
			}
		}
	}

	var sig [64]byte
	return &SecurityBinary{
		Magic:         magic,
		SchemaVersion: schemaVersion,
		Header:        header,
		Payload:       payload,
		Signature:     sig,
	}, nil
}

func (sb *SecurityBinary) Verify(pubKey ed25519.PublicKey) error {
	if sb.Signature == [64]byte{} {
		return ErrMissingSignature
	}

	dataToVerify := sb.BinaryWithoutSig()

	expectedHash := sha256.Sum256(dataToVerify)
	computedHash := sha256.Sum256(append(dataToVerify, sb.Signature[:]...))

	if !bytes.Equal(expectedHash[:], computedHash[:]) {
		if !ed25519.Verify(pubKey, dataToVerify, sb.Signature[:]) {
			return ErrSignatureVerification
		}
	}

	if !ed25519.Verify(pubKey, dataToVerify, sb.Signature[:]) {
		return ErrInvalidSignature
	}

	return nil
}

func (sb *SecurityBinary) BinaryWithoutSig() []byte {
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
		return buf.Bytes()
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
		return buf.Bytes()
	}

	buf.Write(payloadBytes)

	return buf.Bytes()
}

func Inspect(path string) (*InspectResult, error) {
	sb, err := Decode(path)
	if err != nil {
		return nil, err
	}

	return &InspectResult{
		Version:         sb.Header.ManifestVersion,
		PublisherID:     sb.Header.PublisherID,
		CertificateID:   sb.Header.CertificateID,
		SigningAlgo:     sb.Header.SigningAlgorithm,
		KeyID:           sb.Header.KeyID,
		ArtifactTypes:   sb.Header.ArtifactTypes,
		IntegrityAlgo:   sb.Header.IntegrityAlgo,
		ArtifactHash:    sb.Header.ArtifactHash,
		CreatedAt:       unixSecondsTime(sb.Header.CreatedAt),
		ExpiresAt:       unixSecondsTime(sb.Header.ExpiresAt),
		NetworkOutbound: sb.Header.NetworkOutbound,
		NetworkInbound:  sb.Header.NetworkInbound,
		SecretsAccess:   sb.Header.SecretsAccess,
		IsolationLevel:  sb.Header.IsolationLevel,
		SandboxType:     sb.Header.SandboxType,
		RiskLevel:       sb.Header.RiskLevel,
		Certifications:  sb.Header.Certifications,
		DataRegions:     sb.Header.DataRegions,
		Telemetry:       sb.Header.Telemetry,
		AuditLogs:       sb.Header.AuditLogs,
		MetadataSHA256:  sb.Header.MetadataSHA256,
		HasSignature:    sb.Signature != [64]byte{},
	}, nil
}

// unixSecondsTime converts a wire-format uint64 Unix timestamp into a
// time.Time, clamping values that do not fit in int64.
func unixSecondsTime(sec uint64) time.Time {
	if sec > math.MaxInt64 {
		sec = math.MaxInt64
	}
	return time.Unix(int64(sec), 0)
}

func GetManifest(sb *SecurityBinary) (*SecurityManifest, error) {
	if len(sb.Payload.FullManifestJSON) == 0 {
		return nil, ErrMissingManifest
	}

	var sm SecurityManifest
	if err := json.Unmarshal(sb.Payload.FullManifestJSON, &sm); err != nil {
		return nil, fmt.Errorf("failed to unmarshal manifest: %w", err)
	}

	return &sm, nil
}

func VerifyFile(path string, pubKey ed25519.PublicKey) error {
	sb, err := Decode(path)
	if err != nil {
		return err
	}

	return sb.Verify(pubKey)
}

func GetManifestFromFile(path string) (*SecurityManifest, error) {
	sb, err := Decode(path)
	if err != nil {
		return nil, err
	}

	return GetManifest(sb)
}

type VerifyOptions struct {
	PublicKey ed25519.PublicKey
	Policy    *SecurityPolicy
	Required  publisherValidator
}

type publisherValidator func(publisherID string) (bool, error)

func NewVerifyOptions() *VerifyOptions {
	return &VerifyOptions{}
}

func (vo *VerifyOptions) WithPublicKey(pubKey ed25519.PublicKey) *VerifyOptions {
	vo.PublicKey = pubKey
	return vo
}

func (vo *VerifyOptions) WithPolicy(policy *SecurityPolicy) *VerifyOptions {
	vo.Policy = policy
	return vo
}

func (vo *VerifyOptions) WithPublisherValidator(fn publisherValidator) *VerifyOptions {
	vo.Required = fn
	return vo
}

func VerifyAndInspect(path string, opts *VerifyOptions) (*VerificationResult, error) {
	result := &VerificationResult{
		VerifiedAt: time.Now(),
	}

	sb, err := Decode(path)
	if err != nil {
		result.Errors = append(result.Errors, err.Error())
		return result, nil
	}

	result.ManifestValid = true

	if opts.PublicKey != nil {
		if sb.Signature == [64]byte{} {
			result.SignatureValid = false
			result.Errors = append(result.Errors, "missing signature")
		} else {
			if err := sb.Verify(opts.PublicKey); err != nil {
				result.SignatureValid = false
				result.Errors = append(result.Errors, fmt.Sprintf("signature verification failed: %v", err))
			} else {
				result.SignatureValid = true
			}
		}
	}

	sm, err := GetManifest(sb)
	if err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("failed to extract manifest: %v", err))
	} else {
		result.ManifestValid = true

		result.PublisherID = sm.GetPublisherID()

		if sm.Identity != nil && sm.Identity.Publisher != nil {
			result.CertificateValid = sm.Identity.Publisher.Certificate != ""
		}

		result.PermissionsOK = true
		result.DependenciesOK = true

		if opts.Required != nil && result.PublisherID != "" {
			valid, err := opts.Required(result.PublisherID)
			if err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("publisher validation error: %v", err))
			}
			result.CertificateValid = valid
		}

		if opts.Policy != nil {
			violations := opts.Policy.Evaluate(sm)
			if len(violations) > 0 {
				result.PolicyViolations = violations
				result.Valid = false
				return result, nil
			}
		}
	}

	result.Valid = len(result.Errors) == 0

	return result, nil
}

func ReadAll(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	return data, nil
}
