// Package childenv builds environments for child processes that execute
// project or third-party code (compilers, bundlers, package managers).
//
// A CLI process can hold credentials in its environment — most notably
// FF_TOKEN. Handing that environment to a subprocess that runs dependency
// code (a cargo build script, an npm lifecycle hook, a test runner) lets
// that code read and exfiltrate the user's session. Env removes those
// variables while preserving everything else the toolchain needs.
package childenv

import (
	"os"
	"strings"
)

// filtered are environment variable names (upper-case) that must never be
// passed to subprocesses running project or dependency code.
var filtered = map[string]bool{
	"FF_TOKEN": true,
}

// Env returns the current process environment with credential variables
// removed, followed by any extra KEY=VALUE entries the caller appends.
func Env(extra ...string) []string {
	src := os.Environ()
	env := make([]string, 0, len(src)+len(extra))
	for _, kv := range src {
		name, _, ok := strings.Cut(kv, "=")
		if !ok || filtered[strings.ToUpper(name)] {
			continue
		}
		env = append(env, kv)
	}
	return append(env, extra...)
}
