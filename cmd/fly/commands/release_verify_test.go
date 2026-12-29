package commands

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"testing"
)

// The release verifier is the gate between "GitHub served some bytes" and
// "those bytes become the developer's own CLI binary". These tests pin the
// behaviour that gate depends on.

func TestChecksumFor_FindsExactEntry(t *testing.T) {
	digestA := strings.Repeat("a", 64)
	digestB := strings.Repeat("b", 64)
	content := []byte(digestA + "  ff_1.2.3_linux_amd64.tar.gz\n" +
		digestB + "  ff_1.2.3_darwin_arm64.tar.gz\n")
	got, err := checksumFor("ff_1.2.3_linux_amd64.tar.gz", content)
	if err != nil {
		t.Fatalf("checksumFor: %v", err)
	}
	if got != digestA {
		t.Errorf("checksumFor = %q, want %q", got, digestA)
	}
}

// A digest that is not a sha256 length is rejected rather than accepted
// and compared — a truncated or wrong-algorithm digest must never satisfy
// the check.
func TestChecksumFor_RejectsNonSha256Digest(t *testing.T) {
	content := []byte("aaaa  ff.tar.gz\n")
	if _, err := checksumFor("ff.tar.gz", content); err == nil {
		t.Fatal("expected an error for a digest that is not a sha256")
	}
}

func TestChecksumFor_MissingEntryIsAnError(t *testing.T) {
	content := []byte(strings.Repeat("a", 64) + "  some_other_asset.tar.gz\n")
	if _, err := checksumFor("ff_1.2.3_linux_amd64.tar.gz", content); err == nil {
		t.Fatal("expected an error when the checksums file does not list the asset")
	}
}

// A digest recorded for a DIFFERENT asset must never satisfy the check for
// this one. A prefix match would make "ff_1.2.3_linux_amd64.tar.gz" pass
// because "ff_1.2.3_linux_amd64.tar.gz.sig" is listed.
func TestChecksumFor_NoPrefixMatch(t *testing.T) {
	content := []byte(strings.Repeat("a", 64) + "  ff_1.2.3_linux_amd64.tar.gz.sig\n")
	if _, err := checksumFor("ff_1.2.3_linux_amd64.tar.gz", content); err == nil {
		t.Fatal("a digest recorded for a differently-named asset must not be accepted")
	}
}

// Some checksum generators use a single space, or the GNU " * " binary
// marker. Both must be accepted.
func TestChecksumFor_AcceptsCommonFormats(t *testing.T) {
	digest := strings.Repeat("a", 64)
	for _, content := range []string{
		digest + "  ff.tar.gz\n",
		digest + " ff.tar.gz\n",
		digest + " *ff.tar.gz\n",
	} {
		got, err := checksumFor("ff.tar.gz", []byte(content))
		if err != nil {
			t.Fatalf("checksumFor(%q): %v", content, err)
		}
		if got != digest {
			t.Errorf("checksumFor(%q) = %q, want %q", content, got, digest)
		}
	}
}

func TestReleaseVerifier_Validate(t *testing.T) {
	release := []byte("the binary bytes")
	sum := sha256.Sum256(release)
	digest := hex.EncodeToString(sum[:])

	v := &releaseVerifier{repo: releaseRepo}

	// A checksums file that lists the asset with the right digest passes.
	checksums := []byte(digest + "  ff.tar.gz\n")
	if err := v.Validate("ff.tar.gz", release, checksums); err != nil {
		t.Errorf("Validate on a matching checksum: %v", err)
	}

	// A wrong digest fails.
	bad := []byte(strings.Repeat("0", 64) + "  ff.tar.gz\n")
	if err := v.Validate("ff.tar.gz", release, bad); err == nil {
		t.Error("Validate accepted a mismatched digest")
	}

	// An asset that is not listed fails.
	if err := v.Validate("other.tar.gz", release, checksums); err == nil {
		t.Error("Validate accepted an asset absent from the checksums file")
	}
}

func TestReleaseVerifier_GetValidationAssetName(t *testing.T) {
	v := &releaseVerifier{repo: releaseRepo}
	if got := v.GetValidationAssetName("anything.tar.gz"); got != "checksums.txt" {
		t.Errorf("GetValidationAssetName = %q, want checksums.txt", got)
	}
}

// The identity pin is what stops a valid signature from a DIFFERENT
// keyless identity being accepted. Both the identity and the issuer are
// pinned, so assert the defaults are what the release workflow actually
// uses.
func TestReleaseVerifier_DefaultsArePinned(t *testing.T) {
	if releaseOIDCIssuer != "https://token.actions.githubusercontent.com" {
		t.Errorf("releaseOIDCIssuer = %q", releaseOIDCIssuer)
	}
	if releaseRepo != "functionfly/ff-cli" {
		t.Errorf("releaseRepo = %q", releaseRepo)
	}
}

// cosign's --certificate-identity is an exact match, so the verified
// identity has to be a regexp anchored to this repo's release workflow on
// a version tag. A pattern that matched another repo or a branch would let a
// valid signature from a different identity through.
func TestReleaseIdentityRegexp(t *testing.T) {
	pattern := releaseIdentityRegexp(releaseRepo)
	re, err := regexp.Compile(pattern)
	if err != nil {
		t.Fatalf("releaseIdentityRegexp(%q) does not compile: %v", releaseRepo, err)
	}
	accept := []string{
		"https://github.com/functionfly/ff-cli/.github/workflows/release.yml@refs/tags/v1.2.3",
		"https://github.com/functionfly/ff-cli/.github/workflows/release.yml@refs/tags/v0.0.1-rc.1",
	}
	for _, identity := range accept {
		if !re.MatchString(identity) {
			t.Errorf("pattern %q should accept %q", pattern, identity)
		}
	}
	reject := []string{
		"https://github.com/evil/ff-cli/.github/workflows/release.yml@refs/tags/v1.2.3",
		"https://github.com/functionfly/ff-cli/.github/workflows/other.yml@refs/tags/v1.2.3",
		"https://github.com/functionfly/ff-cli/.github/workflows/release.yml@refs/heads/main",
		"https://github.com/functionfly/ff-cli/.github/workflows/release.yml@refs/tags/1.2.3",
		"xhttps://github.com/functionfly/ff-cli/.github/workflows/release.yml@refs/tags/v1.2.3",
	}
	for _, identity := range reject {
		if re.MatchString(identity) {
			t.Errorf("pattern %q should reject %q", pattern, identity)
		}
	}
}
