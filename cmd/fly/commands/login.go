package commands

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/tui"
)

func contains(s, sub string) bool { return strings.Contains(s, sub) }

// authServer is a reusable local HTTP server for OAuth callback handling.
// It tracks the CSRF `state` value issued in runBrowserOAuth and validates
// that the auth site echoes it back on the redirect. See handleCallback.
type authServer struct {
	listener     net.Listener
	mux          *http.ServeMux
	server       *http.Server
	tokenCh      chan string
	refreshCh    chan string
	errCh        chan error
	expectedCSRF string // populated by SetState before the redirect
}

// SetState records the CSRF state value the auth site must echo back on
// the callback. Must be called before the browser is redirected.
func (as *authServer) SetState(state string) { as.expectedCSRF = state }

// newAuthServer creates a local TCP listener and starts an HTTP server that
// receives the auth token directly in the callback query string. The auth
// site redirects the browser to the callback with ?token=...&state=... once
// the user completes the OAuth dance; no separate token-exchange round-trip
// is needed. State is validated against the value set by SetState.
func newAuthServer() (*authServer, error) {
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("could not start callback server: %w", err)
	}
	mux := http.NewServeMux()
	as := &authServer{
		listener: listener,
		mux:      mux,
		server: &http.Server{
			Handler:           mux,
			ReadHeaderTimeout: 30 * time.Second,
			ReadTimeout:       60 * time.Second,
			WriteTimeout:      60 * time.Second,
			IdleTimeout:       120 * time.Second,
		},
		tokenCh:   make(chan string, 1),
		refreshCh: make(chan string, 1),
		errCh:     make(chan error, 1),
	}

	as.mux.HandleFunc("/callback", as.handleCallback)
	go func() {
		if err := as.server.Serve(as.listener); err != nil && err != http.ErrServerClosed {
			as.errCh <- err
		}
	}()

	return as, nil
}

func (as *authServer) handleCallback(w http.ResponseWriter, r *http.Request) {
	if errMsg := r.URL.Query().Get("error_description"); errMsg != "" {
		http.Error(w, "Authorization failed: "+errMsg, http.StatusBadRequest)
		as.errCh <- fmt.Errorf("authorization failed: %s", errMsg)
		return
	}
	if errMsg := r.URL.Query().Get("error"); errMsg != "" {
		http.Error(w, "Authorization failed: "+errMsg, http.StatusBadRequest)
		as.errCh <- fmt.Errorf("authorization failed: %s", errMsg)
		return
	}

	// CSRF protection: every callback must echo the state we generated.
	// We use constant-time comparison to avoid leaking the expected value.
	gotState := r.URL.Query().Get("state")
	if as.expectedCSRF == "" {
		http.Error(w, "Authorization failed: callback received before CSRF state was configured", http.StatusBadRequest)
		as.errCh <- fmt.Errorf("authorization failed: callback arrived without an established CSRF state")
		return
	}
	if gotState == "" {
		http.Error(w, "Authorization failed: missing state parameter (possible CSRF)", http.StatusBadRequest)
		as.errCh <- fmt.Errorf("authorization failed: missing state parameter (possible CSRF)")
		return
	}
	if subtle.ConstantTimeCompare([]byte(gotState), []byte(as.expectedCSRF)) != 1 {
		http.Error(w, "Authorization failed: state mismatch (possible CSRF)", http.StatusBadRequest)
		as.errCh <- fmt.Errorf("authorization failed: state mismatch (possible CSRF)")
		return
	}

	token := r.URL.Query().Get("token")
	if token == "" {
		http.Error(w, "Authorization failed: no token received", http.StatusBadRequest)
		as.errCh <- fmt.Errorf("authorization failed: no token received")
		return
	}

	w.Header().Set("Content-Type", "text/html")
	namespace := os.Getenv("FF_CLI_NAMESPACE")
	if namespace == "" {
		namespace = "fx://<your-username>/*"
	}
	fmt.Fprint(w, `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<style>
body{font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;background:#0f172a;color:#e2e8f0;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0}
.card{background:#1e293b;border-radius:12px;padding:40px;max-width:420px;width:90%;text-align:center;box-shadow:0 25px 50px rgba(0,0,0,.5)}
h2{color:#4ade80;margin:0 0 8px;font-size:28px}
p{color:#94a3b8;margin:0 0 24px;line-height:1.6}
.code{background:#0f172a;border-radius:8px;padding:16px;font-family:'SF Mono',Monaco,monospace;font-size:14px;color:#7dd3fc;word-break:break-all;margin:16px 0}
small{color:#64748b;display:block;margin-top:20px}
</style>
</head>
<body>
<div class="card">
<h2>✅ Authentication successful!</h2>
<p>Your CLI session is ready.</p>
<div class="code">`+namespace+`</div>
<small>Run <code style="color:#7dd3fc">ff whoami</code> to verify your session.</small>
</div>
</body>
</html>`)
	// The API's loopback callback also hands back a refresh token. Deliver it
	// before the access token so it is always available once WaitForCallback
	// returns (the access token is what resolves that wait).
	select {
	case as.refreshCh <- r.URL.Query().Get("refresh_token"):
	default:
	}
	as.tokenCh <- token
}

// RefreshToken returns the refresh token received on the callback, if any.
// Call after WaitForCallback has returned.
func (as *authServer) RefreshToken() string {
	select {
	case rt := <-as.refreshCh:
		return rt
	default:
		return ""
	}
}

func (as *authServer) Port() int {
	return as.listener.Addr().(*net.TCPAddr).Port
}

func (as *authServer) WaitForCallback(ctx context.Context) (string, error) {
	select {
	case code := <-as.tokenCh:
		as.shutdown()
		return code, nil
	case err := <-as.errCh:
		_ = as.Close()
		return "", err
	case <-ctx.Done():
		_ = as.Close()
		return "", ctx.Err()
	}
}

func (as *authServer) Close() error {
	return as.server.Close()
}

// shutdown stops the callback server gracefully so the in-flight success
// response is flushed to the browser before the connection is closed.
func (as *authServer) shutdown() {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := as.server.Shutdown(shutdownCtx); err != nil {
		_ = as.Close()
	}
}

// generateState creates a cryptographically random state string for CSRF
// protection on the local OAuth callback. The value is embedded in the
// redirect_uri and verified when the browser returns, so an attacker who
// tricks the user into opening a malicious callback URL can't substitute
// their own token.
func generateState() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("could not generate OAuth state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// authChoice values drive the login form's main Select.
const (
	authChoiceBrowser = "browser"
	authChoiceManual  = "manual"
)

func NewLoginCmd() *cobra.Command {
	var provider string
	var noBrowser bool
	var nonInteractive bool
	var token string

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate with FunctionFly",
		Long: "Authenticate with FunctionFly.\n\n" +
			"Interactive mode shows a menu to either open the browser for OAuth or paste a CLI access token. " +
			"Non-interactive mode defaults to OAuth and prints the auth URL; set FF_TOKEN to use a token directly.",
		Example: `  ff login
  ff login --provider github
  ff login --no-browser
  FF_TOKEN=ff_xxx ff login --no-interactive`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runLogin(provider, noBrowser, nonInteractive, token)
		},
	}
	cmd.Flags().StringVar(&provider, "provider", "github", "OAuth provider (github, google)")
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "Print the auth URL instead of opening a browser")
	cmd.Flags().BoolVar(&nonInteractive, "no-interactive", false, "Fail without prompting in non-interactive environments")
	cmd.Flags().StringVar(&token, "token", "", "Use a CLI access token directly (or set FF_TOKEN)")
	return cmd
}

// runLogin implements the Resend-style clack login flow.
//
// Interactive mode shows a huh form with a Note card and a Select offering:
//   - "Open functionfly.com/login in browser" (default, browser OAuth; the
//     auth site redirects to the local callback with the token and CSRF state)
//   - "Enter an access token manually"
//
// Non-interactive mode bypasses the form: if FF_TOKEN / --token is set it is
// validated and saved; otherwise the OAuth URL is printed and the user is
// expected to complete the flow manually.
func runLogin(provider string, noBrowser bool, nonInteractive bool, tokenFlag string) error {
	// --no-input: only allow token-based login (env or flag). Anything
	// that would normally prompt the user fails with ErrNoInput so CI
	// callers get a deterministic, machine-readable error.
	if NoInputMode {
		if tokenFlag == "" {
			tokenFlag = os.Getenv("FF_TOKEN")
		}
		if tokenFlag == "" {
			return ErrNoInput
		}
		return completeManualToken(provider, tokenFlag)
	}

	// Token env / flag short-circuit (works in both interactive and non-interactive).
	// Run this BEFORE the non-interactive env-var check so a --token flag
	// is honoured even when FF_TOKEN is not set in the environment.
	if tokenFlag == "" {
		tokenFlag = os.Getenv("FF_TOKEN")
	}
	if tokenFlag != "" {
		return completeManualToken(provider, tokenFlag)
	}

	if nonInteractive && !IsInteractive() {
		if err := checkAuthEnvVars(); err != nil {
			return err
		}
	}

	// Non-interactive: skip the form, default to OAuth + print URL.
	if nonInteractive || !IsInteractive() {
		return runBrowserOAuth(provider, noBrowser)
	}

	// Interactive: Resend-style clack form.
	choice, err := promptAuthChoice()
	if err != nil {
		return err
	}
	switch choice {
	case authChoiceManual:
		tok, err := promptToken()
		if err != nil {
			return err
		}
		return completeManualToken(provider, tok)
	default:
		return runBrowserOAuth(provider, noBrowser)
	}
}

// promptAuthChoice renders the clack-style authentication card and returns the user's selection.
func promptAuthChoice() (string, error) {
	if NoInputMode {
		return "", ErrNoInput
	}
	authSite := resolveAuthSiteURL()
	var choice string
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewNote().
				Title("FunctionFly Authentication").
				Description(fmt.Sprintf("Use a CLI access token for full access to every ff command.\n"+
					"Create or copy one from %s/api-keys.\n", authSite)),
			huh.NewSelect[string]().
				Title("How would you like to authenticate?").
				Options(
					huh.NewOption(fmt.Sprintf("Open %s/login in browser", authSite), authChoiceBrowser).Selected(true),
					huh.NewOption("Enter an access token manually", authChoiceManual),
				).
				Filtering(false).
				Value(&choice),
		),
	).WithTheme(loginTheme())
	if err := form.Run(); err != nil {
		return "", err
	}
	return choice, nil
}

// promptToken renders a masked input for a CLI access token and returns the value.
func promptToken() (string, error) {
	if NoInputMode {
		return "", ErrNoInput
	}
	authSite := resolveAuthSiteURL()
	var token string
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Paste your CLI access token").
				Description(fmt.Sprintf("Find or generate one at %s/api-keys", authSite)).
				EchoMode(huh.EchoModePassword).
				Value(&token).
				Validate(validatePastedToken),
		),
	).WithTheme(loginTheme())
	if err := form.Run(); err != nil {
		return "", err
	}
	return strings.TrimSpace(token), nil
}

// loginTheme returns the cyberpunk huh theme for login forms, honouring
// the NO_COLOR / FF_NO_COLOR / TERM=dumb conventions.
func loginTheme() *huh.Theme {
	if !IsColorTerminal() {
		return huh.ThemeBase()
	}
	return cyberpunkTheme()
}

// cyberpunkTheme builds a huh theme from the shared neon palette: matrix
// green selections, hot-pink cursors, cyan descriptions.
func cyberpunkTheme() *huh.Theme {
	t := huh.ThemeBase()

	t.Focused.Base = t.Focused.Base.Foreground(tui.ColorText)
	t.Focused.Title = t.Focused.Title.Foreground(tui.ColorNeon).Bold(true)
	t.Focused.Description = t.Focused.Description.Foreground(tui.ColorDim)
	t.Focused.SelectSelector = t.Focused.SelectSelector.Foreground(tui.ColorMagenta).Bold(true)
	t.Focused.Option = t.Focused.Option.Foreground(tui.ColorText)
	t.Focused.NextIndicator = t.Focused.NextIndicator.Foreground(tui.ColorMagenta)
	t.Focused.PrevIndicator = t.Focused.PrevIndicator.Foreground(tui.ColorMagenta)
	t.Focused.MultiSelectSelector = t.Focused.MultiSelectSelector.Foreground(tui.ColorMagenta).Bold(true)
	t.Focused.SelectedOption = t.Focused.SelectedOption.Foreground(tui.ColorNeon).Bold(true)
	t.Focused.UnselectedOption = t.Focused.UnselectedOption.Foreground(tui.ColorDim)
	t.Focused.TextInput.Cursor = t.Focused.TextInput.Cursor.Foreground(tui.ColorMagenta)
	t.Focused.TextInput.Placeholder = t.Focused.TextInput.Placeholder.Foreground(tui.ColorFaint)
	t.Focused.TextInput.Prompt = t.Focused.TextInput.Prompt.Foreground(tui.ColorNeon)
	t.Focused.NoteTitle = t.Focused.NoteTitle.Foreground(tui.ColorNeon).Bold(true)

	t.Group.Title = t.Group.Title.Foreground(tui.ColorDim)
	t.Group.Description = t.Group.Description.Foreground(tui.ColorDim)

	return t
}

// minAccessTokenLen is the minimum plausible CLI access token length. Most
// FunctionFly tokens are 100+ characters; anything under 8 is almost
// certainly a paste error.
const minAccessTokenLen = 8

// validatePastedToken enforces non-empty + minimum length on a pasted token.
// It is exported via the huh form's Validate hook and reused by any code path
// that accepts a token (flag, env var, or interactive prompt).
func validatePastedToken(s string) error {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return fmt.Errorf("token cannot be empty")
	}
	if len(trimmed) < minAccessTokenLen {
		return fmt.Errorf("token is too short (got %d chars, need at least %d) — paste the full token from %s/api-keys",
			len(trimmed), minAccessTokenLen, resolveAuthSiteURL())
	}
	return nil
}

// completeManualToken validates a user-supplied token against the API and
// persists the resulting credentials. Provider is recorded as "token" so
// `ff whoami` reflects how the session was obtained.
func completeManualToken(provider, token string) error {
	if err := validatePastedToken(token); err != nil {
		return err
	}
	if !allowTokenValidation() {
		return fmt.Errorf("too many failed token validations; wait a minute and try again")
	}
	client, err := NewAPIClientWithToken(token)
	if err != nil {
		return err
	}
	var user struct {
		ID        string `json:"id"`
		Username  string `json:"username"`
		Email     string `json:"email"`
		Provider  string `json:"provider"`
		Avatar    string `json:"avatar"`
		AvatarURL string `json:"avatar_url"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := client.Get("/v1/users/me", &user); err != nil {
		recordTokenValidationFailure()
		return fmt.Errorf("token rejected by API: %w", err)
	}
	username := user.Username
	if username == "" {
		username = "unknown"
	}
	providerLabel := "token"
	if provider != "" && provider != "github" {
		providerLabel = provider
	}
	creds := &Credentials{
		Version:   "1.0.0",
		User:      UserInfo{ID: user.ID, Username: username, Email: user.Email, Provider: providerLabel, AvatarURL: firstNonEmpty(user.Avatar, user.AvatarURL)},
		Token:     token,
		TokenType: "Bearer",
		ExpiresAt: resolveTokenExpiry(token, user.ExpiresAt),
		CreatedAt: time.Now(),
	}
	if err := SaveCredentials(creds); err != nil {
		return fmt.Errorf("could not save credentials: %w", err)
	}
	printLoginSuccess(username, user.Email, providerLabel, creds.ExpiresAt)
	return nil
}

// runBrowserOAuth runs the browser-based OAuth flow against the API.
//
// The auth site (auth.functionfly.com) performs the actual GitHub/Google OAuth
// dance and then redirects the browser to the local callback with ?token=...
// in the query string. We don't run a separate code-for-token exchange — the
// auth site hands the token to us directly.
func runBrowserOAuth(provider string, noBrowser bool) error {
	baseURL, err := resolveBaseURL()
	if err != nil {
		return err
	}

	authSrv, err := newAuthServer()
	if err != nil {
		return err
	}
	defer authSrv.Close()

	state, err := generateState()
	if err != nil {
		return err
	}
	authSrv.SetState(state)
	// Embed the state in the redirect_uri's query string so the auth site
	// preserves it on the way back; the callback handler validates it via
	// constant-time compare in handleCallback.
	callbackURL := fmt.Sprintf("http://127.0.0.1:%d/callback?state=%s", authSrv.Port(), url.QueryEscape(state))

	authURL, err := getOAuthURLFromAPI(baseURL, provider, callbackURL)
	if err != nil {
		return fmt.Errorf("get OAuth URL: %w", err)
	}

	if noBrowser {
		fmt.Printf("🔐 Open this URL in your browser to authenticate with %s:\n%s\n", provider, authURL)
	} else if IsInteractive() {
		authSite := resolveAuthSiteURL()
		fmt.Printf("🔐 Opening %s/login in your browser (provider: %s)...\n", authSite, provider)
		if err := openBrowser(authURL); err != nil {
			fmt.Printf("Could not open browser automatically: %v\nOpen this URL manually:\n%s\n\n", err, authURL)
		}
	} else {
		fmt.Printf("🔐 Open this URL in your browser to authenticate with %s:\n%s\n", provider, authURL)
	}
	fmt.Printf("Waiting for authentication (Ctrl+C to cancel)...\n")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	// State validation happens inside handleCallback before the token is
	// forwarded to tokenCh; any CSRF mismatch surfaces as an error here.
	token, err := authSrv.WaitForCallback(ctx)
	if err != nil {
		return err
	}

	refreshToken := authSrv.RefreshToken()

	var userResp struct {
		ID        string `json:"id"`
		Username  string `json:"username"`
		Email     string `json:"email"`
		Provider  string `json:"provider"`
		Avatar    string `json:"avatar"`
		AvatarURL string `json:"avatar_url"`
		ExpiresAt string `json:"expires_at"`
	}
	client, err := NewAPIClientWithToken(token)
	if err != nil {
		return err
	}
	if err := client.Get("/v1/users/me", &userResp); err != nil {
		fmt.Printf("⚠️  Could not fetch user info: %v\n", err)
	}
	username := userResp.Username
	if username == "" {
		username = "unknown"
	}

	expiresAt := resolveTokenExpiry(token, userResp.ExpiresAt)
	creds := &Credentials{
		Version:      "1.0.0",
		User:         UserInfo{ID: userResp.ID, Username: username, Email: userResp.Email, Provider: provider, AvatarURL: firstNonEmpty(userResp.Avatar, userResp.AvatarURL)},
		Token:        token,
		TokenType:    "Bearer",
		RefreshToken: refreshToken,
		ExpiresAt:    expiresAt,
		CreatedAt:    time.Now(),
	}
	if err := SaveCredentials(creds); err != nil {
		return fmt.Errorf("could not save credentials: %w", err)
	}
	printLoginSuccess(username, userResp.Email, provider, expiresAt)
	return nil
}

// joinNonEmpty prefixes v with label when v is not empty.
func joinNonEmpty(label, v string) string {
	if v == "" {
		return ""
	}
	return tui.Dim(label) + tui.Text(v)
}

// nonEmpty filters out empty strings.
func nonEmpty(strs []string) []string {
	out := make([]string, 0, len(strs))
	for _, s := range strs {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func printLoginSuccess(username, email, provider string, expiresAt time.Time) {
	if username == "" {
		username = "unknown"
	}
	daysLeft := int(time.Until(expiresAt).Hours() / 24)
	fmt.Println()
	fmt.Println(tui.Box("ACCESS GRANTED", strings.Join(nonEmpty([]string{
		tui.Neon("operator:  ") + tui.Text(username),
		joinNonEmpty("email:     ", email),
		tui.Dim("provider:  ") + tui.Text(provider),
		tui.Dim("session:   ") + tui.Cyan(fmt.Sprintf("%dd remaining", daysLeft)),
		tui.Dim("namespace: ") + tui.Magenta("fx://"+username+"/*"),
	}), "\n")))
}

// getOAuthURLFromAPI calls GET /auth/oauth/url?provider=...&redirect_uri=...
// and returns the auth-site URL the browser should be opened to. The API
// constructs the auth.site/login URL with the right OAuth parameters baked
// in and hands it back in {"url": "..."}.
//
// It includes retry logic with exponential backoff for transient network
// errors. The endpoint is GET-only; POST is rejected with 405 and falls
// through to the public function-routing handler as if the path were an app
// slug — that's the "Invalid app slug" symptom the original bug surfaced.
func getOAuthURLFromAPI(baseURL, provider, redirectURI string) (string, error) {
	q := url.Values{}
	q.Set("provider", provider)
	if redirectURI != "" {
		q.Set("redirect_uri", redirectURI)
	}
	endpoint := baseURL + "/auth/oauth/url?" + q.Encode()

	const maxRetries = 3
	const timeout = 20 * time.Second

	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			delay := time.Duration(attempt) * 500 * time.Millisecond
			time.Sleep(delay)
		}

		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, endpoint, nil)
		if err != nil {
			return "", err
		}

		client := &http.Client{Timeout: timeout}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			if strings.Contains(err.Error(), "TLS handshake timeout") {
				continue
			}
			return "", fmt.Errorf("%w\n   → Check your internet connection and try again", err)
		}

		if resp.StatusCode >= 500 || resp.StatusCode == 429 {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			lastErr = fmt.Errorf("API returned %d: %s", resp.StatusCode, string(body))
			_ = resp.Body.Close()
			continue
		}

		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if readErr != nil {
			return "", readErr
		}

		if resp.StatusCode != http.StatusOK {
			msg := strings.TrimSpace(string(body))
			if msg == "" {
				return "", fmt.Errorf("API returned %d", resp.StatusCode)
			}
			return "", fmt.Errorf("API returned %d: %s", resp.StatusCode, msg)
		}

		var out struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			return "", fmt.Errorf("invalid OAuth URL response: %w", err)
		}
		if out.URL == "" {
			return "", fmt.Errorf("API returned empty OAuth URL")
		}
		return out.URL, nil
	}

	if lastErr != nil && strings.Contains(lastErr.Error(), "TLS handshake timeout") {
		return "", fmt.Errorf("TLS handshake timeout after %d attempts\n   → The API server may be temporarily unavailable or your network connection is slow\n   → Please check your internet connection and try again", maxRetries+1)
	}
	if lastErr != nil {
		return "", fmt.Errorf("%w\n   → Check your internet connection and try again", lastErr)
	}
	return "", fmt.Errorf("API request failed after %d attempts", maxRetries+1)
}

// checkAuthEnvVars validates that required env vars are set in non-interactive mode.
// Returns an error if FF_TOKEN is not set, guiding the user to use token-based auth.
func checkAuthEnvVars() error {
	if os.Getenv("FF_TOKEN") != "" {
		return nil
	}
	return fmt.Errorf("not logged in and no FF_TOKEN set\n   → Set FF_TOKEN or run ff login interactively")
}

// tokenValidationWindow tracks the timestamps of recent token validation
// failures so the CLI can back off a runaway paste / brute-force attempt.
type tokenValidationWindow struct {
	mu        sync.Mutex
	failures  []time.Time
	maxRecent int
	window    time.Duration
}

var tokenRateLimit = &tokenValidationWindow{
	maxRecent: 5,
	window:    time.Minute,
}

// allowTokenValidation reports whether a new token validation is allowed.
func allowTokenValidation() bool {
	tokenRateLimit.mu.Lock()
	defer tokenRateLimit.mu.Unlock()
	cutoff := time.Now().Add(-tokenRateLimit.window)
	recent := tokenRateLimit.failures[:0]
	for _, t := range tokenRateLimit.failures {
		if t.After(cutoff) {
			recent = append(recent, t)
		}
	}
	tokenRateLimit.failures = recent
	return len(recent) < tokenRateLimit.maxRecent
}

// recordTokenValidationFailure records one failed token validation attempt.
func recordTokenValidationFailure() {
	tokenRateLimit.mu.Lock()
	defer tokenRateLimit.mu.Unlock()
	tokenRateLimit.failures = append(tokenRateLimit.failures, time.Now())
}
