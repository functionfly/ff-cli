package commands

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

// The orchestrator verifies a `.fci` artifact's signature with
// capability.VerifyFCIArtifactSignature, which computes the HMAC over
// capability.CanonicalizeFCIJSON(art.ManifestJSON) — the manifest
// re-marshalled with sorted keys and no insignificant whitespace.
//
// `ff fci sign` used to sign the artifact's RAW header bytes, which are the
// struct-ordered JSON `ff fci build` wrote. Those are a different byte
// stream, so every signature was rejected with "HMAC mismatch — manifest may
// have been tampered with" and the artifact upload path could never
// publish anything.
//
// This test pins the byte stream that is signed.
func TestSignManifestHMAC_SignsTheCanonicalBytes(t *testing.T) {
	// The bytes `ff fci build` writes: a Go struct marshalled in field
	// declaration order.
	raw := []byte(`{"yaml":"id: crm\n","slug":"crm","sha256":"ab12","size":42,"runtime":"node22-typescript"}`)

	canonical := canonicalizeManifestJSON(raw)
	if string(canonical) == string(raw) {
		t.Fatalf("the canonical form must differ from the raw bytes, otherwise the test proves nothing:\n raw: %s", raw)
	}

	// The server's canonicalizer, re-implemented here independently of the
	// CLI's, so the two are not the same code by accident.
	var doc interface{}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	serverCanonical, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(serverCanonical) != string(canonical) {
		t.Fatalf("the CLI's canonical form does not match the server's:\n cli:    %s\n server: %s", canonical, serverCanonical)
	}

	const key = "test-signing-key"
	got, err := signManifestHMAC(raw, key)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}

	// The signature must be the HMAC over the CANONICAL bytes.
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(serverCanonical)
	want := hex.EncodeToString(mac.Sum(nil))
	if got != want {
		t.Fatalf("signature mismatch:\n got  %s\n want %s", got, want)
	}

	// And it must NOT be the HMAC over the raw bytes — that was the bug.
	rawMac := hmac.New(sha256.New, []byte(key))
	rawMac.Write(raw)
	if got == hex.EncodeToString(rawMac.Sum(nil)) {
		t.Fatal("the signature is still computed over the raw bytes")
	}
}

func TestSignManifestHMAC_EmptyKeyIsRejected(t *testing.T) {
	if _, err := signManifestHMAC([]byte(`{"a":1}`), ""); err == nil {
		t.Fatal("an empty signing key must be rejected")
	}
}

func TestCanonicalizeManifestJSON_InvalidJSONFallsBackToRaw(t *testing.T) {
	raw := []byte(`not json`)
	if got := canonicalizeManifestJSON(raw); string(got) != string(raw) {
		t.Fatalf("invalid JSON must fall back to the raw bytes, got %s", got)
	}
}
