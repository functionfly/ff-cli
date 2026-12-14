package commands

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

func NewFCISignCmd() *cobra.Command {
	var (
		artifact string
		keyFile  string
	)
	cmd := &cobra.Command{
		Use:   "sign",
		Short: "Cryptographically sign a built .fci artifact",
		Long: `Compute an HMAC-SHA256 signature over the manifest embedded in a
built implant artifact and write a sidecar <artifact>.sig file.

The signing key is taken from --key-file or, if unset, the
FF_CAPABILITY_SIGNING_KEY environment variable. The output manifest is the
canonical-JSON form of the implant.yaml that was embedded by ff fci build.`,
		Example: `  ff fci sign
  ff fci sign --artifact dist/my-crm.fci
  ff fci sign --artifact dist/my-crm.fci --key-file ./signing.key`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if artifact == "" {
				artifact = filepath.Join("dist", defaultArtifactSlug()+".fci")
			}
			return runFCISign(artifact, keyFile)
		},
	}
	cmd.Flags().StringVar(&artifact, "artifact", "", "Path to the .fci artifact (defaults to dist/<slug>.fci)")
	cmd.Flags().StringVar(&keyFile, "key-file", "", "Path to a file containing the HMAC signing key (falls back to FF_CAPABILITY_SIGNING_KEY)")
	return cmd
}

func runFCISign(artifact, keyFile string) error {
	if _, err := os.Stat(artifact); err != nil {
		return fmt.Errorf("artifact not found: %s — run `ff fci build` first", artifact)
	}
	key, err := resolveSigningKey(keyFile)
	if err != nil {
		return err
	}
	manifestBytes, err := extractManifestFromArtifact(artifact)
	if err != nil {
		return fmt.Errorf("could not extract manifest from artifact: %w", err)
	}
	sig, err := signManifestHMAC(manifestBytes, key)
	if err != nil {
		return err
	}
	sigPath := artifact + ".sig"
	if err := os.WriteFile(sigPath, []byte(sig+"\n"), 0600); err != nil {
		return fmt.Errorf("could not write signature: %w", err)
	}
	fmt.Printf("✅ Signed %s\n", artifact)
	fmt.Printf("   signature: %s\n", sig)
	fmt.Printf("   sidecar:   %s\n", sigPath)
	return nil
}

func resolveSigningKey(keyFile string) (string, error) {
	if keyFile != "" {
		b, err := os.ReadFile(keyFile)
		if err != nil {
			return "", fmt.Errorf("read signing key file: %w", err)
		}
		k := strings.TrimSpace(string(b))
		if k == "" {
			return "", fmt.Errorf("signing key file %q is empty", keyFile)
		}
		return k, nil
	}
	if v := os.Getenv("FF_CAPABILITY_SIGNING_KEY"); v != "" {
		return strings.TrimSpace(v), nil
	}
	return "", fmt.Errorf("no signing key — set FF_CAPABILITY_SIGNING_KEY or pass --key-file")
}

func extractManifestFromArtifact(artifact string) ([]byte, error) {
	data, err := os.ReadFile(artifact)
	if err != nil {
		return nil, err
	}
	if len(data) >= 4 {
		headerLen := int(uint32(data[0])<<24 | uint32(data[1])<<16 | uint32(data[2])<<8 | uint32(data[3]))
		if headerLen > 0 && 4+headerLen <= len(data) {
			return data[4 : 4+headerLen], nil
		}
	}
	manifestPath := filepath.Join(filepath.Dir(artifact), "..", "implant.yaml")
	if b, err := os.ReadFile(manifestPath); err == nil {
		return b, nil
	}
	return nil, fmt.Errorf("artifact %s does not embed a manifest header and no implant.yaml found", artifact)
}

// signManifestHMAC computes the HMAC-SHA256 signature of a manifest.
//
// The bytes that are signed are the CANONICAL form of the manifest JSON:
// the same document re-marshalled with sorted keys and no insignificant
// whitespace. The orchestrator verifies the signature against
// capability.CanonicalizeFCIJSON (unmarshal → marshal), so signing the
// artifact's raw header bytes produced a DIFFERENT byte stream and every
// signature was rejected with "HMAC mismatch — manifest may have been
// tampered with".
func signManifestHMAC(manifest []byte, key string) (string, error) {
	if key == "" {
		return "", fmt.Errorf("signing key is empty")
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(canonicalizeManifestJSON(manifest))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// canonicalizeManifestJSON re-marshals a manifest document with sorted keys
// and no insignificant whitespace, matching the orchestrator's
// capability.CanonicalizeFCIJSON.
func canonicalizeManifestJSON(raw []byte) []byte {
	var v interface{}
	if err := json.Unmarshal(raw, &v); err != nil {
		// A manifest that is not valid JSON cannot be canonicalized; fall
		// back to the raw bytes so the signature still covers exactly what
		// was handed in.
		return raw
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return out
}
