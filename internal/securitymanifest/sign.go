package securitymanifest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"time"
)

var (
	ErrInvalidKeyType = errors.New("invalid key type")
	ErrKeyGeneration  = errors.New("failed to generate key")
	ErrSigningFailed  = errors.New("signing failed")
	ErrInvalidKeySize = errors.New("invalid key size for signing")
)

func GenerateKey() (ed25519.PrivateKey, ed25519.PublicKey, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrKeyGeneration, err)
	}
	return priv, pub, nil
}

func SignManifest(sm *SecurityManifest, privateKey []byte) error {
	if len(privateKey) != ed25519.PrivateKeySize {
		if len(privateKey) == ed25519.PrivateKeySize-32 {
			privateKey = ed25519.PrivateKey(privateKey)
		} else {
			return ErrInvalidKeySize
		}
	}

	priv := ed25519.PrivateKey(privateKey)

	dataToSign, err := canonicalizeManifestForSigning(sm)
	if err != nil {
		return fmt.Errorf("failed to canonicalize manifest: %w", err)
	}

	signature := ed25519.Sign(priv, dataToSign)

	if sm.Identity == nil {
		sm.Identity = &Identity{}
	}
	if sm.Identity.Signing == nil {
		sm.Identity.Signing = &Signing{}
	}

	fingerprint := sha256.Sum256(priv.Public().(ed25519.PublicKey))
	sm.Identity.Signing.Fingerprint = fmt.Sprintf("%X:%X", fingerprint[0:4], fingerprint[len(fingerprint)-4:])
	sm.Identity.Signing.Algorithm = AlgorithmEd25519
	sm.Identity.Signing.CreatedAt = time.Now().Format(time.RFC3339)

	if sm.Identity.Publisher != nil {
		sm.Identity.Publisher.VerifiedAt = sm.Identity.Signing.CreatedAt
	}

	_ = signature

	return nil
}

func SignBinary(sb *SecurityBinary, privateKey []byte) error {
	if len(privateKey) != ed25519.PrivateKeySize {
		if len(privateKey) == ed25519.PrivateKeySize-32 {
			privateKey = ed25519.PrivateKey(privateKey)
		} else {
			return ErrInvalidKeySize
		}
	}

	priv := ed25519.PrivateKey(privateKey)

	dataToSign := sb.BinaryWithoutSig()

	signature := ed25519.Sign(priv, dataToSign)
	copy(sb.Signature[:], signature)

	return nil
}

func Sign(data []byte, privateKey []byte) ([]byte, error) {
	if len(privateKey) != ed25519.PrivateKeySize {
		if len(privateKey) == ed25519.PrivateKeySize-32 {
			privateKey = ed25519.PrivateKey(privateKey)
		} else {
			return nil, ErrInvalidKeySize
		}
	}

	priv := ed25519.PrivateKey(privateKey)
	signature := ed25519.Sign(priv, data)

	return signature, nil
}

func VerifySignature(data []byte, signature []byte, publicKey ed25519.PublicKey) error {
	if len(signature) != ed25519.SignatureSize {
		return ErrInvalidSignature
	}

	if !ed25519.Verify(publicKey, data, signature) {
		return ErrSignatureVerification
	}

	return nil
}

func SignFile(path string, privateKey []byte) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read file: %w", err)
	}

	if len(data) >= 4 && string(data[:4]) == MagicFFBIN {
		sb, err := DecodeBytes(data)
		if err != nil {
			return fmt.Errorf("failed to decode binary: %w", err)
		}

		if err := SignBinary(sb, privateKey); err != nil {
			return fmt.Errorf("failed to sign binary: %w", err)
		}

		signedData, err := Encode(sb)
		if err != nil {
			return fmt.Errorf("failed to encode signed binary: %w", err)
		}

		return os.WriteFile(path, signedData, 0600)
	}

	signature, err := Sign(data, privateKey)
	if err != nil {
		return fmt.Errorf("failed to sign: %w", err)
	}

	signedPath := path + ".sig"
	return os.WriteFile(signedPath, signature, 0600)
}

func VerifyFileSignature(path string, signaturePath string, publicKey ed25519.PublicKey) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read file: %w", err)
	}

	sigData, err := os.ReadFile(signaturePath)
	if err != nil {
		return fmt.Errorf("failed to read signature: %w", err)
	}

	return VerifySignature(data, sigData, publicKey)
}

func LoadPrivateKeyFromPEM(path string) (ed25519.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read key file: %w", err)
	}

	priv, _, err := loadPrivateKeyFromPEM(data)
	return priv, err
}

func LoadPublicKeyFromPEM(path string) (ed25519.PublicKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read key file: %w", err)
	}

	return loadPublicKeyFromPEM(data)
}

func loadPrivateKeyFromPEM(data []byte) (ed25519.PrivateKey, ed25519.PublicKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		priv, err := parsePrivateKeyRaw(data)
		if err != nil {
			return nil, nil, err
		}
		return priv, priv.Public().(ed25519.PublicKey), nil
	}

	switch block.Type {
	case "PRIVATE KEY":
		priv, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			var pkcs1Err error
			priv, pkcs1Err = x509.ParsePKCS1PrivateKey(block.Bytes)
			if pkcs1Err != nil {
				return nil, nil, fmt.Errorf("failed to parse private key: %w", err)
			}
		}

		edPriv, ok := priv.(ed25519.PrivateKey)
		if !ok {
			return nil, nil, ErrInvalidKeyType
		}

		return edPriv, edPriv.Public().(ed25519.PublicKey), nil

	case "ED25519 PRIVATE KEY":
		priv, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to parse ED25519 private key: %w", err)
		}

		edPriv, ok := priv.(ed25519.PrivateKey)
		if !ok {
			return nil, nil, ErrInvalidKeyType
		}

		return edPriv, edPriv.Public().(ed25519.PublicKey), nil

	default:
		return nil, nil, fmt.Errorf("%w: unsupported PEM type %s", ErrInvalidKeyType, block.Type)
	}
}

func parsePrivateKeyRaw(data []byte) (ed25519.PrivateKey, error) {
	if len(data) == ed25519.PrivateKeySize {
		return ed25519.PrivateKey(data), nil
	}

	if len(data) == ed25519.PrivateKeySize+ed25519.PublicKeySize {
		return ed25519.PrivateKey(data[:ed25519.PrivateKeySize]), nil
	}

	return nil, ErrInvalidKeySize
}

func loadPublicKeyFromPEM(data []byte) (ed25519.PublicKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("failed to decode PEM block")
	}

	switch block.Type {
	case "PUBLIC KEY":
		pub, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("failed to parse public key: %w", err)
		}

		edPub, ok := pub.(ed25519.PublicKey)
		if !ok {
			return nil, ErrInvalidKeyType
		}

		return edPub, nil

	default:
		return nil, fmt.Errorf("%w: unsupported PEM type %s", ErrInvalidKeyType, block.Type)
	}
}

func SavePrivateKeyToPEM(path string, priv ed25519.PrivateKey) error {
	data, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return fmt.Errorf("failed to marshal private key: %w", err)
	}

	block := &pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: data,
	}

	return os.WriteFile(path, pem.EncodeToMemory(block), 0600)
}

func SavePublicKeyToPEM(path string, pub ed25519.PublicKey) error {
	data, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return fmt.Errorf("failed to marshal public key: %w", err)
	}

	block := &pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: data,
	}

	return os.WriteFile(path, pem.EncodeToMemory(block), 0600)
}

func canonicalizeManifestForSigning(sm *SecurityManifest) ([]byte, error) {
	canonical := map[string]interface{}{
		"version": sm.Version,
		"kind":    sm.GetKind(),
	}

	if sm.Identity != nil {
		if sm.Identity.Publisher != nil {
			canonical["identity"] = map[string]interface{}{
				"publisher": sm.Identity.Publisher.ID,
			}
		}
	}

	if sm.Artifact != nil && len(sm.Artifact.Type) > 0 {
		canonical["artifact"] = map[string]interface{}{
			"type": sm.Artifact.Type,
		}
	}

	if sm.Permissions != nil {
		permMap := make(map[string]interface{})

		if sm.Permissions.Network != nil {
			permMap["network"] = map[string]interface{}{
				"outbound": sm.Permissions.Network.Outbound,
			}
		}

		if sm.Permissions.Secrets != nil {
			permMap["secrets"] = map[string]interface{}{
				"access": sm.Permissions.Secrets.Access,
			}
		}

		if len(permMap) > 0 {
			canonical["permissions"] = permMap
		}
	}

	if sm.Runtime != nil && sm.Runtime.Isolation != nil {
		canonical["runtime"] = map[string]interface{}{
			"isolation": map[string]interface{}{
				"level": sm.Runtime.Isolation.Level,
			},
		}
	}

	if sm.Compliance != nil {
		canonical["compliance"] = map[string]interface{}{
			"certifications": sm.Compliance.Certifications,
		}
	}

	var buf bytes.Buffer
	buf.WriteString("FFSEC1:")
	buf.WriteString(sm.Version)
	buf.WriteString(":")

	canonicalJSON := canonicalJSONBytes(canonical)
	buf.Write(canonicalJSON)

	h := sha256.Sum256(buf.Bytes())
	return h[:], nil
}

func canonicalJSONBytes(v map[string]interface{}) []byte {
	var buf bytes.Buffer

	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}

	for i, k := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		fmt.Fprintf(&buf, `"%s":`, k)

		switch val := v[k].(type) {
		case string:
			fmt.Fprintf(&buf, `"%s"`, val)
		case []string:
			buf.WriteString("[")
			for j, s := range val {
				if j > 0 {
					buf.WriteString(",")
				}
				fmt.Fprintf(&buf, `"%s"`, s)
			}
			buf.WriteString("]")
		case map[string]interface{}:
			buf.WriteString("{")
			subkeys := make([]string, 0, len(val))
			for subk := range val {
				subkeys = append(subkeys, subk)
			}
			for j, subk := range subkeys {
				if j > 0 {
					buf.WriteString(",")
				}
				fmt.Fprintf(&buf, `"%s":`, subk)
				switch subval := val[subk].(type) {
				case string:
					fmt.Fprintf(&buf, `"%s"`, subval)
				default:
					buf.WriteString("null")
				}
			}
			buf.WriteString("}")
		default:
			buf.WriteString("null")
		}
	}

	return buf.Bytes()
}

type Signer struct {
	privateKey ed25519.PrivateKey
	algorithm  SigningAlgorithm
}

func NewSigner(privateKey ed25519.PrivateKey) *Signer {
	return &Signer{
		privateKey: privateKey,
		algorithm:  AlgorithmEd25519,
	}
}

func (s *Signer) Sign(data []byte) ([]byte, error) {
	switch s.algorithm {
	case AlgorithmEd25519:
		sig, err := Sign(data, s.privateKey)
		if err != nil {
			return nil, err
		}
		return sig, nil
	default:
		return nil, fmt.Errorf("unsupported signing algorithm: %s", s.algorithm)
	}
}

type Verifier struct {
	publicKey ed25519.PublicKey
}

func NewVerifier(publicKey ed25519.PublicKey) *Verifier {
	return &Verifier{
		publicKey: publicKey,
	}
}

func (v *Verifier) Verify(data, signature []byte) error {
	return VerifySignature(data, signature, v.publicKey)
}
