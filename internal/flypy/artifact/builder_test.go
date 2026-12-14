package artifact

import (
	"strings"
	"testing"

	"github.com/functionfly/ff-cli/internal/flypy/ir"
)

func sampleModule() *ir.Module {
	return &ir.Module{
		Name: "slugify",
		Functions: []*ir.Function{
			{
				Name: "handler",
				Parameters: []ir.Parameter{
					{Name: "text", Type: ir.IRType{Base: "string"}},
				},
				ReturnType:    ir.IRType{Base: "string"},
				Pure:          true,
				Deterministic: true,
			},
		},
	}
}

func TestBuildRejectsEmptyModule(t *testing.T) {
	for name, in := range map[string]BuildInput{
		"nil module":     {IRModule: nil},
		"zero functions": {IRModule: &ir.Module{Name: "x"}},
	} {
		if _, err := Build(in); err == nil || !strings.Contains(err.Error(), "no functions") {
			t.Errorf("%s: want 'no functions' error, got %v", name, err)
		}
	}
}

func TestBuildProducesManifestAndCapabilityMap(t *testing.T) {
	art, err := Build(BuildInput{
		IRModule:      sampleModule(),
		Name:          "slugify",
		Version:       "1.0.0",
		Deterministic: true,
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	if art.Manifest.Name != "slugify" || art.Manifest.Version != "1.0.0" {
		t.Errorf("manifest identity wrong: %+v", art.Manifest)
	}
	if art.Manifest.Runtime != "flypy-deterministic" {
		t.Errorf("runtime = %q", art.Manifest.Runtime)
	}
	if !art.Manifest.Deterministic || art.Manifest.SideEffects != "none" {
		t.Errorf("determinism flags wrong: %+v", art.Manifest)
	}
	schema, ok := art.Manifest.InputSchema["text"].(map[string]string)
	if !ok || schema["type"] != "string" {
		t.Errorf("input schema wrong: %v", art.Manifest.InputSchema)
	}
	if art.CapabilityMap.FunctionID == "" {
		t.Error("capability map missing function id")
	}
	if len(art.CapabilityMap.Requested) != 0 {
		t.Errorf("deterministic functions need no capabilities: %v", art.CapabilityMap.Requested)
	}
	if len(art.DeterminismHash) != 64 {
		t.Errorf("determinism hash should be sha256 hex (64 chars), got %q", art.DeterminismHash)
	}
}

func TestDeterminismHashIsStableAndSensitive(t *testing.T) {
	a, err := Build(BuildInput{IRModule: sampleModule(), Name: "n", Version: "1"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Build(BuildInput{IRModule: sampleModule(), Name: "n", Version: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if a.DeterminismHash != b.DeterminismHash {
		t.Error("identical IR must produce identical determinism hash")
	}

	mod := sampleModule()
	mod.Functions[0].Parameters[0].Name = "text2"
	c, err := Build(BuildInput{IRModule: mod, Name: "n", Version: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if c.DeterminismHash == a.DeterminismHash {
		t.Error("changed IR signature must change determinism hash")
	}
}

func TestSignAndVerifyRoundTrip(t *testing.T) {
	pub, priv, err := GenerateSigningKey()
	if err != nil {
		t.Fatalf("GenerateSigningKey: %v", err)
	}

	art, err := Build(BuildInput{IRModule: sampleModule(), Name: "n", Version: "1", SignKey: priv})
	if err != nil {
		t.Fatal(err)
	}
	if len(art.Signature) != 64 { // ed25519 signature size
		t.Fatalf("signature size = %d, want 64", len(art.Signature))
	}
	if err := VerifySignature(art, pub); err != nil {
		t.Fatalf("VerifySignature: %v", err)
	}

	// Tampered hash must fail.
	tampered := *art
	tampered.DeterminismHash = strings.Repeat("0", 64)
	if err := VerifySignature(&tampered, pub); err == nil {
		t.Error("tampered artifact must fail verification")
	}

	// Wrong key must fail.
	_, otherPub, _ := GenerateSigningKey()
	if err := VerifySignature(art, otherPub); err == nil {
		t.Error("verification with foreign key must fail")
	}
}

func TestBuildWithoutSignKeyLeavesNoSignature(t *testing.T) {
	art, err := Build(BuildInput{IRModule: sampleModule(), Name: "n", Version: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(art.Signature) != 0 {
		t.Errorf("unsigned build has signature %v", art.Signature)
	}
	if err := VerifySignature(art, make([]byte, 32)); err == nil {
		t.Error("verifying unsigned artifact must error with 'no signature present'")
	}
}

func TestSignWithBadKeySizeErrors(t *testing.T) {
	_, err := Build(BuildInput{IRModule: sampleModule(), Name: "n", Version: "1", SignKey: []byte("short")})
	if err == nil || !strings.Contains(err.Error(), "sign") {
		t.Fatalf("bad key size should produce sign error, got %v", err)
	}
}

func TestVerifyBadPublicKeySize(t *testing.T) {
	pub, priv, _ := GenerateSigningKey()
	art, _ := Build(BuildInput{IRModule: sampleModule(), Name: "n", Version: "1", SignKey: priv})
	if err := VerifySignature(art, []byte("tiny")); err == nil || !strings.Contains(err.Error(), "public key size") {
		t.Fatalf("want public-key-size error, got %v", err)
	}
	_ = pub
}

func TestFunctionIDIsStableHex(t *testing.T) {
	id1 := generateFunctionID("slugify")
	id2 := generateFunctionID("slugify")
	if id1 != id2 || len(id1) != 16 {
		t.Errorf("function id unstable or wrong length: %q vs %q", id1, id2)
	}
	if generateFunctionID("other") == id1 {
		t.Error("different names must produce different ids")
	}
}

func TestManifestToJSONShape(t *testing.T) {
	art, err := Build(BuildInput{IRModule: sampleModule(), Name: "n", Version: "1.2.3", Deterministic: true})
	if err != nil {
		t.Fatal(err)
	}
	data, err := art.Manifest.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"name": "n"`, `"version": "1.2.3"`, `"deterministic": true`, `"side_effects": "none"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("json missing %s:\n%s", want, data)
		}
	}
}
