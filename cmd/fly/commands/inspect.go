package commands

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/localbuild/fnenc"
)

func NewInspectCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "inspect <file.ffn>",
		Short: "Inspect a compiled .ffn binary",
		Long: `Display the header information from a compiled .ffn binary file.

Shows:
  - Magic bytes and schema version
  - Name, version, runtime, language
  - Entrypoint and resource limits (timeout_ms, memory_mb)
  - Source hash and source_type
  - Intent, tags, permissions, depends
  - Total size and signature status

Examples:
  ff inspect my-function.ffn
  ff inspect my-function.ffn --json    # Machine-readable output (alias: --json)

See https://github.com/functionfly/functionfly/blob/main/docs/FFN_FORMAT.md
for the full .ffn format specification.`,
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInspect(args[0], asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit the parsed header as a single JSON document")
	return cmd
}

type InspectResult struct {
	Magic         string         `json:"magic"`
	SchemaVersion int            `json:"schema_version"`
	Name          string         `json:"name"`
	Version       string         `json:"version"`
	Runtime       string         `json:"runtime"`
	Language      string         `json:"language"`
	Entrypoint    string         `json:"entrypoint"`
	TimeoutMS     int            `json:"timeout_ms"`
	MemoryMB      int            `json:"memory_mb"`
	SourceHash    string         `json:"source_hash"`
	SourceType    string         `json:"source_type"`
	Description   string         `json:"description,omitempty"`
	Author        string         `json:"author,omitempty"`
	Intent        []string       `json:"intent,omitempty"`
	Tags          []string       `json:"tags,omitempty"`
	Permissions   []string       `json:"permissions,omitempty"`
	Depends       []string       `json:"depends,omitempty"`
	Examples      []string       `json:"examples,omitempty"`
	InputSchema   map[string]any `json:"input_schema,omitempty"`
	OutputSchema  map[string]any `json:"output_schema,omitempty"`
	TotalSize     int64          `json:"total_size"`
	Signed        bool           `json:"signed"`
}

// inspectFnLocal decodes the .fn header locally. `ff inspect` must work
// offline: the backend has no /v1/inspect endpoint (the ffn handler's
// HandleInspect is never registered on the router), and an artifact on disk is
// fully self-describing anyway.
//
// This delegates to internal/localbuild/fnenc, the same codec `ff build` writes
// with, so the reader and the writer can never disagree about the container
// format. The previous local copy had drifted: it mapped Description to CBOR
// key 20 and SourceType to 22, while the backend assigns 21 and 23 — so
// `ff inspect` reported an empty description and a bogus source_type for every
// artifact the platform actually produces.
func inspectFnLocal(data []byte) (*InspectResult, error) {
	f, err := fnenc.Decode(data)
	if err != nil {
		return nil, err
	}
	hdr := f.Header

	return &InspectResult{
		Magic:         fnenc.Magic,
		SchemaVersion: hdr.SchemaVersion,
		Name:          hdr.Name,
		Version:       hdr.Version,
		Runtime:       hdr.Runtime,
		Language:      hdr.Language,
		Entrypoint:    hdr.Entrypoint,
		TimeoutMS:     hdr.TimeoutMS,
		MemoryMB:      hdr.MemoryMB,
		Author:        hdr.Author,
		Description:   hdr.Description,
		Intent:        hdr.Intent,
		Tags:          hdr.Tags,
		Permissions:   hdr.Permissions,
		Depends:       hdr.Depends,
		Examples:      hdr.Examples,
		SourceHash:    hex.EncodeToString(hdr.SourceSHA256),
		SourceType:    hdr.SourceType,
		TotalSize:     int64(len(data)),
		Signed:        len(hdr.Signature) == fnenc.SigSize || len(f.Sig) == fnenc.SigSize,
	}, nil
}

func runInspect(ffnPath string, asJSON bool) error {
	data, err := os.ReadFile(ffnPath)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", ffnPath, err)
	}

	resp, err := inspectFnLocal(data)
	if err != nil {
		return fmt.Errorf("inspect failed: %w", err)
	}

	if asJSON {
		printJSON(resp)
		return nil
	}

	fmt.Printf("Inspect: %s\n", filepath.Base(ffnPath))
	fmt.Printf("─────────────────────────────────\n")
	fmt.Printf("  Name:         %s\n", resp.Name)
	fmt.Printf("  Version:      %s\n", resp.Version)
	fmt.Printf("  Runtime:     %s (%s)\n", resp.Runtime, resp.Language)
	fmt.Printf("  Entrypoint:   %s\n", resp.Entrypoint)
	fmt.Printf("  Timeout:      %dms\n", resp.TimeoutMS)
	fmt.Printf("  Memory:       %dMB\n", resp.MemoryMB)
	fmt.Printf("  Source Hash:  %s\n", resp.SourceHash[:16]+"...")
	if resp.SourceType != "" {
		fmt.Printf("  Source Type:  %s\n", resp.SourceType)
	}
	if resp.Description != "" {
		fmt.Printf("  Description:  %s\n", resp.Description)
	}
	if resp.Author != "" {
		fmt.Printf("  Author:       %s\n", resp.Author)
	}
	if len(resp.Tags) > 0 {
		fmt.Printf("  Tags:         %s\n", joinStrings(resp.Tags, ", "))
	}
	if len(resp.Permissions) > 0 {
		fmt.Printf("  Permissions:  %s\n", joinStrings(resp.Permissions, ", "))
	}
	if len(resp.Depends) > 0 {
		fmt.Printf("  Depends:      %s\n", joinStrings(resp.Depends, ", "))
	}
	if len(resp.Intent) > 0 {
		fmt.Printf("  Intent:       %s\n", joinStrings(resp.Intent, "; "))
	}
	fmt.Printf("─────────────────────────────────\n")
	fmt.Printf("  Size:         %d bytes\n", resp.TotalSize)
	fmt.Printf("  Signed:       %v\n", resp.Signed)
	return nil
}

func joinStrings(ss []string, sep string) string {
	if len(ss) == 0 {
		return ""
	}
	result := ss[0]
	for i := 1; i < len(ss); i++ {
		result += sep + ss[i]
	}
	return result
}
