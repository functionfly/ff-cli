// Package fnenc encodes and decodes the FunctionFly `.fn` artifact container
// (spec: docs/FFN_FORMAT.md in the backend repo).
//
// The CLI previously wrote the bare runtime source under a `.fn` filename and
// `ff inspect` read a real FFN1 header. The two halves therefore disagreed:
// nothing the CLI produced could be inspected, and nothing it produced could be
// consumed by the orchestrator. This package implements the container on the
// client side so `ff build` emits a genuinely loadable artifact.
//
// Layout (mirrors the backend's internal/ffn/encoder.go::Encode):
//
//	"FFN1"            4 bytes ASCII magic
//	schemaVersion     uint32 big-endian
//	headerLen         uint32 big-endian
//	header            CBOR map, integer keys 1..31
//	payload           CBOR map, string keys
//	signature         optional 64-byte Ed25519 trailer

package fnenc

import (
	"crypto/ed25519"
	"encoding/binary"
	"fmt"
	"math"

	"github.com/fxamacker/cbor/v2"
)

// Container constants. These MUST match the backend's internal/ffn package —
// see internal/ffn/header.go.
const (
	Magic         = "FFN1"
	SchemaVersion = 1
	HeaderSize    = 12
	MaxHeaderSize = 64 * 1024
	SigSize       = ed25519.SignatureSize
)

// Header mirrors the backend's `ffn.Header`. The cbor integer keys are the
// on-disk contract; renaming or renumbering a field breaks every previously
// published artifact.
type Header struct {
	SchemaVersion   int            `cbor:"1,keyasint"`
	ID              string         `cbor:"2,keyasint"`
	Name            string         `cbor:"3,keyasint"`
	Version         string         `cbor:"4,keyasint"`
	Runtime         string         `cbor:"5,keyasint"`
	Language        string         `cbor:"6,keyasint"`
	Entrypoint      string         `cbor:"7,keyasint"`
	TimeoutMS       int            `cbor:"8,keyasint"`
	MemoryMB        int            `cbor:"9,keyasint"`
	Deterministic   bool           `cbor:"10,keyasint"`
	Idempotent      bool           `cbor:"11,keyasint"`
	InputSchema     map[string]any `cbor:"12,keyasint"`
	OutputSchema    map[string]any `cbor:"13,keyasint"`
	Intent          []string       `cbor:"14,keyasint"`
	Tags            []string       `cbor:"15,keyasint"`
	Permissions     []string       `cbor:"16,keyasint"`
	Depends         []string       `cbor:"17,keyasint"`
	Examples        []string       `cbor:"18,keyasint"`
	SourceSHA256    []byte         `cbor:"19,keyasint"`
	Description     string         `cbor:"20,keyasint"`
	Author          string         `cbor:"21,keyasint"`
	PayloadLen      int            `cbor:"22,keyasint"`
	SourceType      string         `cbor:"23,keyasint,omitempty"`
	Signature       []byte         `cbor:"24,keyasint,omitempty"`
	SignatureAlg    string         `cbor:"25,keyasint,omitempty"`
	AuthorKeyID     string         `cbor:"26,keyasint,omitempty"`
	PlatformKeyID   string         `cbor:"27,keyasint,omitempty"`
	SignedAt        string         `cbor:"28,keyasint,omitempty"`
	SBOMFormat      string         `cbor:"29,keyasint,omitempty"`
	SBOMSHA256      []byte         `cbor:"30,keyasint,omitempty"`
	EnvironmentHash string         `cbor:"31,keyasint,omitempty"`
}

// Payload mirrors the backend's `ffn.Payload`. Exactly one member is set.
type Payload struct {
	Python     *PythonPayload `cbor:"python,omitempty"`
	JavaScript *JSPayload     `cbor:"javascript,omitempty"`
}

type PythonPayload struct {
	PySource     []byte   `cbor:"py_source"`
	Requirements []string `cbor:"requirements"`
	Entrypoint   string   `cbor:"entrypoint"`
}

type JSPayload struct {
	JSSource    []byte `cbor:"js_source"`
	PackageJSON []byte `cbor:"package_json,omitempty"`
	Entrypoint  string `cbor:"entrypoint"`
}

// File is the full in-memory representation of a `.fn` artifact.
type File struct {
	Header  *Header
	Payload *Payload
	Sig     []byte
}

// ErrInvalidMagic is returned for any artifact that is not a `.fn` container.
type ErrInvalidMagic struct {
	Got string
}

func (e *ErrInvalidMagic) Error() string {
	return fmt.Sprintf("invalid magic bytes: expected %q, got %q", Magic, e.Got)
}

// Encode serialises a File into the wire format. It mirrors
// `ffn.Encode` exactly, including the ordering of PayloadLen assignment
// (which must happen before the header is marshalled).
func Encode(fn *File) ([]byte, error) {
	if fn == nil || fn.Header == nil {
		return nil, fmt.Errorf("fnenc: header is required")
	}
	if fn.Payload == nil {
		return nil, fmt.Errorf("fnenc: payload is required")
	}

	enc, err := cbor.EncOptions{}.EncMode()
	if err != nil {
		return nil, fmt.Errorf("fnenc: create CBOR encoder: %w", err)
	}

	payloadBytes, err := enc.Marshal(fn.Payload)
	if err != nil {
		return nil, fmt.Errorf("fnenc: encode payload: %w", err)
	}

	// PayloadLen must be stamped into the header *before* the header is
	// marshalled — it is part of the header CBOR, not of the payload.
	fn.Header.PayloadLen = len(payloadBytes)

	headerBytes, err := enc.Marshal(fn.Header)
	if err != nil {
		return nil, fmt.Errorf("fnenc: encode header: %w", err)
	}

	total := HeaderSize + len(headerBytes) + len(payloadBytes) + len(fn.Sig)
	out := make([]byte, 0, total)

	out = append(out, Magic...)

	schemaVersion := fn.Header.SchemaVersion
	if schemaVersion < 0 || schemaVersion > math.MaxUint32 {
		return nil, fmt.Errorf("fnenc: invalid schema version %d", schemaVersion)
	}
	var schemaVer [4]byte
	binary.BigEndian.PutUint32(schemaVer[:], uint32(schemaVersion))
	out = append(out, schemaVer[:]...)

	headerLenNum := len(headerBytes)
	if headerLenNum < 0 || headerLenNum > math.MaxUint32 {
		return nil, fmt.Errorf("fnenc: encoded header too large")
	}
	var headerLen [4]byte
	binary.BigEndian.PutUint32(headerLen[:], uint32(headerLenNum))
	out = append(out, headerLen[:]...)

	out = append(out, headerBytes...)
	out = append(out, payloadBytes...)
	out = append(out, fn.Sig...)

	return out, nil
}

// Decode parses a `.fn` container, validating the magic, schema version and
// header bounds before trusting any length field.
func Decode(data []byte) (*File, error) {
	if len(data) < HeaderSize {
		return nil, fmt.Errorf("fnenc: artifact too short: %d bytes (minimum %d)", len(data), HeaderSize)
	}
	if string(data[:4]) != Magic {
		got := sanitize(data[:4])
		return nil, &ErrInvalidMagic{Got: got}
	}

	schemaVer := binary.BigEndian.Uint32(data[4:8])
	if int(schemaVer) > SchemaVersion {
		return nil, fmt.Errorf("unsupported schema version: %d (maximum supported: %d)", schemaVer, SchemaVersion)
	}

	headerLen := binary.BigEndian.Uint32(data[8:12])
	if headerLen > MaxHeaderSize {
		return nil, fmt.Errorf("header too large: %d bytes (maximum %d)", headerLen, MaxHeaderSize)
	}
	if int(HeaderSize)+int(headerLen) > len(data) {
		return nil, fmt.Errorf("truncated artifact: header claims %d bytes but only %d remain", headerLen, len(data)-HeaderSize)
	}

	headerBytes := data[HeaderSize : HeaderSize+int(headerLen)]

	var h Header
	if err := cbor.Unmarshal(headerBytes, &h); err != nil {
		return nil, fmt.Errorf("fnenc: decode header: %w", err)
	}

	// The payload boundary is authoritative and comes from the header, not from
	// guessing a signature trailer. An earlier version inferred the split by
	// checking "are there >= 64 trailing bytes?", which silently ate the last
	// 64 bytes of every payload and made unsigned artifacts (the common case
	// for a local `ff build`) fail to decode with "unexpected EOF".
	payloadStart := HeaderSize + int(headerLen)
	payloadEnd := len(data)
	if h.PayloadLen > 0 {
		end := payloadStart + h.PayloadLen
		if end > len(data) {
			return nil, fmt.Errorf("truncated artifact: payload claims %d bytes but only %d remain", h.PayloadLen, len(data)-payloadStart)
		}
		payloadEnd = end
	}

	var sig []byte
	if sigLen := len(data) - payloadEnd; sigLen > 0 {
		sig = append([]byte(nil), data[payloadEnd:]...)
	}

	payloadBytes := data[payloadStart:payloadEnd]

	var p Payload
	if err := cbor.Unmarshal(payloadBytes, &p); err != nil {
		return nil, fmt.Errorf("fnenc: decode payload: %w", err)
	}

	return &File{Header: &h, Payload: &p, Sig: sig}, nil
}

// sanitize renders arbitrary bytes as a printable, quoted string so a magic
// mismatch can be reported without dumping binary into a terminal.
func sanitize(b []byte) string {
	const max = 8
	out := make([]rune, 0, max)
	for _, c := range b {
		if c >= 0x20 && c < 0x7f {
			out = append(out, rune(c))
		} else {
			out = append(out, '.')
		}
		if len(out) == max {
			break
		}
	}
	return string(out)
}

// RuntimeToLanguage mirrors the backend's `ffn.RuntimeToLanguage`. Keep the
// two in sync — the orchestrator uses this to pick an execution engine.
func RuntimeToLanguage(runtime string) string {
	switch runtime {
	case "python3.11", "python3.12", "python3.13", "python3.14", "python-light", "python":
		return "python"
	case "node22", "node23", "node24", "deno", "bun", "node-lite":
		return "javascript"
	case "typescript", "node22-typescript":
		return "typescript"
	case "wasm", "python-wasm", "wasm-micro":
		return "wasm"
	case "flypy":
		return "python"
	case "ruby", "ruby3.3":
		return "ruby"
	case "rust", "rust1.75":
		return "rust"
	case "go", "go1.21", "go1.23":
		return "go"
	case "c", "c11":
		return "c"
	case "cpp", "cpp17", "c++":
		return "cpp"
	case "swift", "swift5.9":
		return "swift"
	case "kotlin", "kotlin1.9":
		return "kotlin"
	case "java", "java17", "java21":
		return "java"
	case "zig":
		return "zig"
	default:
		return "unknown"
	}
}
