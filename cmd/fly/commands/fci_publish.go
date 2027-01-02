package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

func NewFCIPublishCmd() *cobra.Command {
	var (
		artifact string
		sigFile  string
		yes      bool
	)
	cmd := &cobra.Command{
		Use:   "publish",
		Short: "Upload a signed .fci artifact to FunctionFly",
		Long: `Upload a signed implant artifact to the FunctionFly registry.

Reads <artifact> and <artifact>.sig, then POSTs them as a multipart upload
to <api>/api/capabilities. Requires an authenticated session
(run ` + "`ff login`" + ` first).`,
		Example: `  ff fci publish
  ff fci publish --artifact dist/my-crm.fci --yes`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if artifact == "" {
				artifact = filepath.Join("dist", defaultArtifactSlug()+".fci")
			}
			if sigFile == "" {
				sigFile = artifact + ".sig"
			}
			return runFCIPublish(artifact, sigFile, yes)
		},
	}
	cmd.Flags().StringVar(&artifact, "artifact", "", "Path to the .fci artifact (defaults to dist/<slug>.fci)")
	cmd.Flags().StringVar(&sigFile, "sig", "", "Path to the .sig file (defaults to <artifact>.sig)")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip publish confirmation prompt")
	return cmd
}

func runFCIPublish(artifact, sigFile string, skipConfirm bool) error {
	if _, err := os.Stat(artifact); err != nil {
		return fmt.Errorf("artifact %s not found — run `ff fci build` and `ff fci sign` first", artifact)
	}
	if _, err := os.Stat(sigFile); err != nil {
		return fmt.Errorf("signature %s not found — run `ff fci sign` first", sigFile)
	}

	manifest, err := loadFCIManifest(".")
	if err != nil {
		return fmt.Errorf("load implant.yaml: %w", err)
	}
	if manifest.ID == "" {
		return fmt.Errorf("implant.yaml is missing required field `id`")
	}

	if !skipConfirm && !YesMode && IsInteractive() && !WantJSON() {
		if !PromptConfirm(fmt.Sprintf("Publish %s@%s to %s?", manifest.ID, manifest.Version, APIURL()), true) {
			fmt.Println("Cancelled.")
			return nil
		}
	}

	// The token MUST resolve. The previous code read the plaintext-only
	// store (which never consults the OS keychain), so a keyring-
	// authenticated user got token == "" here and the upload went out
	// WITHOUT an Authorization header — an unauthenticated request that
	// the platform would have to reject, or worse, accept.
	creds, err := requireAuth()
	if err != nil {
		return err
	}
	token := creds.Token
	if token == "" {
		return fmt.Errorf("no session token available — run 'ff login' first")
	}

	artBody, err := os.ReadFile(artifact)
	if err != nil {
		return fmt.Errorf("read artifact: %w", err)
	}
	sigBody, err := os.ReadFile(sigFile)
	if err != nil {
		return fmt.Errorf("read signature: %w", err)
	}

	base, err := apiBaseURL()
	if err != nil {
		return err
	}
	endpoint := strings.TrimRight(base, "/") + "/v1/capability-uploads"
	req, err := newMultipartUpload(endpoint, manifest, artBody, sigBody, token)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("upload: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("publish failed (%d): %s", resp.StatusCode, string(body))
	}

	if WantJSON() {
		var pretty map[string]any
		if err := json.Unmarshal(body, &pretty); err == nil {
			out, _ := json.MarshalIndent(pretty, "", "  ")
			fmt.Println(string(out))
			return nil
		}
		fmt.Println(string(body))
		return nil
	}

	fmt.Printf("✅ Published %s@%s\n", manifest.ID, manifest.Version)
	fmt.Printf("   url:   %s\n", endpoint)
	if len(body) > 0 {
		fmt.Printf("   resp:  %s\n", strings.TrimSpace(string(body)))
	}
	return nil
}

func newMultipartUpload(endpoint string, manifest *fciManifest, artifact, sig []byte, token string) (*http.Request, error) {
	body := &bytes.Buffer{}
	w := multipart.NewWriter(body)

	if err := w.WriteField("id", manifest.ID); err != nil {
		return nil, err
	}
	if err := w.WriteField("version", manifest.Version); err != nil {
		return nil, err
	}
	if err := w.WriteField("category", manifest.Category); err != nil {
		return nil, err
	}
	if err := w.WriteField("implements", strings.Join(manifest.Implements, ",")); err != nil {
		return nil, err
	}

	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", `form-data; name="artifact"; filename="implant.fci"`)
	hdr.Set("Content-Type", "application/octet-stream")
	fw, err := w.CreatePart(hdr)
	if err != nil {
		return nil, err
	}
	if _, err := fw.Write(artifact); err != nil {
		return nil, err
	}

	sigHdr := make(textproto.MIMEHeader)
	sigHdr.Set("Content-Disposition", `form-data; name="signature"; filename="implant.sig"`)
	sigHdr.Set("Content-Type", "text/plain")
	sw, err := w.CreatePart(sigHdr)
	if err != nil {
		return nil, err
	}
	if _, err := sw.Write(sig); err != nil {
		return nil, err
	}

	if err := w.Close(); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(context.Background(), "POST", endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	// The token is guaranteed non-empty by the caller, so the header is
	// always set. A request without it would be rejected by the platform
	// — or, worse, would not be attributed to the publisher.
	req.Header.Set("Authorization", "Bearer "+token)
	return req, nil
}
