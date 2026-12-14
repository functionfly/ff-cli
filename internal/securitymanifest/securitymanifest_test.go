package securitymanifest

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestParseYAML(t *testing.T) {
	yamlData := `
version: "1.0"
identity:
  publisher:
    id: org://acme-ai
    certificate: fpic_7a92f81c
  signing:
    algorithm: ed25519
    fingerprint: "8A:D3:22:91:7F:44"
    key_id: key_2026_primary
security_contact:
  email: security@acme.ai
  response_sla:
    critical: 24h
    high: 72h
    medium: 7d
  disclosure:
    policy: responsible
artifact:
  type:
    - agent
    - function
  integrity:
    algorithm: sha256
    hash:
      value: "8d7f92ab93f7e2c8a9b3d4c5e6f7a8b9"
permissions:
  network:
    outbound: restricted
  filesystem:
    read:
      - workspace
    write:
      - temp
  secrets:
    access: none
dependencies:
  verified_only: true
  required_signatures: true
runtime:
  sandbox:
    wasm: true
  isolation:
    level: high
monitoring:
  telemetry:
    enabled: true
  audit_logs:
    enabled: true
compliance:
  certifications:
    - SOC2
    - ISO27001
  data_regions:
    - US
    - EU
`

	m, err := ParseYAML([]byte(yamlData))
	if err != nil {
		t.Fatalf("ParseYAML failed: %v", err)
	}

	if m.Version != "1.0" {
		t.Errorf("expected version 1.0, got %s", m.Version)
	}
	if m.Identity == nil || m.Identity.Publisher == nil {
		t.Fatal("expected identity with publisher")
	}
	if m.Identity.Publisher.ID != "org://acme-ai" {
		t.Errorf("expected publisher id org://acme-ai, got %s", m.Identity.Publisher.ID)
	}
	if m.Identity.Signing.Algorithm != AlgorithmEd25519 {
		t.Errorf("expected algorithm ed25519, got %s", m.Identity.Signing.Algorithm)
	}
	if m.SecurityContact == nil || m.SecurityContact.Email != "security@acme.ai" {
		t.Errorf("expected security contact email")
	}
	if m.Artifact == nil || len(m.Artifact.Type) != 2 {
		t.Errorf("expected 2 artifact types")
	}
	if m.Permissions == nil || m.Permissions.Network == nil {
		t.Fatal("expected network permissions")
	}
	if m.Permissions.Network.Outbound != NetworkAccessRestricted {
		t.Errorf("expected restricted outbound, got %s", m.Permissions.Network.Outbound)
	}
	if m.Runtime == nil || m.Runtime.Isolation == nil {
		t.Fatal("expected runtime isolation")
	}
	if m.Runtime.Isolation.Level != IsolationLevelHigh {
		t.Errorf("expected high isolation, got %s", m.Runtime.Isolation.Level)
	}
	if m.Compliance == nil || len(m.Compliance.Certifications) != 2 {
		t.Errorf("expected 2 certifications")
	}
}

func TestParseJSON(t *testing.T) {
	jsonData := `{
  "version": "1.0",
  "identity": {
    "publisher": {
      "id": "org://example",
      "certificate": "cert123"
    }
  },
  "artifact": {
    "type": ["function"]
  }
}`

	m, err := ParseJSON([]byte(jsonData))
	if err != nil {
		t.Fatalf("ParseJSON failed: %v", err)
	}

	if m.Version != "1.0" {
		t.Errorf("expected version 1.0, got %s", m.Version)
	}
	if m.Identity == nil || m.Identity.Publisher.ID != "org://example" {
		t.Errorf("expected publisher id org://example")
	}
}

func TestManifestValidation(t *testing.T) {
	m := &SecurityManifest{}
	err := ValidateManifest(m)
	if err == nil {
		t.Error("expected validation error for empty manifest")
	}

	m = &SecurityManifest{
		Version: "1.0",
	}
	err = ValidateManifest(m)
	if err != nil {
		t.Errorf("unexpected validation error: %v", err)
	}
}

func TestManifestToBinary(t *testing.T) {
	sm := &SecurityManifest{
		Version: "1.0",
		Identity: &Identity{
			Publisher: &Publisher{
				ID:          "org://test",
				Certificate: "cert123",
			},
			Signing: &Signing{
				Algorithm: AlgorithmEd25519,
				KeyID:     "key1",
			},
		},
		Artifact: &Artifact{
			Type: []ArtifactType{ArtifactTypeFunction},
			Integrity: &Integrity{
				Algorithm: IntegrityAlgoSHA256,
				Hash: &HashInfo{
					Value: "abc123",
				},
			},
		},
		Permissions: &Permissions{
			Network: &NetworkPermissions{
				Outbound: NetworkAccessRestricted,
			},
		},
		Runtime: &Runtime{
			Isolation: &IsolationConfig{
				Level: IsolationLevelHigh,
			},
		},
		Monitoring: &Monitoring{
			Telemetry: &TelemetryConfig{Enabled: true},
			AuditLogs: &AuditLogConfig{Enabled: true},
		},
	}

	sb, err := ManifestToBinary(sm)
	if err != nil {
		t.Fatalf("ManifestToBinary failed: %v", err)
	}

	if sb.Magic != [4]byte{'F', 'F', 'B', 'N'} {
		t.Errorf("expected magic FFBN, got %v", sb.Magic)
	}
	if sb.SchemaVersion != SchemaVersionFFBIN {
		t.Errorf("expected schema version %d, got %d", SchemaVersionFFBIN, sb.SchemaVersion)
	}
	if sb.Header.PublisherID != "org://test" {
		t.Errorf("expected publisher org://test, got %s", sb.Header.PublisherID)
	}
	if sb.Header.RiskLevel != RiskLevelLow {
		t.Errorf("expected risk level low (due to high isolation), got %s", sb.Header.RiskLevel)
	}
}

func TestEncodeDecode(t *testing.T) {
	sm := &SecurityManifest{
		Version: "1.0",
		Identity: &Identity{
			Publisher: &Publisher{
				ID:          "org://test",
				Certificate: "cert123",
			},
		},
	}

	sb, err := ManifestToBinary(sm)
	if err != nil {
		t.Fatalf("ManifestToBinary failed: %v", err)
	}

	data, err := Encode(sb)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}

	if len(data) < 12 {
		t.Fatalf("encoded data too short: %d", len(data))
	}

	if string(data[0:4]) != MagicFFBIN {
		t.Errorf("expected magic %s, got %s", MagicFFBIN, string(data[0:4]))
	}

	decoded, err := DecodeBytes(data)
	if err != nil {
		t.Fatalf("DecodeBytes failed: %v", err)
	}

	if decoded.Header.PublisherID != "org://test" {
		t.Errorf("expected publisher org://test, got %s", decoded.Header.PublisherID)
	}
}

func TestSigning(t *testing.T) {
	priv, pub, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey failed: %v", err)
	}

	sm := &SecurityManifest{
		Version: "1.0",
		Identity: &Identity{
			Publisher: &Publisher{
				ID:          "org://test",
				Certificate: "cert123",
			},
			Signing: &Signing{
				Algorithm: AlgorithmEd25519,
			},
		},
	}

	sb, err := ManifestToBinary(sm)
	if err != nil {
		t.Fatalf("ManifestToBinary failed: %v", err)
	}

	err = SignBinary(sb, priv)
	if err != nil {
		t.Fatalf("SignBinary failed: %v", err)
	}

	if sb.Signature == [64]byte{} {
		t.Error("signature should not be empty")
	}

	err = sb.Verify(pub)
	if err != nil {
		t.Errorf("Verify failed: %v", err)
	}
}

func TestVerifyFailsWithWrongKey(t *testing.T) {
	priv1, _, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey failed: %v", err)
	}
	_, pub2, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey failed: %v", err)
	}

	sm := &SecurityManifest{
		Version: "1.0",
		Identity: &Identity{
			Publisher: &Publisher{
				ID: "org://test",
			},
		},
	}

	sb, err := ManifestToBinary(sm)
	if err != nil {
		t.Fatalf("ManifestToBinary failed: %v", err)
	}

	err = SignBinary(sb, priv1)
	if err != nil {
		t.Fatalf("SignBinary failed: %v", err)
	}

	err = sb.Verify(pub2)
	if err == nil {
		t.Error("expected verification to fail with wrong key")
	}
}

func TestPolicyEvaluation(t *testing.T) {
	policy := &SecurityPolicy{
		Version: "1.0",
		Rules: []PolicyRule{
			{
				Kind: RuleKindDeny,
				Deny: &DenyRule{
					UnsignedPackages: true,
				},
			},
			{
				Kind: RuleKindRequire,
				Require: &RequireRule{
					PublisherVerified: true,
				},
			},
		},
	}

	smUnsigned := &SecurityManifest{
		Version: "1.0",
	}

	violations := policy.Evaluate(smUnsigned)
	if len(violations) != 2 {
		t.Errorf("expected 2 violations, got %d", len(violations))
	}

	smSigned := &SecurityManifest{
		Version: "1.0",
		Identity: &Identity{
			Publisher: &Publisher{
				ID:          "org://test",
				Certificate: "cert123",
			},
		},
	}

	violations = policy.Evaluate(smSigned)
	if len(violations) != 0 {
		t.Errorf("expected 0 violations for signed manifest, got %d", len(violations))
	}
}

func TestRiskLevelCalculation(t *testing.T) {
	sm := &SecurityManifest{
		Version: "1.0",
	}

	risk := sm.GetRiskLevel()
	if risk != RiskLevelMedium {
		t.Errorf("expected default risk medium, got %s", risk)
	}

	sm.Permissions = &Permissions{
		Network: &NetworkPermissions{
			Outbound: NetworkAccessFull,
		},
	}
	risk = sm.GetRiskLevel()
	if risk != RiskLevelHigh {
		t.Errorf("expected high risk with network access, got %s", risk)
	}

	sm.Permissions.Secrets = &SecretsPermissions{
		Access: SecretsAccessFull,
	}
	risk = sm.GetRiskLevel()
	if risk != RiskLevelCritical {
		t.Errorf("expected critical risk with secrets access, got %s", risk)
	}

	sm.Runtime = &Runtime{
		Isolation: &IsolationConfig{
			Level: IsolationLevelHigh,
		},
	}
	risk = sm.GetRiskLevel()
	if risk != RiskLevelLow {
		t.Errorf("expected low risk with high isolation, got %s", risk)
	}
}

func TestBuilder(t *testing.T) {
	builder := NewManifestBuilder().
		WithVersion("1.0").
		WithPublisher("org://test", "cert123").
		WithSigning("key1", AlgorithmEd25519).
		WithSecurityContact("security@test.ai").
		WithArtifactTypes(ArtifactTypeFunction, ArtifactTypeAgent).
		WithIntegrity(IntegrityAlgoSHA256, "hash123").
		WithNetworkPermissions(NetworkAccessRestricted, NetworkAccessNone).
		WithFilesystemPermissions([]FilesystemAccess{FilesystemAccessWorkspace}, []FilesystemAccess{FilesystemAccessTemp}).
		WithSecretsAccess(SecretsAccessNone).
		WithSandbox(SandboxTypeWasm, true).
		WithIsolation(IsolationLevelHigh).
		WithMonitoring(true, true).
		WithCompliance([]ComplianceCertification{CertSOC2}, []DataRegion{RegionUS, RegionEU})

	sm := builder.Build()

	if sm.Version != "1.0" {
		t.Errorf("expected version 1.0, got %s", sm.Version)
	}
	if sm.Identity.Publisher.ID != "org://test" {
		t.Errorf("expected publisher org://test, got %s", sm.Identity.Publisher.ID)
	}
	if len(sm.Artifact.Type) != 2 {
		t.Errorf("expected 2 artifact types, got %d", len(sm.Artifact.Type))
	}
	if sm.Permissions.Network.Outbound != NetworkAccessRestricted {
		t.Errorf("expected restricted network, got %s", sm.Permissions.Network.Outbound)
	}
	if sm.Runtime.Isolation.Level != IsolationLevelHigh {
		t.Errorf("expected high isolation, got %s", sm.Runtime.Isolation.Level)
	}
}

func TestInspect(t *testing.T) {
	sm := &SecurityManifest{
		Version: "1.0",
		Identity: &Identity{
			Publisher: &Publisher{
				ID:          "org://test",
				Certificate: "cert123",
			},
			Signing: &Signing{
				Algorithm: AlgorithmEd25519,
				KeyID:     "key1",
			},
		},
		Artifact: &Artifact{
			Type: []ArtifactType{ArtifactTypeFunction},
			Integrity: &Integrity{
				Algorithm: IntegrityAlgoSHA256,
				Hash:      &HashInfo{Value: "hash123"},
			},
		},
		Permissions: &Permissions{
			Network: &NetworkPermissions{
				Outbound: NetworkAccessRestricted,
			},
			Secrets: &SecretsPermissions{
				Access: SecretsAccessNone,
			},
		},
		Runtime: &Runtime{
			Isolation: &IsolationConfig{
				Level: IsolationLevelHigh,
			},
			Sandbox: &SandboxConfig{
				Type: SandboxTypeWasm,
			},
		},
	}

	sb, err := ManifestToBinary(sm)
	if err != nil {
		t.Fatalf("ManifestToBinary failed: %v", err)
	}

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.ffbin")

	data, err := Encode(sb)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	if err := os.WriteFile(tmpFile, data, 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	result, err := Inspect(tmpFile)
	if err != nil {
		t.Fatalf("Inspect failed: %v", err)
	}

	if result.PublisherID != "org://test" {
		t.Errorf("expected publisher org://test, got %s", result.PublisherID)
	}
	if result.RiskLevel != RiskLevelLow {
		t.Errorf("expected low risk, got %s", result.RiskLevel)
	}
}

func TestPolicyDenyNetwork(t *testing.T) {
	policy := &SecurityPolicy{
		Version: "1.0",
		Rules: []PolicyRule{
			{
				Kind: RuleKindDeny,
				Deny: &DenyRule{
					NetworkAccess: true,
				},
			},
		},
	}

	smWithNetwork := &SecurityManifest{
		Version: "1.0",
		Permissions: &Permissions{
			Network: &NetworkPermissions{
				Outbound: NetworkAccessFull,
			},
		},
	}

	violations := policy.Evaluate(smWithNetwork)
	if len(violations) != 1 {
		t.Errorf("expected 1 violation for network access, got %d", len(violations))
	}

	smNoNetwork := &SecurityManifest{
		Version: "1.0",
	}

	violations = policy.Evaluate(smNoNetwork)
	if len(violations) != 0 {
		t.Errorf("expected 0 violations for no network, got %d", len(violations))
	}
}

func TestPolicyRequireIsolation(t *testing.T) {
	policy := &SecurityPolicy{
		Version: "1.0",
		Rules: []PolicyRule{
			{
				Kind: RuleKindRequire,
				Require: &RequireRule{
					MinIsolationLevel: "high",
				},
			},
		},
	}

	smLowIsolation := &SecurityManifest{
		Version: "1.0",
		Runtime: &Runtime{
			Isolation: &IsolationConfig{
				Level: IsolationLevelLow,
			},
		},
	}

	violations := policy.Evaluate(smLowIsolation)
	if len(violations) != 1 {
		t.Errorf("expected 1 violation for low isolation, got %d", len(violations))
	}

	smHighIsolation := &SecurityManifest{
		Version: "1.0",
		Runtime: &Runtime{
			Isolation: &IsolationConfig{
				Level: IsolationLevelHigh,
			},
		},
	}

	violations = policy.Evaluate(smHighIsolation)
	if len(violations) != 0 {
		t.Errorf("expected 0 violations for high isolation, got %d", len(violations))
	}
}

func TestComputeHash(t *testing.T) {
	sm := &SecurityManifest{
		Version: "1.0",
		Identity: &Identity{
			Publisher: &Publisher{
				ID: "org://test",
			},
		},
	}

	hash1, err := ComputeManifestHash(sm)
	if err != nil {
		t.Fatalf("ComputeManifestHash failed: %v", err)
	}

	hash2, err := ComputeManifestHash(sm)
	if err != nil {
		t.Fatalf("ComputeManifestHash failed: %v", err)
	}

	if hash1 != hash2 {
		t.Error("same manifest should produce same hash")
	}

	sm.Version = "2.0"
	hash3, err := ComputeManifestHash(sm)
	if err != nil {
		t.Fatalf("ComputeManifestHash failed: %v", err)
	}

	if hash1 == hash3 {
		t.Error("different manifest should produce different hash")
	}
}

func TestBuildFromYAML(t *testing.T) {
	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "security.ffsec")

	yamlData := `
version: "1.0"
identity:
  publisher:
    id: org://test
    certificate: cert123
artifact:
  type:
    - function
`

	if err := os.WriteFile(yamlPath, []byte(yamlData), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	priv, _, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey failed: %v", err)
	}

	tmpKeyFile := filepath.Join(tmpDir, "key.pem")
	if err := SavePrivateKeyToPEM(tmpKeyFile, priv); err != nil {
		t.Fatalf("SavePrivateKeyToPEM failed: %v", err)
	}

	cfg := &BuildConfig{
		SourcePath:     yamlPath,
		OutputPath:     filepath.Join(tmpDir, "security.ffbin"),
		SigningKeyPath: tmpKeyFile,
	}

	result, err := BuildFromYAML(yamlPath, cfg)
	if err != nil {
		t.Fatalf("BuildFromYAML failed: %v", err)
	}

	if result.BinaryPath == "" {
		t.Error("expected binary path in result")
	}

	data, err := os.ReadFile(result.BinaryPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}

	if len(data) < 12 {
		t.Fatalf("binary file too small: %d", len(data))
	}

	if string(data[0:4]) != MagicFFBIN {
		t.Errorf("expected magic %s", MagicFFBIN)
	}
}

func TestSaveAndLoadKeys(t *testing.T) {
	priv, pub, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey failed: %v", err)
	}

	tmpDir := t.TempDir()
	privKeyPath := filepath.Join(tmpDir, "private.pem")
	pubKeyPath := filepath.Join(tmpDir, "public.pem")

	if err := SavePrivateKeyToPEM(privKeyPath, priv); err != nil {
		t.Fatalf("SavePrivateKeyToPEM failed: %v", err)
	}

	if err := SavePublicKeyToPEM(pubKeyPath, pub); err != nil {
		t.Fatalf("SavePublicKeyToPEM failed: %v", err)
	}

	loadedPriv, err := LoadPrivateKeyFromPEM(privKeyPath)
	if err != nil {
		t.Fatalf("LoadPrivateKeyFromPEM failed: %v", err)
	}

	loadedPub, err := LoadPublicKeyFromPEM(pubKeyPath)
	if err != nil {
		t.Fatalf("LoadPublicKeyFromPEM failed: %v", err)
	}

	testData := []byte("hello world")
	sig, err := Sign(testData, loadedPriv)
	if err != nil {
		t.Fatalf("Sign failed: %v", err)
	}

	err = VerifySignature(testData, sig, loadedPub)
	if err != nil {
		t.Errorf("VerifySignature failed: %v", err)
	}
}

func TestBinaryWithoutSig(t *testing.T) {
	sm := &SecurityManifest{
		Version: "1.0",
		Identity: &Identity{
			Publisher: &Publisher{ID: "org://test"},
		},
	}

	sb, err := ManifestToBinary(sm)
	if err != nil {
		t.Fatalf("ManifestToBinary failed: %v", err)
	}

	dataWithSig := sb.BinaryWithoutSig()

	if len(dataWithSig) < 12 {
		t.Fatalf("data too short: %d", len(dataWithSig))
	}

	manifestHash, err := ComputeManifestHash(sm)
	if err != nil {
		t.Fatalf("ComputeManifestHash failed: %v", err)
	}

	if sb.Header.MetadataSHA256 != manifestHash {
		t.Errorf("expected metadata hash %s, got %s", manifestHash, sb.Header.MetadataSHA256)
	}
}

func TestVerificationResult(t *testing.T) {
	sm := &SecurityManifest{
		Version: "1.0",
		Identity: &Identity{
			Publisher: &Publisher{
				ID:          "org://test",
				Certificate: "cert123",
			},
		},
	}

	sb, err := ManifestToBinary(sm)
	if err != nil {
		t.Fatalf("ManifestToBinary failed: %v", err)
	}

	manifest, err := GetManifest(sb)
	if err != nil {
		t.Fatalf("GetManifest failed: %v", err)
	}

	if manifest.GetPublisherID() != "org://test" {
		t.Errorf("expected publisher org://test, got %s", manifest.GetPublisherID())
	}
}

func TestSignManifestUpdatesIdentity(t *testing.T) {
	priv, _, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey failed: %v", err)
	}

	sm := &SecurityManifest{
		Version: "1.0",
		Identity: &Identity{
			Publisher: &Publisher{ID: "org://test"},
		},
	}

	err = SignManifest(sm, priv)
	if err != nil {
		t.Fatalf("SignManifest failed: %v", err)
	}

	if sm.Identity.Signing == nil {
		t.Fatal("expected signing info after SignManifest")
	}

	if sm.Identity.Signing.Fingerprint == "" {
		t.Error("expected fingerprint to be set")
	}

	if sm.Identity.Signing.Algorithm != AlgorithmEd25519 {
		t.Errorf("expected ed25519 algorithm, got %s", sm.Identity.Signing.Algorithm)
	}
}

func TestSignerVerifier(t *testing.T) {
	priv, pub, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey failed: %v", err)
	}

	signer := NewSigner(priv)
	verifier := NewVerifier(pub)

	testData := []byte("test message to sign")

	sig, err := signer.Sign(testData)
	if err != nil {
		t.Fatalf("Signer.Sign failed: %v", err)
	}

	err = verifier.Verify(testData, sig)
	if err != nil {
		t.Errorf("Verifier.Verify failed: %v", err)
	}

	wrongData := []byte("tampered message")
	err = verifier.Verify(wrongData, sig)
	if err == nil {
		t.Error("expected verification to fail for tampered data")
	}
}

func TestParsePolicyFromFile(t *testing.T) {
	tmpDir := t.TempDir()
	policyPath := filepath.Join(tmpDir, "policy.ffpolicy")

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

	if err := os.WriteFile(policyPath, []byte(policyYAML), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	policy, err := ParsePolicyFromFile(policyPath)
	if err != nil {
		t.Fatalf("ParsePolicyFromFile failed: %v", err)
	}

	if policy.Version != "1.0" {
		t.Errorf("expected version 1.0, got %s", policy.Version)
	}
	if len(policy.Rules) != 2 {
		t.Errorf("expected 2 rules, got %d", len(policy.Rules))
	}
}

func TestPolicyRequiresVulnerabilityScan(t *testing.T) {
	policy := &SecurityPolicy{
		Version: "1.0",
		Rules: []PolicyRule{
			{
				Kind: RuleKindRequire,
				Require: &RequireRule{
					VulnerabilityScan: true,
				},
			},
		},
	}

	if !policy.RequiresVulnerabilityScan() {
		t.Error("expected RequiresVulnerabilityScan to return true")
	}

	policy2 := &SecurityPolicy{
		Version: "1.0",
		Rules: []PolicyRule{
			{
				Kind: RuleKindRequire,
				Require: &RequireRule{
					AuditLogs: true,
				},
			},
		},
	}

	if policy2.RequiresVulnerabilityScan() {
		t.Error("expected RequiresVulnerabilityScan to return false")
	}
}

func TestPolicyDeniesNetworkAccess(t *testing.T) {
	policy := &SecurityPolicy{
		Version: "1.0",
		Rules: []PolicyRule{
			{
				Kind: RuleKindDeny,
				Deny: &DenyRule{
					NetworkAccess: true,
				},
			},
		},
	}

	if !policy.DeniesNetworkAccess() {
		t.Error("expected DeniesNetworkAccess to return true")
	}
}

func TestPolicyEvaluationOptions(t *testing.T) {
	opts := NewPolicyEvaluationOptions()
	if !opts.FailOnDeny {
		t.Error("expected FailOnDeny to be true by default")
	}
	if !opts.FailOnRequire {
		t.Error("expected FailOnRequire to be true by default")
	}

	opts.FailOnDeny = false
	opts.FailOnRequire = false

	policy := &SecurityPolicy{
		Version: "1.0",
		Rules: []PolicyRule{
			{
				Kind: RuleKindDeny,
				Deny: &DenyRule{
					UnsignedPackages: true,
				},
			},
		},
	}

	sm := &SecurityManifest{
		Version: "1.0",
	}

	result := policy.EvaluateManifest(sm, opts)
	if !result.Allowed {
		t.Error("expected result to be allowed when FailOnDeny is false")
	}
}

func TestHasNetworkAccess(t *testing.T) {
	sm := &SecurityManifest{
		Version: "1.0",
	}

	if sm.HasNetworkAccess() {
		t.Error("expected no network access without permissions")
	}

	sm.Permissions = &Permissions{
		Network: &NetworkPermissions{
			Outbound: NetworkAccessNone,
			Inbound:  NetworkAccessNone,
		},
	}

	if sm.HasNetworkAccess() {
		t.Error("expected no network access when both are none")
	}

	sm.Permissions.Network.Outbound = NetworkAccessRestricted
	if !sm.HasNetworkAccess() {
		t.Error("expected network access with restricted outbound")
	}
}

func TestHasFilesystemWriteAccess(t *testing.T) {
	sm := &SecurityManifest{
		Version: "1.0",
	}

	if sm.HasFilesystemWriteAccess() {
		t.Error("expected no filesystem write access without permissions")
	}

	sm.Permissions = &Permissions{
		Filesystem: &FilesystemPermissions{
			Write: []FilesystemAccess{FilesystemAccessTemp},
		},
	}

	if !sm.HasFilesystemWriteAccess() {
		t.Error("expected filesystem write access with temp write")
	}
}

func TestHasSecretsAccess(t *testing.T) {
	sm := &SecurityManifest{
		Version: "1.0",
	}

	if sm.HasSecretsAccess() {
		t.Error("expected no secrets access without permissions")
	}

	sm.Permissions = &Permissions{
		Secrets: &SecretsPermissions{
			Access: SecretsAccessRead,
		},
	}

	if !sm.HasSecretsAccess() {
		t.Error("expected secrets access with read access")
	}
}

func TestGetArtifactTypes(t *testing.T) {
	sm := &SecurityManifest{
		Version: "1.0",
	}

	types := sm.GetArtifactTypes()
	if types != nil {
		t.Error("expected nil artifact types")
	}

	sm.Artifact = &Artifact{
		Type: []ArtifactType{ArtifactTypeFunction, ArtifactTypeAgent},
	}

	types = sm.GetArtifactTypes()
	if len(types) != 2 {
		t.Errorf("expected 2 artifact types, got %d", len(types))
	}
}

func TestGetSigningAlgorithm(t *testing.T) {
	sm := &SecurityManifest{
		Version: "1.0",
	}

	algo := sm.GetSigningAlgorithm()
	if algo != AlgorithmEd25519 {
		t.Errorf("expected default ed25519, got %s", algo)
	}

	sm.Identity = &Identity{
		Signing: &Signing{
			Algorithm: AlgorithmHMACSHA256,
		},
	}

	algo = sm.GetSigningAlgorithm()
	if algo != AlgorithmHMACSHA256 {
		t.Errorf("expected hmac-sha256, got %s", algo)
	}
}

func TestFFBinMagic(t *testing.T) {
	if MagicFFBIN != "FFBN" {
		t.Errorf("expected magic FFBN, got %s", MagicFFBIN)
	}
	if len(MagicFFBIN) != 4 {
		t.Errorf("expected magic length 4, got %d", len(MagicFFBIN))
	}
}

func TestConstants(t *testing.T) {
	if SchemaVersionFFBIN != 1 {
		t.Errorf("expected schema version 1, got %d", SchemaVersionFFBIN)
	}
	if SecurityManifestKind != "security" {
		t.Errorf("expected kind security, got %s", SecurityManifestKind)
	}
	if FFSecExtension != ".ffsec" {
		t.Errorf("expected extension .ffsec, got %s", FFSecExtension)
	}
	if FFBinExtension != ".ffbin" {
		t.Errorf("expected extension .ffbin, got %s", FFBinExtension)
	}
	if FFPolicyExtension != ".ffpolicy" {
		t.Errorf("expected extension .ffpolicy, got %s", FFPolicyExtension)
	}
}

func TestArtifactTypes(t *testing.T) {
	if ArtifactTypeFunction != "function" {
		t.Errorf("expected function, got %s", ArtifactTypeFunction)
	}
	if ArtifactTypeAgent != "agent" {
		t.Errorf("expected agent, got %s", ArtifactTypeAgent)
	}
}

func TestNetworkAccess(t *testing.T) {
	if NetworkAccessNone != "none" {
		t.Errorf("expected none, got %s", NetworkAccessNone)
	}
	if NetworkAccessRestricted != "restricted" {
		t.Errorf("expected restricted, got %s", NetworkAccessRestricted)
	}
}

func TestIsolationLevel(t *testing.T) {
	if IsolationLevelHigh != "high" {
		t.Errorf("expected high, got %s", IsolationLevelHigh)
	}
	if IsolationLevelStrict != "strict" {
		t.Errorf("expected strict, got %s", IsolationLevelStrict)
	}
}

func TestRiskLevel(t *testing.T) {
	if RiskLevelCritical != "critical" {
		t.Errorf("expected critical, got %s", RiskLevelCritical)
	}
}

func TestLooksLikeJSON(t *testing.T) {
	jsonData := []byte(`{"key": "value"}`)
	if !looksLikeJSON(jsonData) {
		t.Error("expected JSON data to be detected as JSON")
	}

	yamlData := []byte(`key: value`)
	if looksLikeJSON(yamlData) {
		t.Error("expected YAML data to not be detected as JSON")
	}

	emptyData := []byte{}
	if looksLikeJSON(emptyData) {
		t.Error("expected empty data to not be detected as JSON")
	}
}

func TestBytesBuffer(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString("hello")
	buf.WriteString(" ")
	buf.WriteString("world")

	if buf.String() != "hello world" {
		t.Errorf("expected 'hello world', got '%s'", buf.String())
	}
}
