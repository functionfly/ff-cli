// Package main implements the FunctionFly developer CLI.
package main

import (
	"os"
	"strings"
	"time"

	"github.com/functionfly/ff-cli/cmd/fly/commands"
	"github.com/functionfly/ff-cli/internal/cli"
)

func main() {
	start := time.Now()
	rawArgs := os.Args[1:]
	root := commands.NewRootCmd()
	exit := 0
	err := root.Execute()
	if err != nil {
		commands.ExitOnError(err)
		exit = 1
	}
	cli.RecordInvocation(commandLabel(rawArgs), stripGlobalFlags(rawArgs), exit, time.Since(start).Milliseconds())
}

func commandLabel(argv []string) string {
	parts := []string{}
	for _, a := range argv {
		if strings.HasPrefix(a, "-") {
			continue
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

func stripGlobalFlags(argv []string) []string {
	globals := map[string]bool{
		"--debug": true, "--verbose": true, "-v": true, "--trace": true,
		"--yes": true, "-y": true, "--no-input": true,
	}
	valueFlags := map[string]bool{
		"--format": true, "-o": true, "--profile": true,
	}
	out := make([]string, 0, len(argv))
	skipNext := false
	for _, a := range argv {
		if skipNext {
			skipNext = false
			continue
		}
		if globals[a] {
			continue
		}
		if valueFlags[a] {
			skipNext = true
			continue
		}
		if strings.HasPrefix(a, "--format=") || strings.HasPrefix(a, "--profile=") {
			continue
		}
		out = append(out, a)
	}
	return out
}
