package localbuild

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/functionfly/ff-cli/internal/localbuild/bundler"
	"github.com/functionfly/ff-cli/internal/localbuild/fnenc"
	"github.com/functionfly/ff-cli/internal/localbuild/manifest"
)

type BuildConfig struct {
	OutDir  string
	Force   bool
	DryRun  bool
	Logger  Logger
	Offline bool

	// Context bounds every subprocess the bundlers spawn (tsx, esbuild, bun).
	// Leaving it nil previously panicked inside os/exec with "nil Context" on
	// every TypeScript and JavaScript build, because BuildPackage passed a
	// literal nil into bundler.Build. withDefaults() substitutes
	// context.Background() so callers that do not care about cancellation still
	// get a valid context.
	Context context.Context
}

type BuildResult struct {
	Path       string
	Name       string
	Version    string
	Runtime    string
	Size       int64
	SourceHash string
}

type Logger interface {
	Infof(format string, args ...interface{})
	Warnf(format string, args ...interface{})
}

type defaultLogger struct{}

func (d *defaultLogger) Infof(format string, args ...interface{}) {
	fmt.Printf("[INFO] "+format+"\n", args...)
}
func (d *defaultLogger) Warnf(format string, args ...interface{}) {
	fmt.Printf("[WARN] "+format+"\n", args...)
}

func NewBuildConfig() *BuildConfig {
	return &BuildConfig{
		Logger:  &defaultLogger{},
		Context: context.Background(),
	}
}

func (b *BuildConfig) withDefaults() *BuildConfig {
	if b.Logger == nil {
		b.Logger = &defaultLogger{}
	}
	if b.Context == nil {
		b.Context = context.Background()
	}
	return b
}

func BuildPackage(pkgDir string, config *BuildConfig) (*BuildResult, error) {
	config = config.withDefaults()

	if config.Offline {
		os.Setenv("FF_OFFLINE_MODE", "1")
	}

	fnManifest, err := manifest.ParseFromDir(pkgDir)
	if err != nil {
		return nil, err
	}

	sourceDir := pkgDir
	if fnManifest.SourceDir != "" {
		sourceDir = filepath.Join(pkgDir, fnManifest.SourceDir)
	}

	var payload []byte

	switch fnManifest.Runtime {
	case "python-light", "python3.12", "python":
		payload, err = buildPythonSource(sourceDir, fnManifest)
	case "node22-typescript", "typescript":
		payload, err = buildTypeScriptSource(config.Context, sourceDir, fnManifest, config.Logger)
	case "bun":
		payload, err = buildBunSource(config.Context, sourceDir, fnManifest, config.Logger)
	case "deno":
		payload, err = buildDenoSource(sourceDir, fnManifest)
	case "node22":
		payload, err = buildNodeSource(config.Context, sourceDir, fnManifest, config.Logger)
	default:
		return nil, &LocalBuildError{
			Code:    "unsupported_runtime",
			Message: fmt.Sprintf("runtime %q is not supported for local build", fnManifest.Runtime),
			Fix:     "Supported runtimes: python-light, node22-typescript, bun, deno",
		}
	}

	if err != nil {
		return nil, err
	}

	sourceHash := sha256.Sum256(payload)

	outDir := config.OutDir
	if outDir == "" {
		outDir = filepath.Join(pkgDir, "dist")
	}
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return nil, &LocalBuildError{Code: "output_unwritable", Message: fmt.Sprintf("cannot create output directory %s", outDir), Cause: err}
	}

	outPath := filepath.Join(outDir, fnManifest.Name+".fn")

	if !config.Force {
		if _, err := os.Stat(outPath); err == nil {
			return nil, &LocalBuildError{Code: "output_exists", Message: fmt.Sprintf("refusing to overwrite %s (use --force)", outPath)}
		}
	}

	if config.DryRun {
		config.Logger.Infof("would write %d bytes to %s", len(payload), outPath)
		return &BuildResult{
			Path:       outPath,
			Name:       fnManifest.Name,
			Version:    fnManifest.Version,
			Runtime:    fnManifest.Runtime,
			Size:       int64(len(payload)),
			SourceHash: fmt.Sprintf("%x", sourceHash),
		}, nil
	}

	artifact, aerr := buildFnContainer(fnManifest, payload)
	if aerr != nil {
		return nil, aerr
	}

	if err := os.WriteFile(outPath, artifact, 0600); err != nil {
		return nil, &LocalBuildError{Code: "write_failed", Message: fmt.Sprintf("failed to write %s", outPath), Cause: err}
	}

	config.Logger.Infof("built %s (%s) -> %s", fnManifest.Name, fnManifest.Runtime, outPath)

	return &BuildResult{
		Path:       outPath,
		Name:       fnManifest.Name,
		Version:    fnManifest.Version,
		Runtime:    fnManifest.Runtime,
		Size:       int64(len(artifact)),
		SourceHash: fmt.Sprintf("%x", sourceHash),
	}, nil
}

// buildFnContainer wraps the compiled runtime source in the FFN1 `.fn`
// container that the orchestrator actually loads.
//
// This used to write the raw source bytes under a `.fn` filename. That
// produced files which `ff inspect` could not read and the orchestrator could
// not execute, while still reporting success — the worst failure mode, because
// the user only discovered it at publish time.
func buildFnContainer(m *manifest.FnManifest, source []byte) ([]byte, error) {
	sourceHash := sha256.Sum256(source)

	timeoutMS := 5000
	if m.TimeoutMS != nil && *m.TimeoutMS > 0 {
		timeoutMS = *m.TimeoutMS
	}
	memoryMB := 128
	if m.MemoryMB != nil && *m.MemoryMB > 0 {
		memoryMB = *m.MemoryMB
	}

	entrypoint := m.Entry
	if entrypoint == "" {
		entrypoint = "handler.py"
	}

	h := &fnenc.Header{
		SchemaVersion: fnenc.SchemaVersion,
		// The backend's Header.Validate() rejects an empty ID, and the
		// orchestrator derives it the same way from the manifest name (see
		// internal/ffn/build.go: `ID: "fx://" + m.Name`). Use the identical
		// form so a locally built artifact passes backend validation unchanged.
		ID:            "fx://" + m.Name,
		Name:          m.Name,
		Version:       m.Version,
		Runtime:       m.Runtime,
		Language:      fnenc.RuntimeToLanguage(m.Runtime),
		Entrypoint:    entrypoint,
		TimeoutMS:     timeoutMS,
		MemoryMB:      memoryMB,
		Deterministic: m.Deterministic != nil && *m.Deterministic,
		Idempotent:    m.Idempotent != nil && *m.Idempotent,
		InputSchema:   m.InputSchema,
		OutputSchema:  m.OutputSchema,
		Intent:        m.Intent,
		Tags:          m.Tags,
		Permissions:   m.Permissions,
		Depends:       m.Depends,
		Examples:      m.Examples,
		SourceSHA256:  sourceHash[:],
		Description:   m.Description,
		Author:        m.Author,
		SourceType:    "directory",
	}

	var p *fnenc.Payload
	if fnenc.RuntimeToLanguage(m.Runtime) == "python" {
		p = &fnenc.Payload{Python: &fnenc.PythonPayload{
			PySource:     source,
			Requirements: []string{},
			Entrypoint:   entrypoint,
		}}
	} else {
		p = &fnenc.Payload{JavaScript: &fnenc.JSPayload{
			JSSource:   source,
			Entrypoint: entrypoint,
		}}
	}

	data, err := fnenc.Encode(&fnenc.File{Header: h, Payload: p})
	if err != nil {
		return nil, &LocalBuildError{
			Code:    "encode_failed",
			Message: fmt.Sprintf("failed to encode %s container: %v", fnenc.Magic, err),
			Fix:     "This is a bug in ff build; please report it with your manifest.yaml",
		}
	}
	return data, nil
}

func buildPythonSource(sourceDir string, m *manifest.FnManifest) ([]byte, error) {
	entryFile := "handler.py"
	if m.Entry != "" {
		entryFile = m.Entry
	}

	mainPath := filepath.Join(sourceDir, entryFile)
	if _, err := os.Stat(mainPath); err != nil {
		return nil, &LocalBuildError{
			Code:    "entrypoint_missing",
			Message: fmt.Sprintf("%s not found in %s", entryFile, sourceDir),
			Fix:     fmt.Sprintf("Create %s with a handler function", entryFile),
		}
	}

	return os.ReadFile(mainPath)
}

func buildTypeScriptSource(ctx context.Context, sourceDir string, m *manifest.FnManifest, logger Logger) ([]byte, error) {
	entryFile := "index.ts"
	if m.Entry != "" {
		entryFile = m.Entry
	}

	mainPath := filepath.Join(sourceDir, entryFile)
	if _, err := os.Stat(mainPath); err != nil {
		return nil, &LocalBuildError{
			Code:    "entrypoint_missing",
			Message: fmt.Sprintf("%s not found in %s", entryFile, sourceDir),
			Fix:     fmt.Sprintf("Create %s with a handler function", entryFile),
		}
	}

	bundlers := []struct {
		name string
		new  func() (bundler.Bundler, error)
	}{
		{"tsx", func() (bundler.Bundler, error) { return bundler.NewTSXBundler() }},
		{"esbuild", func() (bundler.Bundler, error) { return bundler.NewESBuildBundler() }},
	}

	var lastErr error
	for _, b := range bundlers {
		bund, err := b.new()
		if err != nil {
			lastErr = err
			continue
		}

		output, err := bund.Build(ctx, sourceDir, entryFile)
		if err != nil {
			lastErr = err
			continue
		}

		if err := bund.Validate(output); err != nil {
			lastErr = err
			continue
		}

		logger.Infof("bundled with %s", b.name)
		return output, nil
	}

	return nil, &LocalBuildError{
		Code:    "build_failed",
		Message: "all bundlers failed",
		Cause:   lastErr,
		Fix:     "Install tsx: npm install -g tsx or esbuild: npm install -g esbuild",
	}
}

func buildBunSource(ctx context.Context, sourceDir string, m *manifest.FnManifest, logger Logger) ([]byte, error) {
	entryFile := "index.ts"
	if m.Entry != "" {
		entryFile = m.Entry
	}

	mainPath := filepath.Join(sourceDir, entryFile)
	if _, err := os.Stat(mainPath); err != nil {
		return nil, &LocalBuildError{
			Code:    "entrypoint_missing",
			Message: fmt.Sprintf("%s not found in %s", entryFile, sourceDir),
			Fix:     fmt.Sprintf("Create %s with a handler function", entryFile),
		}
	}

	bund, err := bundler.NewBunBundler()
	if err != nil {
		return nil, err
	}

	output, err := bund.Build(ctx, sourceDir, entryFile)
	if err != nil {
		return nil, err
	}

	logger.Infof("bundled with bun")
	return output, nil
}

func buildDenoSource(sourceDir string, m *manifest.FnManifest) ([]byte, error) {
	entryFile := "index.ts"
	if m.Entry != "" {
		entryFile = m.Entry
	}

	mainPath := filepath.Join(sourceDir, entryFile)
	if _, err := os.Stat(mainPath); err != nil {
		return nil, &LocalBuildError{
			Code:    "entrypoint_missing",
			Message: fmt.Sprintf("%s not found in %s", entryFile, sourceDir),
			Fix:     fmt.Sprintf("Create %s with a handler function", entryFile),
		}
	}

	return os.ReadFile(mainPath)
}

func buildNodeSource(ctx context.Context, sourceDir string, m *manifest.FnManifest, logger Logger) ([]byte, error) {
	return buildTypeScriptSource(ctx, sourceDir, m, logger)
}

func DetectFunction(cwd string) (string, string, error) {
	return manifest.DetectFunctionDir(cwd)
}

func IsLocalBuildSupported(runtime string) bool {
	supported := []string{"python-light", "python3.12", "python", "node22-typescript", "typescript", "bun", "deno", "node22"}
	for _, r := range supported {
		if r == runtime {
			return true
		}
	}
	return false
}

func GetLocalRegistryPath() string {
	if path := os.Getenv("FF_LOCAL_REGISTRY"); path != "" {
		return path
	}
	return filepath.Join(os.Getenv("HOME"), ".ff", "local-registry")
}

func EnsureLocalRegistry() error {
	path := GetLocalRegistryPath()
	return os.MkdirAll(path, 0755)
}

func PublishToLocalRegistry(fnPath, name, version string) (string, error) {
	if err := EnsureLocalRegistry(); err != nil {
		return "", err
	}

	registryPath := filepath.Join(GetLocalRegistryPath(), name, version+".fn")
	if err := os.MkdirAll(filepath.Dir(registryPath), 0755); err != nil {
		return "", err
	}

	data, err := os.ReadFile(fnPath)
	if err != nil {
		return "", err
	}

	if err := os.WriteFile(registryPath, data, 0600); err != nil {
		return "", err
	}

	return registryPath, nil
}

func ListLocalRegistry() ([]string, error) {
	basePath := GetLocalRegistryPath()
	entries, err := os.ReadDir(basePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var functions []string
	for _, e := range entries {
		if e.IsDir() {
			functions = append(functions, e.Name())
		}
	}
	return functions, nil
}

func IsSecretKey(key string) bool {
	secrets := []string{"password", "token", "key", "secret", "api_key", "apikey", "auth", "credential"}
	keyLower := strings.ToLower(key)
	for _, s := range secrets {
		if strings.Contains(keyLower, s) {
			return true
		}
	}
	return false
}

func RedactSecrets(env map[string]string) map[string]string {
	redacted := make(map[string]string)
	for k, v := range env {
		if IsSecretKey(k) {
			redacted[k] = "[REDACTED]"
		} else {
			redacted[k] = v
		}
	}
	return redacted
}
