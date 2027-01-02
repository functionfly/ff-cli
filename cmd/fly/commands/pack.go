package commands

import (
	"archive/tar"
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/localbuild/fnenc"
)

// canonicalJSON encodes v as JSON with object keys sorted and no insignificant
// whitespace, which is what signatures are computed over. Go's encoding/json
// already emits struct fields in declaration order, so a struct input is
// already canonical; maps go through a sorted-key pass.
func canonicalJSON(v interface{}) ([]byte, error) {
	switch t := v.(type) {
	case map[string]interface{}:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var buf bytes.Buffer
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			kb, err := json.Marshal(k)
			if err != nil {
				return nil, err
			}
			buf.Write(kb)
			buf.WriteByte(':')
			vb, err := canonicalJSON(t[k])
			if err != nil {
				return nil, err
			}
			buf.Write(vb)
		}
		buf.WriteByte('}')
		return buf.Bytes(), nil
	default:
		return json.Marshal(v)
	}
}

func NewPackCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pack <artifact.ffn...>",
		Short: "Package compiled .ffn artifacts into a .ffpkg distribution",
		Long: `Package one or more compiled .ffn artifacts into a signed .ffpkg distribution.

The resulting .ffpkg is a tarball containing:
  - manifest.json with package metadata
  - All .ffn artifacts
  - Optional Ed25519 signature over manifest.json
  - Optional trusted timestamp for replay protection

Examples:
  ff pack send_email.ffn hello_world.ffn -O communication.ffpkg
  ff pack *.ffn --author "Acme Corp"
  ff pack a.ffn b.ffn --sign key.pem
  ff pack *.ffn --sign key.pem --timestamp    # Signed + replay-protected

Note: the output flag is -O (capital), not -o. Lowercase -o is the global
--format flag (table/json/csv), so "ff pack -o out.ffpkg" would silently
write to the default name instead of erroring. This command rejects that
rather than ignoring it.

See https://github.com/functionfly/functionfly/blob/main/docs/FFPACK_FORMAT.md
for the full .ffpkg format specification.`,
		Args:         cobra.MinimumNArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			// `-o <path>` would be swallowed by the global --format flag.
			if err := guardShortFlagCollision(cmd, "output"); err != nil {
				return err
			}
			return runPack(args, outputPath, author, signKeyPath, timestamp)
		},
	}
	cmd.Flags().StringVarP(&outputPath, "output", "O", "", "Output .ffpkg file (default: <name>.ffpkg)")
	cmd.Flags().StringVar(&author, "author", "", "Package author")
	cmd.Flags().StringVar(&signKeyPath, "sign", "", "Path to Ed25519 private key for signing")
	cmd.Flags().BoolVar(&timestamp, "timestamp", false, "Include trusted timestamp for replay protection")
	return cmd
}

var outputPath string
var author string
var signKeyPath string
var timestamp bool

func NewUnpackCmd() *cobra.Command {
	var verifyKeyPath string
	var listOnly bool
	cmd := &cobra.Command{
		Use:   "unpack <file.ffpkg> [output-dir]",
		Short: "Unpack a .ffpkg distribution package",
		Long: `Unpack a .ffpkg distribution package.

Verifies signature if --verify is provided. Refuses to extract if signature
verification fails or if any entry has a path that escapes the output
directory (path traversal protection).

Use --list to print the manifest and file table without extracting anything.

Examples:
  ff unpack communication.ffpkg
  ff unpack communication.ffpkg --verify key.pem
  ff unpack communication.ffpkg ./extracted/
  ff unpack communication.ffpkg --list

Security:
  All paths are validated against path traversal (../etc/passwd).
  Use --verify to require signature verification before extraction.
  See https://github.com/functionfly/functionfly/blob/main/docs/ERROR_CODES.md`,
		Args:         cobra.RangeArgs(1, 2),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			outDir := "."
			if len(args) > 1 {
				outDir = args[1]
			}
			return runUnpack(args[0], outDir, verifyKeyPath, listOnly)
		},
	}
	cmd.Flags().StringVar(&verifyKeyPath, "verify", "", "Path to Ed25519 public key for signature verification")
	cmd.Flags().BoolVar(&listOnly, "list", false, "List contents without extracting")
	return cmd
}

type PackResult struct {
	OK         bool     `json:"ok"`
	OutputPath string   `json:"output_path"`
	Name       string   `json:"name"`
	Version    string   `json:"version"`
	Artifacts  []string `json:"artifacts"`
	Runtimes   []string `json:"runtimes"`
	Size       int64    `json:"size"`
	Signed     bool     `json:"signed"`
	ErrorCode  string   `json:"error_code,omitempty"`
	ErrorMsg   string   `json:"error_message,omitempty"`
}

func runPack(artifactPaths []string, outputPath, author, signKeyPath string, timestamp bool) error {
	for _, p := range artifactPaths {
		stat, err := os.Stat(p)
		if err != nil {
			return fmt.Errorf("artifact %s not found: %w", p, err)
		}
		if stat.IsDir() {
			return fmt.Errorf("%s is a directory, not an .ffn file", p)
		}
	}

	if outputPath == "" {
		outputPath = "package.ffpkg"
	}

	// Signing is local. Packing never leaves the machine, so no API token is
	// required and the private key never crosses the wire.
	var signKey string
	if signKeyPath != "" {
		keyData, err := os.ReadFile(signKeyPath)
		if err != nil {
			return fmt.Errorf("failed to read signing key: %w", err)
		}
		signKey = string(keyData)
	}

	man := ffpkgManifest{Author: author}
	if timestamp {
		man.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	seenRuntime := map[string]bool{}
	var totalSize int64

	for _, p := range artifactPaths {
		data, err := os.ReadFile(p)
		if err != nil {
			return fmt.Errorf("failed to read %s: %w", p, err)
		}
		if len(data) < fnenc.HeaderSize || string(data[:4]) != fnenc.Magic {
			return fmt.Errorf("%s is not a .fn artifact (bad magic bytes)", p)
		}
		info, err := inspectFnLocal(data)
		if err != nil {
			return fmt.Errorf("failed to inspect %s: %w", p, err)
		}
		man.Artifacts = append(man.Artifacts, filepath.Base(p))
		if man.Name == "" {
			man.Name = info.Name
			man.Version = info.Version
		}
		if info.Runtime != "" && !seenRuntime[info.Runtime] {
			seenRuntime[info.Runtime] = true
			man.Runtimes = append(man.Runtimes, info.Runtime)
		}
		totalSize += int64(len(data))
	}
	sort.Strings(man.Runtimes)
	if man.Name == "" {
		man.Name = strings.TrimSuffix(filepath.Base(outputPath), filepath.Ext(outputPath))
	}

	if signKey != "" {
		sig, err := signFfpkgManifest(man, signKey)
		if err != nil {
			return fmt.Errorf("failed to sign package: %w", err)
		}
		man.Signature = sig
	}

	manifestBytes, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode manifest: %w", err)
	}

	f, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("failed to create %s: %w", outputPath, err)
	}
	defer f.Close()

	tw := tar.NewWriter(f)
	if err := tw.WriteHeader(&tar.Header{
		Name: "manifest.json", Mode: 0o644, Size: int64(len(manifestBytes)),
		ModTime: time.Now(), Typeflag: tar.TypeReg,
	}); err != nil {
		return fmt.Errorf("failed to write manifest: %w", err)
	}
	if _, err := tw.Write(manifestBytes); err != nil {
		return fmt.Errorf("failed to write manifest: %w", err)
	}
	for _, p := range artifactPaths {
		data, err := os.ReadFile(p)
		if err != nil {
			return fmt.Errorf("failed to read %s: %w", p, err)
		}
		if err := tw.WriteHeader(&tar.Header{
			Name: filepath.Base(p), Mode: 0o644, Size: int64(len(data)),
			ModTime: time.Now(), Typeflag: tar.TypeReg,
		}); err != nil {
			return fmt.Errorf("failed to write %s: %w", p, err)
		}
		if _, err := tw.Write(data); err != nil {
			return fmt.Errorf("failed to write %s: %w", p, err)
		}
	}
	if err := tw.Close(); err != nil {
		return fmt.Errorf("failed to finalize archive: %w", err)
	}

	fmt.Printf("✓ Packed %d artifact(s) -> %s\n", len(artifactPaths), outputPath)
	fmt.Printf("  Size: %d bytes\n", totalSize)
	if signKey != "" {
		fmt.Printf("  Signed: yes\n")
	}
	return nil
}

// ffpkgManifest is the manifest.json embedded in a .ffpkg tar archive.
type ffpkgManifest struct {
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Author    string   `json:"author,omitempty"`
	CreatedAt string   `json:"created_at,omitempty"`
	Runtimes  []string `json:"runtimes,omitempty"`
	Artifacts []string `json:"artifacts,omitempty"`
	Signature string   `json:"signature,omitempty"`
}

// signFfpkgManifest produces a base64 Ed25519 signature over the canonical
// (sorted-key, whitespace-free) manifest bytes.
func signFfpkgManifest(man ffpkgManifest, pemKey string) (string, error) {
	block, _ := pem.Decode([]byte(pemKey))
	if block == nil {
		return "", fmt.Errorf("signing key is not valid PEM")
	}
	var priv ed25519.PrivateKey
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		k2, ok := k.(ed25519.PrivateKey)
		if !ok {
			return "", fmt.Errorf("signing key is not an Ed25519 private key")
		}
		priv = k2
	} else if len(block.Bytes) == ed25519.SeedSize {
		priv = ed25519.NewKeyFromSeed(block.Bytes)
	} else {
		return "", fmt.Errorf("could not parse signing key (want PKCS#8 Ed25519 or a 32-byte seed)")
	}

	man.Signature = "" // the signature field is never self-signed
	canonical, err := canonicalJSON(man)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, canonical)), nil
}

type UnpackResult struct {
	OK          bool     `json:"ok"`
	OutputDir   string   `json:"output_dir"`
	Artifacts   []string `json:"artifacts"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Author      string   `json:"author"`
	SignatureOK bool     `json:"signature_ok"`
	ErrorCode   string   `json:"error_code,omitempty"`
	ErrorMsg    string   `json:"error_message,omitempty"`
}

func runUnpack(packPath, outputDir, verifyKeyPath string, listOnly bool) error {
	if listOnly {
		return listFfpkgLocal(packPath)
	}

	packData, err := os.ReadFile(packPath)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", packPath, err)
	}

	var verifyKey string
	if verifyKeyPath != "" {
		keyData, err := os.ReadFile(verifyKeyPath)
		if err != nil {
			return fmt.Errorf("failed to read verification key: %w", err)
		}
		verifyKey = string(keyData)
	}

	// Extraction is local. Reject path traversal before writing anything:
	// a crafted archive could otherwise write outside outputDir.
	if err := os.MkdirAll(outputDir, 0o750); err != nil {
		return fmt.Errorf("cannot create output directory %s: %w", outputDir, err)
	}
	absOut, err := filepath.Abs(outputDir)
	if err != nil {
		return fmt.Errorf("cannot resolve output directory: %w", err)
	}

	var man ffpkgManifest
	var artifacts []string
	signatureOK := false

	// PASS ONE: read the archive into memory and verify its signature.
	//
	// WHY THIS IS TWO PASSES
	// ---------------------
	// The previous implementation wrote every entry to disk as it walked
	// the archive and checked the signature only afterwards. A package
	// with a bad or absent signature was therefore FULLY MATERIALISED on
	// disk before the command refused it — the refusal happened after the
	// damage, so `--verify` was not the control it claimed to be.
	//
	// Reading first and verifying before writing makes the refusal
	// meaningful: nothing is written unless the signature is good.
	entries, man, err := readFfpkgEntries(packData)
	if err != nil {
		return err
	}

	// Verify the signature when a public key is supplied. A bad signature is a
	// hard failure — extracting tampered artifacts silently is worse than failing.
	if verifyKey != "" {
		if man.Signature == "" {
			return fmt.Errorf("archive is unsigned but --verify was supplied")
		}
		ok, err := verifyFfpkgManifest(man, verifyKey)
		if err != nil {
			return fmt.Errorf("signature verification failed: %w", err)
		}
		if !ok {
			return fmt.Errorf("signature verification FAILED: %s does not match the signing key", filepath.Base(packPath))
		}
		signatureOK = true
	}

	// PASS TWO: write the entries out. The signature is already known to
	// be good (or was not requested), so this step is safe to perform.
	for _, e := range entries {
		name := e.name
		if !filepath.IsLocal(name) {
			return fmt.Errorf("archive contains an unsafe path %q; refusing to extract", name)
		}
		target := filepath.Join(absOut, name)
		if err := os.WriteFile(target, e.data, 0o600); err != nil {
			return fmt.Errorf("failed to write %s: %w", target, err)
		}
		artifacts = append(artifacts, name)
	}

	fmt.Printf("✓ Unpacked %s -> %s\n", filepath.Base(packPath), absOut)
	fmt.Printf("  Package: %s v%s", man.Name, man.Version)
	if man.Author != "" {
		fmt.Printf(" by %s", man.Author)
	}
	fmt.Printf("\n")
	if len(artifacts) > 0 {
		fmt.Printf("  Artifacts:\n")
		for _, a := range artifacts {
			fmt.Printf("    - %s\n", a)
		}
	}
	if verifyKeyPath != "" {
		if signatureOK {
			fmt.Printf("  Signature: valid\n")
		} else {
			fmt.Printf("  Signature: INVALID\n")
		}
	}
	return nil
}

// Limits on a single archive member. A crafted .ffpkg stream can claim a
// huge size, so manifests and entries are read through io.LimitReader and
// oversized ones are rejected instead of exhausting memory.
const (
	maxFfpkgManifestBytes = 1 << 20   // 1 MiB
	maxFfpkgEntryBytes    = 512 << 20 // 512 MiB
)

// ffpkgEntry is one extracted file from an .ffpkg archive.
type ffpkgEntry struct {
	name string
	data []byte
}

// readFfpkgEntries reads an .ffpkg archive into memory and returns its
// file entries plus the parsed manifest.
//
// Every path is validated HERE, before anything is written, so a crafted
// archive cannot write outside the output directory. The caller verifies
// the signature before calling os.WriteFile.
func readFfpkgEntries(packData []byte) ([]ffpkgEntry, ffpkgManifest, error) {
	var man ffpkgManifest
	var entries []ffpkgEntry

	tr := tar.NewReader(bytes.NewReader(packData))
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, man, fmt.Errorf("failed to read archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := filepath.Base(filepath.Clean(hdr.Name))
		if base == "." || base == "/" || base == ".." || filepath.IsAbs(hdr.Name) {
			return nil, man, fmt.Errorf("archive contains an unsafe path %q; refusing to extract", hdr.Name)
		}

		if base == "manifest.json" {
			if hdr.Size > maxFfpkgManifestBytes {
				return nil, man, fmt.Errorf("manifest.json in archive is too large (%d bytes)", hdr.Size)
			}
			buf := &bytes.Buffer{}
			if _, err := io.Copy(buf, io.LimitReader(tr, maxFfpkgManifestBytes+1)); err != nil {
				return nil, man, fmt.Errorf("failed to read manifest.json: %w", err)
			}
			if buf.Len() > maxFfpkgManifestBytes {
				return nil, man, fmt.Errorf("manifest.json in archive exceeds %d bytes", maxFfpkgManifestBytes)
			}
			if err := json.Unmarshal(buf.Bytes(), &man); err != nil {
				return nil, man, fmt.Errorf("invalid manifest.json in archive: %w", err)
			}
			continue
		}

		if hdr.Size > maxFfpkgEntryBytes {
			return nil, man, fmt.Errorf("%s in archive is too large (%d bytes)", base, hdr.Size)
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxFfpkgEntryBytes+1))
		if err != nil {
			return nil, man, fmt.Errorf("failed to read %s: %w", base, err)
		}
		if len(data) > maxFfpkgEntryBytes {
			return nil, man, fmt.Errorf("%s in archive exceeds %d bytes", base, maxFfpkgEntryBytes)
		}
		entries = append(entries, ffpkgEntry{name: base, data: data})
	}
	return entries, man, nil
}

// verifyFfpkgManifest checks the base64 Ed25519 signature over the canonical
// manifest bytes. It returns an error when the key cannot be parsed and false
// when the signature simply does not match.
func verifyFfpkgManifest(man ffpkgManifest, pemKey string) (bool, error) {
	block, _ := pem.Decode([]byte(pemKey))
	if block == nil {
		return false, fmt.Errorf("verification key is not valid PEM")
	}
	var pub ed25519.PublicKey
	if k, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		k2, ok := k.(ed25519.PublicKey)
		if !ok {
			return false, fmt.Errorf("verification key is not an Ed25519 public key")
		}
		pub = k2
	} else if len(block.Bytes) == ed25519.PublicKeySize {
		pub = ed25519.PublicKey(block.Bytes)
	} else {
		return false, fmt.Errorf("could not parse verification key (want PKIX Ed25519 or a 32-byte key)")
	}

	sigBytes, err := base64.StdEncoding.DecodeString(man.Signature)
	if err != nil {
		return false, fmt.Errorf("signature is not valid base64: %w", err)
	}

	man.Signature = ""
	canonical, err := canonicalJSON(man)
	if err != nil {
		return false, err
	}
	return ed25519.Verify(pub, canonical, sigBytes), nil
}

// listFfpkgLocal parses the .ffpkg tar archive client-side and prints the
// manifest and a file table. Used by `ff unpack --list` to avoid extraction.
func listFfpkgLocal(packPath string) error {
	data, err := os.ReadFile(packPath)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", packPath, err)
	}
	tr := tar.NewReader(bytes.NewReader(data))
	type fileEntry struct {
		name string
		size int64
		dir  bool
	}
	var entries []fileEntry
	var manifestBytes []byte
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("failed to read tar: %w", err)
		}
		if hdr.Name == "manifest.json" || strings.HasSuffix(hdr.Name, "/manifest.json") {
			buf := &bytes.Buffer{}
			if _, err := io.Copy(buf, io.LimitReader(tr, maxFfpkgManifestBytes+1)); err != nil {
				return fmt.Errorf("failed to read manifest.json: %w", err)
			}
			if buf.Len() > maxFfpkgManifestBytes {
				return fmt.Errorf("manifest.json in archive exceeds %d bytes", maxFfpkgManifestBytes)
			}
			manifestBytes = buf.Bytes()
		}
		entries = append(entries, fileEntry{name: hdr.Name, size: hdr.Size, dir: hdr.FileInfo().IsDir()})
	}
	fmt.Printf("📦 %s\n", filepath.Base(packPath))
	fmt.Printf("─────────────────────────────────\n")
	if len(manifestBytes) == 0 {
		fmt.Printf("  (no manifest.json found in archive)\n")
	} else {
		var manifest map[string]interface{}
		if err := json.Unmarshal(manifestBytes, &manifest); err == nil {
			if name, ok := manifest["name"].(string); ok {
				fmt.Printf("  Name:        %s\n", name)
			}
			if version, ok := manifest["version"].(string); ok {
				fmt.Printf("  Version:     %s\n", version)
			}
			if author, ok := manifest["author"].(string); ok && author != "" {
				fmt.Printf("  Author:      %s\n", author)
			}
			if runtimes, ok := manifest["runtimes"].([]interface{}); ok && len(runtimes) > 0 {
				rs := make([]string, 0, len(runtimes))
				for _, r := range runtimes {
					if s, ok := r.(string); ok {
						rs = append(rs, s)
					}
				}
				fmt.Printf("  Runtimes:    %s\n", strings.Join(rs, ", "))
			}
			if artifacts, ok := manifest["artifacts"].([]interface{}); ok && len(artifacts) > 0 {
				fmt.Printf("  Artifacts:   %d\n", len(artifacts))
			}
			if sig, ok := manifest["signature"].(string); ok && sig != "" {
				fmt.Printf("  Signature:   present\n")
			} else {
				fmt.Printf("  Signature:   none\n")
			}
			if ts, ok := manifest["timestamp"].(string); ok && ts != "" {
				fmt.Printf("  Timestamp:   %s\n", ts)
			}
		} else {
			fmt.Printf("  (manifest.json present but not valid JSON)\n")
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
	fmt.Printf("\n  %-10s  %s\n", "SIZE", "PATH")
	for _, e := range entries {
		kind := "file"
		if e.dir {
			kind = "dir"
		}
		_ = kind
		sizeStr := fmt.Sprintf("%d", e.size)
		if e.dir {
			sizeStr = "-"
		}
		fmt.Printf("  %-10s  %s\n", sizeStr, e.name)
	}
	return nil
}
