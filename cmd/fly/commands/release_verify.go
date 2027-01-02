package commands

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// releaseRepo is the GitHub repository that publishes the CLI releases.
const releaseRepo = "functionfly/ff-cli"

// releaseOIDCIssuer is the OIDC issuer GitHub Actions uses for keyless
// signing. A verifier that does not pin the issuer would accept any
// keyless signature from any identity provider.
const releaseOIDCIssuer = "https://token.actions.githubusercontent.com"

// cosignVerifyFunc verifies a cosign keyless signature over a blob.
type cosignVerifyFunc func(ctx context.Context, repo string, blob, sig, cert []byte) error

// releaseVerifier verifies that a release asset is authentic.
//
// WHY THIS EXISTS
// ---------------
// `ff self-update` replaces the user's own binary. The previous
// implementation called the package-level `selfupdate.UpdateTo`, which
// downloads the asset and hands it to the decompressor with NO validation
// step — the library only validates in its method form, which that code
// never reached. Since the release was also unsigned (goreleaser's `signs:`
// block was disabled), the update trusted whatever bytes GitHub served.
//
// The chain this type establishes is:
//
//	release archive  --sha256-->  checksums.txt  --cosign-->  release workflow
//
// The second link is the one that matters. A checksums.txt proves only
// that the archive was not corrupted in transit; anyone who can write a
// release asset can write a matching checksums.txt. The cosign signature
// binds the checksum list to a keyless OIDC identity issued to THIS
// repository's release workflow, which a stolen token cannot mint.
//
// The signature is checked twice: once by verifyReleaseChecksum before the
// download starts, and again in Validate over the exact checksums bytes the
// updater itself downloads. The second check closes the gap between
// "the checksums we verified" and "the checksums we used for the digest" —
// an attacker who swaps checksums.txt after the preflight check cannot
// produce a valid signature for the replacement.
//
// Every failure is fatal. A release we cannot authenticate is not a
// release we may install.
type releaseVerifier struct {
	repo    string
	version string
	// sig and cert are the cosign signature and certificate for the
	// release's checksums.txt, loaded and verified by
	// verifyReleaseChecksum before the updater downloads anything.
	sig  []byte
	cert []byte
	// verifyBlob is the cosign check; nil means run the cosign binary.
	verifyBlob cosignVerifyFunc
}

// releaseChecksumAsset is the name of the asset holding every digest.
const releaseChecksumAsset = "checksums.txt"

// verify runs the cosign signature check for blob.
func (v *releaseVerifier) verify(ctx context.Context, blob, sig, cert []byte) error {
	if len(sig) == 0 || len(cert) == 0 {
		return fmt.Errorf("release signature material is missing")
	}
	fn := v.verifyBlob
	if fn == nil {
		fn = cosignVerifyBlob
	}
	return fn(ctx, v.repo, blob, sig, cert)
}

// Validate implements selfupdate.Validator.
//
// `release` is the downloaded asset bytes and `asset` is the bytes of the
// validation asset (checksums.txt). The library calls this once per
// validation chain entry, after the archive has been downloaded but BEFORE
// it is written over the running binary.
//
// The library cannot express "verify the checksum file's SIGNATURE" —
// it hands us raw bytes with no notion of provenance — so the signature
// check happens here, on the checksums bytes the library just downloaded.
func (v *releaseVerifier) Validate(filename string, release, asset []byte) error {
	// 0. The signature material loaded before the download must be present.
	if len(v.sig) == 0 || len(v.cert) == 0 {
		return fmt.Errorf("cannot verify %s: the release checksums signature was not loaded", filename)
	}

	// 1. The checksum bytes the updater downloaded must carry a valid cosign
	//    signature from this repository's release workflow. This runs over
	//    the EXACT bytes used for the digest check below.
	if err := v.verify(context.Background(), asset, v.sig, v.cert); err != nil {
		return fmt.Errorf("checksums signature verification failed: %w", err)
	}

	// 2. The checksum file must list this exact asset.
	expected, err := checksumFor(filename, asset)
	if err != nil {
		return err
	}

	// 3. The asset's digest must match.
	sum := sha256.Sum256(release)
	actual := hex.EncodeToString(sum[:])
	if !strings.EqualFold(actual, expected) {
		return fmt.Errorf("checksum mismatch for %s: expected %s, got %s", filename, expected, actual)
	}
	return nil
}

// GetValidationAssetName implements selfupdate.Validator.
func (v *releaseVerifier) GetValidationAssetName(releaseFilename string) string {
	return releaseChecksumAsset
}

// checksumFor extracts the digest recorded for filename in a checksums
// file.
//
// The format is the goreleaser default: "<hex digest>  <filename>" (two
// spaces). Some generators use a single space or a " * " binary marker, so
// all three are accepted — but the file name must match EXACTLY. A partial
// match would let a digest recorded for a different asset satisfy the
// check.
func checksumFor(filename string, content []byte) (string, error) {
	for _, line := range bytes.Split(content, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		fields := strings.Fields(string(line))
		if len(fields) != 2 {
			continue
		}
		digest := fields[0]
		name := strings.TrimPrefix(fields[1], "*")
		if name != filename {
			continue
		}
		if len(digest) != sha256.Size*2 {
			return "", fmt.Errorf("checksum for %s is not a sha256 digest", filename)
		}
		return strings.ToLower(digest), nil
	}
	return "", fmt.Errorf("checksums file does not list %s", filename)
}

// verifyReleaseChecksum verifies the cosign signature over the release's
// checksums file and stashes the signature material on v so Validate can
// re-check the checksums bytes the updater downloads.
//
// It runs BEFORE the archive is downloaded or installed, and it fails
// closed: cosign missing, the signature missing, or the signature not
// verifying are all refusals, not warnings.
//
// The certificate identity is pinned to this repository's release
// workflow, and the OIDC issuer is pinned to GitHub Actions. Without both
// pins, cosign would accept a valid signature from any keyless identity.
func verifyReleaseChecksum(ctx context.Context, v *releaseVerifier) error {
	base := fmt.Sprintf("https://github.com/%s/releases/download/v%s", v.repo, v.version)

	checksumsURL := base + "/" + releaseChecksumAsset
	sigURL := checksumsURL + ".sig"
	certURL := checksumsURL + ".pem"

	sums, err := fetchReleaseAsset(ctx, checksumsURL)
	if err != nil {
		return fmt.Errorf("could not download %s: %w", releaseChecksumAsset, err)
	}
	sig, err := fetchReleaseAsset(ctx, sigURL)
	if err != nil {
		return fmt.Errorf("could not download the release signature: %w", err)
	}
	cert, err := fetchReleaseAsset(ctx, certURL)
	if err != nil {
		return fmt.Errorf("could not download the release certificate: %w", err)
	}

	if err := v.verify(ctx, sums, sig, cert); err != nil {
		return fmt.Errorf("release signature verification failed: %w", err)
	}

	v.sig = sig
	v.cert = cert
	return nil
}

// cosignVerifyBlob verifies a cosign keyless signature over blob with the
// cosign binary.
//
// The certificate identity is pinned to this repository's release workflow
// and the issuer to GitHub Actions. There is deliberately NO environment
// override for the identity: an FF_COSIGN_IDENTITY variable that can widen
// the accepted identity turns the pin into a no-op for anyone who can set
// one environment variable.
func cosignVerifyBlob(ctx context.Context, repo string, blob, sig, cert []byte) error {
	cosign, err := exec.LookPath("cosign")
	if err != nil {
		return fmt.Errorf("cosign is required to verify the release but was not found in PATH: %w", err)
	}

	// cosign verify-blob reads the blob from stdin when given "-".
	cmd := exec.CommandContext(ctx, cosign, "verify-blob",
		"--certificate-identity-regexp", releaseIdentityRegexp(repo),
		"--certificate-oidc-issuer", releaseOIDCIssuer,
		"-",
	)
	cmd.Stdin = bytes.NewReader(blob)

	// The certificate and signature are passed as files, so write them to
	// a temporary directory that is removed on the way out.
	dir, err := os.MkdirTemp("", "ff-release-verify-")
	if err != nil {
		return fmt.Errorf("could not create a temporary directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	certPath := dir + "/checksums.pem"
	sigPath := dir + "/checksums.sig"
	if err := os.WriteFile(certPath, cert, 0o600); err != nil {
		return fmt.Errorf("could not write the release certificate: %w", err)
	}
	if err := os.WriteFile(sigPath, sig, 0o600); err != nil {
		return fmt.Errorf("could not write the release signature: %w", err)
	}
	cmd.Args = append(cmd.Args, "--certificate", certPath, "--signature", sigPath)

	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("cosign verify-blob failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// releaseIdentityRegexp returns the anchored cosign certificate-identity
// pattern for this repository's tag-triggered release workflow.
//
// The keyless certificate's identity is the workflow ref including the tag,
// e.g. https://github.com/functionfly/ff-cli/.github/workflows/release.yml@refs/tags/v1.2.3.
// Only this repository's release workflow on a version tag matches.
func releaseIdentityRegexp(repo string) string {
	return fmt.Sprintf(`^https://github[.]com/%s/[.]github/workflows/release[.]yml@refs/tags/v[0-9].*$`, regexp.QuoteMeta(repo))
}

// fetchReleaseAsset downloads a release asset over HTTPS.
func fetchReleaseAsset(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("could not build the request for %s: %w", url, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request for %s failed: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}
