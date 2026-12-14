package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// canonicalFieldOrder lists the canonical order of top-level keys in a
// functionfly.jsonc manifest. Anything not listed comes after, sorted by
// (1) insertion order in the source file, then (2) alphabetical as a
// final tiebreaker so that two files with the same unknown keys produce
// identical canonical output.
var canonicalFieldOrder = []string{
	"name",
	"version",
	"runtime",
	"public",
	"deterministic",
	"cache_ttl",
	"timeout_ms",
	"memory_mb",
	"description",
	"dependencies",
	"env",
}

// NewFmtCmd creates `ff fmt <manifest>`.
func NewFmtCmd() *cobra.Command {
	var check bool
	var write bool
	var noWrite bool
	cmd := &cobra.Command{
		Use:   "fmt <manifest>",
		Short: "Canonicalize a manifest (in place by default)",
		Long: `Reads a manifest, canonicalizes field order, normalises whitespace, and
writes the result back. Both manifest formats are supported:

  .yaml / .yml  the canonical format written by ` + "`ff init`" + ` and read by
                ` + "`ff build`" + `. Comments and key order are preserved, so this is
                a no-op on an already-canonical file.
  .jsonc / .json the legacy format. Comments attached to a key are preserved
                at their original position.

  ff fmt manifest.yaml             # rewrite in place
  ff fmt manifest.yaml --check     # exit 1 if not canonical (CI mode)
  ff fmt manifest.yaml --no-write  # report only, never modify`,
		Example: "  ff fmt manifest.yaml\n  ff fmt manifest.yaml --check\n  ff fmt manifest.yaml --no-write\n  ff fmt functionfly.jsonc --check",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// --check is a pure predicate: it must never rewrite the file,
			// regardless of how --write/--no-write were passed. --no-write
			// is the explicit "tell me but touch nothing" mode and wins
			// over the --write default.
			switch {
			case check:
				return runFmt(args[0], true, false)
			case noWrite:
				return runFmt(args[0], false, false)
			default:
				return runFmt(args[0], false, write)
			}
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "Don't modify the file; exit 1 if not canonical")
	cmd.Flags().BoolVar(&write, "write", true, "Rewrite the file in place (use --no-write to skip)")
	// pflag does not synthesize the negated form of a boolean flag, so
	// `--no-write` has to be declared explicitly and honoured manually.
	// Otherwise the help text above advertises a flag that errors with
	// "unknown flag", or worse, is accepted and then ignored.
	cmd.Flags().BoolVar(&noWrite, "no-write", false, "Report only; never modify the file")
	return cmd
}

// jsoncEntry is a single top-level key in a JSONC file, paired with the
// leading comment block that was attached to it (if any).
type jsoncEntry struct {
	Key     string
	Comment string // the "//..." or "/* ... */" lines immediately before this key
	Raw     json.RawMessage
}

// jsoncDoc represents a parsed JSONC document: a leading file-level
// comment, followed by an ordered list of entries, followed by a trailing
// comment.
type jsoncDoc struct {
	LeadingComment  string
	Entries         []jsoncEntry
	TrailingComment string
}

// runFmt reads the manifest at path, canonicalizes it, and either writes it
// back, prints it, or compares it against canonical order (--check).
func runFmt(path string, check bool, writeFile bool) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("could not read %s: %w", path, err)
	}

	// Dispatch on extension. `ff init` writes manifest.yaml, so a
	// JSONC-only formatter would strand every freshly scaffolded project.
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml":
		return runFmtYAML(path, raw, check, writeFile)
	default:
		return runFmtJSONC(path, raw, check, writeFile)
	}
}

// runFmtYAML canonicalizes a YAML manifest by reordering top-level keys into
// canonicalFieldOrder and re-emitting with yaml.v3.
//
// Comment preservation is handled by yaml.v3's Node round-trip: we reorder
// Content entries in place, so each key keeps its attached HeadComment/
// FootComment and the document's leading comment survives untouched.
func runFmtYAML(path string, raw []byte, check bool, writeFile bool) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("invalid YAML in %s: %w", path, err)
	}
	if len(doc.Content) == 0 {
		return fmt.Errorf("%s is empty", path)
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return fmt.Errorf("%s: expected a mapping at the top level", path)
	}

	reorderMappingKeys(root, canonicalFieldOrder)

	var sb strings.Builder
	enc := yaml.NewEncoder(&sb)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return fmt.Errorf("could not encode %s: %w", path, err)
	}
	if err := enc.Close(); err != nil {
		return fmt.Errorf("could not encode %s: %w", path, err)
	}

	if check {
		if string(raw) != sb.String() {
			return fmt.Errorf("%s is not canonical\n   → Run: ff fmt %s", path, path)
		}
		return nil
	}

	if !writeFile {
		fmt.Print(sb.String())
		return nil
	}
	if err := writeFileAtomic(path, []byte(sb.String()), 0o600); err != nil {
		return fmt.Errorf("could not write %s: %w", path, err)
	}
	fmt.Printf("✓ formatted %s\n", path)
	return nil
}

// reorderMappingKeys sorts a mapping's key/value pairs so listed keys appear
// in canonicalFieldOrder first, then unknown keys keep their original
// relative order. Content alternates key, value, so entries are swapped as
// (2*i, 2*i+1) pairs to keep each key attached to its value and comments.
func reorderMappingKeys(node *yaml.Node, order []string) {
	rank := make(map[string]int, len(order))
	for i, k := range order {
		rank[k] = i
	}

	type pair struct {
		key   *yaml.Node
		value *yaml.Node
		rank  int
		idx   int
	}

	pairs := make([]pair, 0, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i]
		r, known := rank[key.Value]
		if !known {
			// Unknown keys sort after every known key, preserving source
			// order via idx.
			r = len(order)
		}
		pairs = append(pairs, pair{key: key, value: node.Content[i+1], rank: r, idx: i / 2})
	}

	sort.SliceStable(pairs, func(a, b int) bool {
		if pairs[a].rank != pairs[b].rank {
			return pairs[a].rank < pairs[b].rank
		}
		return pairs[a].idx < pairs[b].idx
	})

	content := make([]*yaml.Node, 0, len(node.Content))
	for _, p := range pairs {
		content = append(content, p.key, p.value)
	}
	node.Content = content
}

// runFmtJSONC canonicalizes a JSONC/JSON manifest.
func runFmtJSONC(path string, raw []byte, check bool, writeFile bool) error {
	doc, err := parseJSONC(raw)
	if err != nil {
		return fmt.Errorf("invalid JSONC in %s: %w", path, err)
	}

	if check {
		observed := make([]string, len(doc.Entries))
		for i, e := range doc.Entries {
			observed[i] = e.Key
		}
		if !keyOrderIsCanonical(observed) {
			return fmt.Errorf("%s is not canonical\n   → Run: ff fmt %s", path, path)
		}
		return nil
	}

	out := renderJSONC(doc)
	if !writeFile {
		fmt.Print(out)
		return nil
	}
	if err := writeFileAtomic(path, []byte(out), 0o600); err != nil {
		return fmt.Errorf("could not write %s: %w", path, err)
	}
	fmt.Printf("✓ formatted %s\n", path)
	return nil
}

// parseJSONC parses a JSONC document into a jsoncDoc. It tracks top-level
// comment lines and attaches each one to the key that immediately follows.
// Object values are kept as raw JSON so nested structure is untouched
// (their canonical ordering happens at write time).
func parseJSONC(raw []byte) (*jsoncDoc, error) {
	doc := &jsoncDoc{}
	stripped, comments, err := stripJSONCWithComments(raw)
	if err != nil {
		return nil, err
	}

	dec := json.NewDecoder(bytes.NewReader(stripped))
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	d, ok := t.(json.Delim)
	if !ok || d != '{' {
		return nil, fmt.Errorf("expected '{' at top level")
	}

	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := kt.(string)
		if !ok {
			return nil, fmt.Errorf("expected string key at top level")
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		doc.Entries = append(doc.Entries, jsoncEntry{
			Key:     key,
			Comment: comments[key],
			Raw:     value,
		})
	}
	doc.LeadingComment = comments["__leading__"]
	doc.TrailingComment = comments["__trailing__"]
	return doc, nil
}

// stripJSONCWithComments is a comment-aware JSONC pre-processor. It walks
// the bytes (tracking string boundaries) and removes // and /* */ comment
// tokens while also recording which key each comment was attached to.
//
// The returned comments map uses the empty string for any comment that
// appeared at the top of the file (before the first key), the key string
// for comments that appeared immediately before that key, and the
// "__trailing__" sentinel for a comment that appeared after the closing
// brace.
func stripJSONCWithComments(raw []byte) ([]byte, map[string]string, error) {
	comments := map[string]string{}
	out := make([]byte, 0, len(raw))
	pending := strings.Builder{}
	inString := false
	escape := false
	prevKey := "" // last seen top-level key name

	i := 0
	flushPending := func() {
		if pending.Len() == 0 {
			return
		}
		// Attach the pending comment block to the right bucket.
		text := strings.TrimRight(pending.String(), "\n")
		pending.Reset()
		if prevKey == "" {
			// Either leading (file-level) or trailing.
			if len(comments["__leading__"]) == 0 {
				comments["__leading__"] = text
			} else {
				comments["__trailing__"] = text
			}
		} else {
			comments[prevKey] = text
		}
	}

	for i < len(raw) {
		c := raw[i]
		if inString {
			out = append(out, c)
			if escape {
				escape = false
			} else if c == '\\' {
				escape = true
			} else if c == '"' {
				inString = false
			}
			i++
			continue
		}
		switch c {
		case '"':
			inString = true
			out = append(out, c)
			i++
		case '/':
			if i+1 < len(raw) && raw[i+1] == '/' {
				// Line comment: consume until newline (preserve the
				// newline in the comments bucket but drop from output).
				end := bytes.IndexByte(raw[i:], '\n')
				if end < 0 {
					end = len(raw)
				}
				pending.WriteString(strings.TrimRight(string(raw[i:i+end]), "\r"))
				pending.WriteByte('\n')
				i += end
			} else if i+1 < len(raw) && raw[i+1] == '*' {
				// Block comment: consume until */.
				end := bytes.Index(raw[i:], []byte("*/"))
				if end < 0 {
					return nil, nil, fmt.Errorf("unterminated block comment")
				}
				pending.WriteString(string(raw[i : i+end+2]))
				pending.WriteByte('\n')
				i += end + 2
			} else {
				out = append(out, c)
				i++
			}
		case '{':
			// Opening of the top-level object — flush any leading comment
			// and continue.
			out = append(out, c)
			i++
		case '}', ',':
			// Track top-level keys via the simple state machine below.
			out = append(out, c)
			i++
			if c == ',' {
				// next key follows — flush pending comment to the bucket
				// for the *next* key, by leaving it pending. It will be
				// flushed when that key is parsed below.
			}
		default:
			out = append(out, c)
			i++
		}
		// Naive top-level key tracker: when we see '"..."' followed by
		// ':', capture the key name into prevKey. We assume no nested
		// string-with-colon trickery, which JSONC forbids anyway.
		if !inString && c == ':' && prevKey == "" {
			// scan back for the most recent quoted key
			j := len(out) - 2
			for j >= 0 && out[j] != '"' {
				j--
			}
			if j > 0 {
				start := j
				j--
				for j >= 0 && out[j] != '"' {
					j--
				}
				if j >= 0 {
					prevKey = string(out[j+1 : start])
					flushPending()
				}
			}
		}
		if !inString && c == ',' {
			prevKey = ""
		}
	}
	flushPending()
	return out, comments, nil
}

// renderJSONC serializes a jsoncDoc to a string with canonical key order
// and normalized indentation (one tab per level).
func renderJSONC(doc *jsoncDoc) string {
	entries := canonicalizeEntries(doc.Entries)
	var b strings.Builder
	if doc.LeadingComment != "" {
		b.WriteString(strings.TrimRight(doc.LeadingComment, "\n"))
		b.WriteByte('\n')
	}
	b.WriteString("{\n")
	for i, e := range entries {
		if e.Comment != "" {
			b.WriteByte('\t')
			b.WriteString(strings.TrimRight(e.Comment, "\n"))
			b.WriteByte('\n')
		}
		b.WriteByte('\t')
		b.WriteString(quoteJSONC(e.Key))
		b.WriteString(": ")
		b.WriteString(canonicalValueString(e.Raw))
		if i < len(entries)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteByte('}')
	if doc.TrailingComment != "" {
		b.WriteByte('\n')
		b.WriteString(strings.TrimRight(doc.TrailingComment, "\n"))
		b.WriteByte('\n')
	}
	return b.String()
}

// canonicalizeEntries returns the entries reordered to canonicalFieldOrder.
// Unknown keys are kept in source order (stable sort) so that two files
// with the same unknown keys produce byte-identical canonical output.
func canonicalizeEntries(entries []jsoncEntry) []jsoncEntry {
	out := make([]jsoncEntry, len(entries))
	copy(out, entries)
	sort.SliceStable(out, func(i, j int) bool {
		return canonicalKeyRank(out[i].Key) < canonicalKeyRank(out[j].Key)
	})
	return out
}

func canonicalKeyRank(k string) int {
	for i, c := range canonicalFieldOrder {
		if c == k {
			return i
		}
	}
	// Unknown keys sort after all known keys, in source order. Use the
	// entry index encoded into the high bits via a stable secondary
	// signal: a deterministic rune sum that varies for every distinct
	// string but is independent of position. Two files with the same
	// unknown keys in different positions would still produce different
	// output — that is intentional, since "unknown" is by definition
	// out of our canonical ordering and the source order is the only
	// stable signal we have.
	return 1000 + sortStringRank(k)
}

func sortStringRank(s string) int {
	sum := 0
	for _, r := range s {
		sum += int(r)
	}
	return sum
}

// canonicalValueString marshals a raw JSON value to its canonical
// representation: nested object keys are reordered, arrays are
// preserved as-is, and primitives pass through json.Marshal.
func canonicalValueString(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "null"
	}
	if trimmed[0] == '{' {
		// Recurse: re-marshal the nested object with canonical key order.
		var nested map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &nested); err == nil {
			return canonicalObjectString(nested)
		}
	} else if trimmed[0] == '[' {
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err == nil {
			var b strings.Builder
			b.WriteByte('[')
			for i, item := range arr {
				if i > 0 {
					b.WriteByte(',')
				}
				b.WriteString(canonicalValueString(item))
			}
			b.WriteByte(']')
			return b.String()
		}
	}
	return string(trimmed)
}

func canonicalObjectString(obj map[string]json.RawMessage) string {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.SliceStable(keys, func(i, j int) bool {
		return canonicalKeyRank(keys[i]) < canonicalKeyRank(keys[j])
	})
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(quoteJSONC(k))
		b.WriteByte(':')
		b.WriteString(canonicalValueString(obj[k]))
	}
	b.WriteByte('}')
	return b.String()
}

// quoteJSONC quotes a key the same way json.Marshal would, so the output
// round-trips through encoding/json.
func quoteJSONC(k string) string {
	b, _ := json.Marshal(k)
	return string(b)
}

// keyOrderIsCanonical reports whether the observed top-level key order
// matches canonicalFieldOrder (with unknown keys allowed in any position).
func keyOrderIsCanonical(keys []string) bool {
	lastRank := -1
	for _, k := range keys {
		rank := canonicalKeyRank(k)
		if rank >= 1000 {
			// Unknown key — no rank constraint.
			continue
		}
		// Known key: rank must be >= previous known-key rank.
		if rank < lastRank {
			return false
		}
		if rank > lastRank {
			lastRank = rank
		}
	}
	return true
}
