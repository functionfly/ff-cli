package commands

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// IsInteractive returns true if stdin is a real terminal that can be read from.
// Returns false when stdin is a pipe, file, /dev/null, or closed — in those
// cases calling Prompt* would block forever or read EOF and return empty.
func IsInteractive() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	if (fi.Mode() & os.ModeCharDevice) == 0 {
		return false
	}
	if runtime.GOOS != "windows" {
		// /dev/null is a character device on Unix but has no controlling
		// terminal. Opening /dev/tty is the canonical way to confirm a
		// real interactive session.
		f, err := os.Open("/dev/tty")
		if err != nil {
			return false
		}
		_ = f.Close()
	}
	return true
}

// IsColorTerminal returns true if stdout supports ANSI color codes and the
// user has not requested a colorless output via NO_COLOR, --no-color, or
// TERM=dumb. See https://no-color.org for the convention.
func IsColorTerminal() bool {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("NO_COLOR"))); v != "" && v != "0" && v != "false" {
		return false
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("FF_NO_COLOR"))); v != "" && v != "0" && v != "false" {
		return false
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("TERM"))); v == "dumb" {
		return false
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

// Prompt asks the user a question and returns their answer.
func Prompt(question, defaultVal string) string {
	if NoInputMode || !IsInteractive() {
		return defaultVal
	}
	if defaultVal != "" {
		fmt.Printf("%s [%s]: ", question, defaultVal)
	} else {
		fmt.Printf("%s: ", question)
	}
	reader := bufio.NewReader(os.Stdin)
	answer, _ := reader.ReadString('\n')
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return defaultVal
	}
	return answer
}

// PromptSelect asks the user to choose from a list of options.
func PromptSelect(question string, options []string, defaultVal string) string {
	if NoInputMode || !IsInteractive() {
		return defaultVal
	}
	fmt.Printf("%s\n", question)
	for i, opt := range options {
		marker := " "
		if opt == defaultVal {
			marker = ">"
		}
		fmt.Printf("  %s %d) %s\n", marker, i+1, opt)
	}
	if defaultVal != "" {
		fmt.Printf("Choice [%s]: ", defaultVal)
	} else {
		fmt.Printf("Choice: ")
	}
	reader := bufio.NewReader(os.Stdin)
	answer, _ := reader.ReadString('\n')
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return defaultVal
	}
	for i, opt := range options {
		if answer == fmt.Sprintf("%d", i+1) || strings.EqualFold(answer, opt) {
			return opt
		}
	}
	return answer
}

// PromptConfirm asks a yes/no question.
func PromptConfirm(question string, defaultYes bool) bool {
	if NoInputMode {
		return defaultYes
	}
	if !IsInteractive() {
		return defaultYes
	}
	hint := "y/N"
	if defaultYes {
		hint = "Y/n"
	}
	fmt.Printf("%s [%s]: ", question, hint)
	reader := bufio.NewReader(os.Stdin)
	answer, _ := reader.ReadString('\n')
	answer = strings.TrimSpace(strings.ToLower(answer))
	if answer == "" {
		return defaultYes
	}
	return answer == "y" || answer == "yes"
}

// resolveBaseURL returns the validated API base URL, checking env then
// config then default. Every caller sends credentials to this URL, so the
// TLS guard runs here — there is no unvalidated path for a bearer token.
func resolveBaseURL() (string, error) {
	raw := "https://api.functionfly.com"
	if baseURL := os.Getenv("FF_API_URL"); baseURL != "" {
		raw = baseURL
	} else if cfg, _ := LoadConfig(); cfg != nil && cfg.API.URL != "" {
		raw = cfg.API.URL
	}
	return sanitizeAPIBaseURL(raw)
}

// resolveAuthSiteURL returns the dashboard / auth site base URL used for
// user-facing links (the API keys page, OAuth landing, etc.).
//
// Resolution order:
//  1. FF_AUTH_SITE_URL env var (validated; falls back to default if unsafe)
//  2. Derived from FF_API_URL when it points at a local dev host
//     (defaults the dashboard to http://localhost:3000)
//  3. https://functionfly.com
func resolveAuthSiteURL() string {
	if v := os.Getenv("FF_AUTH_SITE_URL"); v != "" {
		// The auth site is where the browser is sent to complete a login,
		// so it must be HTTPS for a remote host — otherwise the user is
		// walked into a cleartext session on a page they believe is secure.
		if u, err := requireSecureTransport(v, "auth site"); err == nil {
			return strings.TrimRight(u.String(), "/")
		} else {
			fmt.Fprintf(os.Stderr, "⚠️  Ignoring unsafe FF_AUTH_SITE_URL=%q (%v) — using default\n", v, err)
		}
	}
	if api := os.Getenv("FF_API_URL"); api != "" {
		if u, err := url.Parse(api); err == nil {
			host := u.Hostname()
			if host == "localhost" || host == "127.0.0.1" || host == "::1" {
				return fmt.Sprintf("%s://localhost:3000", schemeFor(u))
			}
		}
	}
	return "https://functionfly.com"
}

// schemeFor returns "http" for loopback dev URLs, otherwise "https".
func schemeFor(u *url.URL) string {
	if u.Scheme == "http" {
		return "http"
	}
	return "https"
}

// expiryFromJWT extracts the `exp` claim from a JWT access token. The signature
// is NOT verified here — the API verifies it on every request; the CLI only
// uses `exp` to know when to refresh/require a new login.
func expiryFromJWT(token string) (time.Time, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}, false
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp <= 0 {
		return time.Time{}, false
	}
	return time.Unix(claims.Exp, 0), true
}

// resolveTokenExpiry prefers the JWT's own `exp` claim and falls back to the
// API-provided timestamp, then to the platform access-token TTL (7 days).
func resolveTokenExpiry(token, apiExpiresAt string) time.Time {
	if t, ok := expiryFromJWT(token); ok && t.After(time.Now()) {
		return t
	}
	return resolveExpiresAt(apiExpiresAt)
}

// resolveExpiresAt returns the token expiry time. If the API-provided time is
// zero or far in the future (>90 days), it falls back to the platform's access
// token TTL (7 days).
func resolveExpiresAt(apiExpiresAt string) time.Time {
	defaultTTL := 7 * 24 * time.Hour
	if apiExpiresAt != "" {
		if t, err := time.Parse(time.RFC3339, apiExpiresAt); err == nil {
			if !t.IsZero() && t.After(time.Now()) {
				if t.Before(time.Now().Add(90 * 24 * time.Hour)) {
					return t
				}
			}
		}
	}
	return time.Now().Add(defaultTTL)
}

// openBrowser opens the given URL in the system default browser.
// It returns an error if the browser cannot be launched.
// shellUnsafeURLChars are the characters cmd.exe reinterprets when it
// re-parses its argument list as a command line.
//
// WHY THIS MATTERS
// ---------------
// The Windows branch used to be `cmd /c start "" <url>`. cmd.exe does NOT
// receive an argv array — it receives a command line that it re-parses, so
// `&`, `|`, `^` and friends inside the URL become command separators.
// The URL here comes from the API's response body (the OAuth login URL),
// so a compromised or spoofed API could hand back
// "https://x/&calc" and execute a command on the developer's machine
// during `ff login`.
const shellUnsafeURLChars = "&|<>^\"\n\r\t%!"

// openBrowser opens the given URL in the system default browser.
//
// The URL is not under the caller's control — it arrives from the API — so
// it is validated before it is handed to anything that might re-parse it.
func openBrowser(targetURL string) error {
	u, err := url.Parse(targetURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("refusing to open URL with unsupported scheme or missing host: %s", targetURL)
	}
	if strings.ContainsAny(u.String(), shellUnsafeURLChars) {
		return fmt.Errorf("refusing to open URL containing shell metacharacters: %s", u.String())
	}
	var cmd string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		cmd = "open"
		args = []string{u.String()}
	case "windows":
		// rundll32 hands the URL to the shell's protocol handler without
		// cmd.exe ever re-parsing it, so no metacharacter can escape into
		// a command. explorer.exe is the fallback when rundll32 is absent.
		cmd = "rundll32"
		args = []string{"url.dll,FileProtocolHandler", u.String()}
	default:
		cmd = "xdg-open"
		args = []string{u.String()}
	}
	err = exec.CommandContext(context.Background(), cmd, args...).Run()
	if err != nil {
		if runtime.GOOS == "windows" {
			// rundll32 may be unavailable in a trimmed PATH; explorer
			// is the conventional second choice and is equally safe
			// (it also does not go through a command line re-parse).
			if err2 := exec.CommandContext(context.Background(), "explorer.exe", u.String()).Run(); err2 == nil {
				return nil
			}
		}
		return fmt.Errorf("%s: %w", cmd, err)
	}
	return nil
}
