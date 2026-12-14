package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/version"
)

// The maximum request body `ff api` will send, and the maximum response it
// will read. A body larger than the limit is refused rather than streamed:
// the escape hatch exists for a human at a terminal, and a terminal response
// of unbounded size is a denial of service on the operator's own screen.
const (
	apiRawMaxBody     = 1 << 20 // 1 MiB
	apiRawMaxResponse = 10 << 20
)

// NewAPICommand creates `ff api` — a raw HTTP escape hatch onto the
// FunctionFly API.
//
// WHY THIS EXISTS
// ---------------
// The orchestrator registers roughly three thousand routes, and most of the
// clusters are behind server-side feature flags that are DEFAULT OFF
// (CLOUD_AGENTS_ENABLED, FSMP_ENABLED, INBOX_ENABLED,
// CAPABILITY_IMPLANTS_ENABLED, EVENT_SYSTEM_ENABLED, TOKENFABRIC_ENABLED,
// AUTHZ_V2_ENABLED, CONNECTORS_ENABLED, LIVING_HUB_ENABLED,
// FUNCTION_DNA_ENABLED, AGENT_WORKGRAPH_ENABLED, VERIFICATION_ENABLED,
// TRUST_ENGINE_MODE).
//
// Shipping a first-class command for every one of those routes would be
// wrong twice over: most of them would be commands that answer "this feature
// is not enabled" on a stock deployment, and every one of them would be a
// route the CLI has to keep in step with the platform forever.
//
// So the coverage is provided by an escape hatch instead: any route the
// orchestrator serves is reachable, and a CI gate (scripts/check-platform-routes.py)
// proves that every route the CLI DOES call exists on the platform. The
// escape hatch is not a substitute for that gate — it is the reason the gate
// is enough.
//
// WHAT IT REFUSES
// ---------------
// This command attaches the session's bearer token to the request. It is
// therefore held to the same rules as every other authenticated command:
//
//   - The path must be RELATIVE. An absolute URL is refused, because an
//     absolute URL is a request to a DIFFERENT HOST — and the token would
//     ride to it.
//   - The Authorization header cannot be overridden. A caller-supplied
//     Authorization header is a way to send the token (or something else)
//     somewhere the CLI did not intend.
//   - The base URL goes through the same TLS guard as every other command,
//     so the token is never sent in cleartext to a remote host.
func NewAPICommand() *cobra.Command {
	var body string
	var bodyFile string
	var query []string
	var headers []string
	var asJSON bool
	var rawOutput bool

	cmd := &cobra.Command{
		Use:   "api <METHOD> <PATH>",
		Short: "Call any FunctionFly API route",
		Long: `Call any route the FunctionFly API serves.

This is a raw escape hatch: the method and path go to the API as given, with
your session token attached. Use it for routes that do not have a dedicated
command.

The path must be relative and start with a slash. An absolute URL is refused:
it names a different host, and your session token would ride to it.

  ff api GET /v1/functions
  ff api GET /v1/monitoring/health
  ff api POST /v1/functions/test --body '{"input":"hello"}'
  ff api GET '/v1/functions?limit=10' --query 'limit=10'
  ff api GET /v1/capabilities/updates --header 'X-Trace: 1'

The response is printed as-is. With --json it is pretty-printed and the
status code is reported on stderr, so a pipeline can read the body without
the status line mixed in.

The exit code is 0 for a 2xx response and 1 for anything else, so a script
can gate on it.`,
		Example: "  ff api GET /v1/functions\n  ff api GET /v1/monitoring/health\n  ff api POST /v1/functions/test --body '{\"input\":\"hi\"}'\n  ff api GET /v1/functions --query 'limit=10' --json",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			method := strings.ToUpper(args[0])
			path := args[1]
			return runAPIRaw(cmd, method, path, body, bodyFile, query, headers, asJSON, rawOutput)
		},
	}

	cmd.Flags().StringVar(&body, "body", "", "Request body as a string (JSON)")
	cmd.Flags().StringVar(&bodyFile, "body-file", "", "Read the request body from a file")
	cmd.Flags().StringArrayVar(&query, "query", nil, "Query parameter as key=value (repeatable)")
	cmd.Flags().StringArrayVar(&headers, "header", nil, "Extra request header as 'Name: value' (repeatable)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Pretty-print the response as JSON")
	cmd.Flags().BoolVar(&rawOutput, "raw", false, "Print only the response body, with no status line")

	return cmd
}

// runAPIRaw performs the raw request.
func runAPIRaw(cmd *cobra.Command, method, path, body, bodyFile string, query, headers []string, asJSON, rawOutput bool) error {
	if body != "" && bodyFile != "" {
		return fmt.Errorf("--body and --body-file are mutually exclusive")
	}

	payload, err := readAPIRawBody(body, bodyFile)
	if err != nil {
		return err
	}

	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	fullPath, err := buildAPIRawPath(path, query)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(cmd.Context(), method, client.BaseURL+fullPath, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("could not build the request: %w", err)
	}
	if len(payload) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}

	// The session token and the User-Agent are attached HERE, not by
	// APIClient.do: this command sends the request itself so it can report
	// the raw status code and body, which APIClient.do does not expose.
	if client.Token != "" {
		req.Header.Set("Authorization", "Bearer "+client.Token)
	}
	req.Header.Set("User-Agent", "ff-cli/"+version.Short())

	extra, err := parseAPIRawHeaders(headers)
	if err != nil {
		return err
	}
	for name, value := range extra {
		req.Header.Set(name, value)
	}

	resp, err := client.client.Do(req)
	if err != nil {
		return NewCLIError(err, ExitCodeNetworkError, fmt.Sprintf("request failed: %v", err))
	}
	defer resp.Body.Close()

	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, apiRawMaxResponse))
	if err != nil {
		return NewCLIError(err, ExitCodeNetworkError, fmt.Sprintf("could not read the response: %v", err))
	}

	// The status line goes to stderr when the body is the payload, so a
	// pipeline reading stdout gets clean JSON.
	if !rawOutput {
		fmt.Fprintf(cmd.ErrOrStderr(), "HTTP %d\n", resp.StatusCode)
	}

	if asJSON {
		var parsed interface{}
		if err := json.Unmarshal(responseBody, &parsed); err != nil {
			// Not JSON: print it unchanged rather than failing — the route
			// may legitimately answer with text.
			fmt.Fprint(cmd.OutOrStdout(), string(responseBody))
		} else {
			pretty, err := json.MarshalIndent(parsed, "", "  ")
			if err != nil {
				return fmt.Errorf("could not format the response: %w", err)
			}
			fmt.Fprintln(cmd.OutOrStdout(), string(pretty))
		}
	} else {
		fmt.Fprint(cmd.OutOrStdout(), string(responseBody))
		if len(responseBody) > 0 && !strings.HasSuffix(string(responseBody), "\n") {
			fmt.Fprintln(cmd.OutOrStdout())
		}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return NewCLIError(nil, ExitCodeGeneralError, fmt.Sprintf("the API answered HTTP %d", resp.StatusCode))
	}
	return nil
}

// readAPIRawBody reads the request body from the flag or the file.
func readAPIRawBody(body, bodyFile string) ([]byte, error) {
	if bodyFile != "" {
		data, err := readLimitedFile(bodyFile, apiRawMaxBody)
		if err != nil {
			return nil, err
		}
		return data, nil
	}
	if body == "" {
		return nil, nil
	}
	if len(body) > apiRawMaxBody {
		return nil, fmt.Errorf("the request body is %d bytes; the limit is %d", len(body), apiRawMaxBody)
	}
	return []byte(body), nil
}

// readLimitedFile reads at most limit bytes from a file.
//
// A file larger than the limit is an error, not a truncation: a truncated
// JSON body would be sent to the API as a malformed request, and the
// operator would be told the API refused it for no visible reason.
func readLimitedFile(path string, limit int) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("could not read the body file: %w", err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("the body file %s is a directory", path)
	}
	if info.Size() > int64(limit) {
		return nil, fmt.Errorf("the body file %s is %d bytes; the limit is %d", path, info.Size(), limit)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("could not read the body file: %w", err)
	}
	return data, nil
}

// buildAPIRawPath validates the path and appends the query parameters.
//
// The path MUST be relative. An absolute URL names a different host, and the
// bearer token rides along — so it is refused rather than followed. The
// protocol-relative form ("//host/path") is the same escape in different
// clothing and is refused too.
func buildAPIRawPath(path string, query []string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("the path must not be empty")
	}
	if strings.ContainsAny(path, "\r\n") {
		return "", fmt.Errorf("invalid path: control characters are not allowed")
	}
	if strings.Contains(path, "://") {
		return "", fmt.Errorf("the path must be relative (a path like %q names another host, and your session token would ride to it)", path)
	}
	if strings.HasPrefix(path, "//") {
		return "", fmt.Errorf("the path must be relative (a path like %q names another host, and your session token would ride to it)", path)
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	if len(query) == 0 {
		return path, nil
	}

	values, err := url.ParseQuery("")
	if err != nil {
		return "", err
	}
	for _, pair := range query {
		key, value, found := strings.Cut(pair, "=")
		if !found {
			return "", fmt.Errorf("invalid --query %q: expected key=value", pair)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return "", fmt.Errorf("invalid --query %q: the key must not be empty", pair)
		}
		values.Add(key, value)
	}
	return path + "?" + values.Encode(), nil
}

// parseAPIRawHeaders parses the --header flags.
//
// The Authorization header is refused: the CLI attaches the session token
// itself, and a caller-supplied Authorization header is a way to send
// something else — or the token — somewhere the CLI did not intend.
func parseAPIRawHeaders(headers []string) (map[string]string, error) {
	out := map[string]string{}
	for _, h := range headers {
		name, value, found := strings.Cut(h, ":")
		if !found {
			return nil, fmt.Errorf("invalid --header %q: expected 'Name: value'", h)
		}
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, fmt.Errorf("invalid --header %q: the name must not be empty", h)
		}
		if strings.EqualFold(name, "Authorization") {
			return nil, fmt.Errorf("the Authorization header cannot be overridden: the CLI attaches your session token itself")
		}
		out[name] = strings.TrimSpace(value)
	}
	return out, nil
}
