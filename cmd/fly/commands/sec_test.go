package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/functionfly/ff-cli/internal/securitymanifest"
)

func TestSecGenerateKey(t *testing.T) {
	tmpDir := t.TempDir()
	keyPath := filepath.Join(tmpDir, "test-key")

	cmd := NewSecGenerateKeyCmd()
	cmd.SetArgs([]string{"--output", keyPath})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("generate-key failed: %v", err)
	}

	privKeyPath := keyPath + ".pem"
	pubKeyPath := keyPath + ".pub"

	if _, err := os.Stat(privKeyPath); os.IsNotExist(err) {
		t.Errorf("private key not created: %s", privKeyPath)
	}

	if _, err := os.Stat(pubKeyPath); os.IsNotExist(err) {
		t.Errorf("public key not created: %s", pubKeyPath)
	}

	// Verify keys are valid
	privKey, err := securitymanifest.LoadPrivateKeyFromPEM(privKeyPath)
	if err != nil {
		t.Errorf("failed to load private key: %v", err)
	}

	pubKey, err := securitymanifest.LoadPublicKeyFromPEM(pubKeyPath)
	if err != nil {
		t.Errorf("failed to load public key: %v", err)
	}

	if len(privKey) != 64 {
		t.Errorf("expected private key size 64, got %d", len(privKey))
	}

	if len(pubKey) != 32 {
		t.Errorf("expected public key size 32, got %d", len(pubKey))
	}
}

func TestSecBuild(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a minimal manifest
	manifestYAML := `
version: "1.0"
identity:
  publisher:
    id: "org://test"
    certificate: "cert123"
artifact:
  type:
    - function
permissions:
  network:
    outbound: none
  filesystem:
    read:
      - workspace
    write: []
  secrets:
    access: none
runtime:
  isolation:
    level: high
`

	manifestPath := filepath.Join(tmpDir, "test.ffsec")
	if err := os.WriteFile(manifestPath, []byte(manifestYAML), 0644); err != nil {
		t.Fatalf("failed to write manifest: %v", err)
	}

	// Generate a key for signing
	privKey, _, err := securitymanifest.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	keyPath := filepath.Join(tmpDir, "signing-key.pem")
	if err := securitymanifest.SavePrivateKeyToPEM(keyPath, privKey); err != nil {
		t.Fatalf("failed to save key: %v", err)
	}

	outputPath := filepath.Join(tmpDir, "test.ffbin")

	cmd := NewSecBuildCmd()
	cmd.SetArgs([]string{"--output", outputPath, "--key", keyPath, manifestPath})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("build failed: %v", err)
	}

	if _, err := os.Stat(outputPath); os.IsNotExist(err) {
		t.Errorf("output binary not created: %s", outputPath)
	}

	// Verify the binary can be decoded
	binary, err := securitymanifest.Decode(outputPath)
	if err != nil {
		t.Errorf("failed to decode binary: %v", err)
	}

	if binary.Signature == [64]byte{} {
		t.Errorf("binary should be signed")
	}
}

func TestSecInspect(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a manifest and binary
	manifest := &securitymanifest.SecurityManifest{
		Version: "1.0",
		Identity: &securitymanifest.Identity{
			Publisher: &securitymanifest.Publisher{
				ID:          "org://test",
				Certificate: "cert123",
			},
			Signing: &securitymanifest.Signing{
				Algorithm: securitymanifest.AlgorithmEd25519,
				KeyID:     "key1",
			},
		},
		Artifact: &securitymanifest.Artifact{
			Type: []securitymanifest.ArtifactType{securitymanifest.ArtifactTypeFunction},
		},
		Permissions: &securitymanifest.Permissions{
			Network: &securitymanifest.NetworkPermissions{
				Outbound: securitymanifest.NetworkAccessNone,
				Inbound:  securitymanifest.NetworkAccessNone,
			},
			Secrets: &securitymanifest.SecretsPermissions{
				Access: securitymanifest.SecretsAccessNone,
			},
		},
		Runtime: &securitymanifest.Runtime{
			Isolation: &securitymanifest.IsolationConfig{
				Level: securitymanifest.IsolationLevelHigh,
			},
		},
	}

	binary, err := securitymanifest.ManifestToBinary(manifest)
	if err != nil {
		t.Fatalf("failed to create binary: %v", err)
	}

	binPath := filepath.Join(tmpDir, "test.ffbin")
	if err := securitymanifest.WriteBinary(binPath, binary); err != nil {
		t.Fatalf("failed to write binary: %v", err)
	}

	cmd := NewSecInspectCmd()
	cmd.SetArgs([]string{binPath})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("inspect failed: %v", err)
	}
}

func TestSecPolicyValidate(t *testing.T) {
	tmpDir := t.TempDir()

	policyYAML := `
version: "1.0"
name: "Test Policy"
rules:
  - kind: deny
    deny:
      unsigned_packages: true
  - kind: require
    require:
      publisher_verified: true
`

	policyPath := filepath.Join(tmpDir, "test.ffpolicy")
	if err := os.WriteFile(policyPath, []byte(policyYAML), 0644); err != nil {
		t.Fatalf("failed to write policy: %v", err)
	}

	cmd := NewSecPolicyValidateCmd()
	cmd.SetArgs([]string{policyPath})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("policy validate failed: %v", err)
	}
}

func TestSecPolicyEvaluate(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a signed binary
	privKey, _, err := securitymanifest.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	manifest := &securitymanifest.SecurityManifest{
		Version: "1.0",
		Identity: &securitymanifest.Identity{
			Publisher: &securitymanifest.Publisher{
				ID:          "org://verified",
				Certificate: "cert123",
			},
		},
		Permissions: &securitymanifest.Permissions{
			Network: &securitymanifest.NetworkPermissions{
				Outbound: securitymanifest.NetworkAccessNone,
				Inbound:  securitymanifest.NetworkAccessNone,
			},
		},
	}

	// Sign the manifest
	if err := securitymanifest.SignManifest(manifest, privKey); err != nil {
		t.Fatalf("failed to sign manifest: %v", err)
	}

	binary, err := securitymanifest.ManifestToBinary(manifest)
	if err != nil {
		t.Fatalf("failed to create binary: %v", err)
	}

	if err := securitymanifest.SignBinary(binary, privKey); err != nil {
		t.Fatalf("failed to sign binary: %v", err)
	}

	binPath := filepath.Join(tmpDir, "test.ffbin")
	if err := securitymanifest.WriteBinary(binPath, binary); err != nil {
		t.Fatalf("failed to write binary: %v", err)
	}

	// Create a permissive policy
	policyYAML := `
version: "1.0"
name: "Permissive Policy"
rules:
  - kind: require
    require:
      publisher_verified: true
`

	policyPath := filepath.Join(tmpDir, "test.ffpolicy")
	if err := os.WriteFile(policyPath, []byte(policyYAML), 0644); err != nil {
		t.Fatalf("failed to write policy: %v", err)
	}

	cmd := NewSecPolicyEvaluateCmd()
	cmd.SetArgs([]string{"--policy", policyPath, binPath})

	// Should pass with exit code 0
	if err := cmd.Execute(); err != nil {
		t.Fatalf("policy evaluate failed: %v", err)
	}
}

func TestSecSign(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a manifest
	manifestYAML := `
version: "1.0"
identity:
  publisher:
    id: "org://test"
artifact:
  type:
    - function
`

	manifestPath := filepath.Join(tmpDir, "test.ffsec")
	if err := os.WriteFile(manifestPath, []byte(manifestYAML), 0644); err != nil {
		t.Fatalf("failed to write manifest: %v", err)
	}

	// Generate a key for signing
	privKey, _, err := securitymanifest.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	keyPath := filepath.Join(tmpDir, "signing-key.pem")
	if err := securitymanifest.SavePrivateKeyToPEM(keyPath, privKey); err != nil {
		t.Fatalf("failed to save key: %v", err)
	}

	outputPath := filepath.Join(tmpDir, "signed.ffsec")

	cmd := NewSecSignCmd()
	cmd.SetArgs([]string{"--key", keyPath, "--output", outputPath, manifestPath})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("sign failed: %v", err)
	}

	// Verify the signed manifest
	signedManifest, err := securitymanifest.ParseFromFile(outputPath)
	if err != nil {
		t.Errorf("failed to parse signed manifest: %v", err)
	}

	if signedManifest.Identity == nil || signedManifest.Identity.Signing == nil {
		t.Errorf("manifest should have signing info after sign")
	}
}

func TestSecVerify(t *testing.T) {
	tmpDir := t.TempDir()

	// Create and sign a binary
	privKey, pubKey, err := securitymanifest.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	manifest := &securitymanifest.SecurityManifest{
		Version: "1.0",
		Identity: &securitymanifest.Identity{
			Publisher: &securitymanifest.Publisher{
				ID:          "org://test",
				Certificate: "cert123",
			},
		},
	}

	binary, err := securitymanifest.ManifestToBinary(manifest)
	if err != nil {
		t.Fatalf("failed to create binary: %v", err)
	}

	if err := securitymanifest.SignBinary(binary, privKey); err != nil {
		t.Fatalf("failed to sign binary: %v", err)
	}

	binPath := filepath.Join(tmpDir, "test.ffbin")
	if err := securitymanifest.WriteBinary(binPath, binary); err != nil {
		t.Fatalf("failed to write binary: %v", err)
	}

	// Save public key
	pubKeyPath := filepath.Join(tmpDir, "public.pem")
	if err := securitymanifest.SavePublicKeyToPEM(pubKeyPath, pubKey); err != nil {
		t.Fatalf("failed to save public key: %v", err)
	}

	cmd := NewSecVerifyCmd()
	cmd.SetArgs([]string{"--key", pubKeyPath, binPath})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("verify failed: %v", err)
	}
}
