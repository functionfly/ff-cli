package compiler

import (
	"strings"
	"testing"
)

// wasmHeader is the 8-byte magic + version every valid module starts with.
var wasmHeader = []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}

func leb128(n int) []byte {
	var out []byte
	for {
		b := byte(n & 0x7F)
		n >>= 7
		if n != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if n == 0 {
			return out
		}
	}
}

// buildSection frames contents with a section id + LEB128 size.
func buildSection(id byte, contents []byte) []byte {
	out := []byte{id}
	out = append(out, leb128(len(contents))...)
	return append(out, contents...)
}

// exportEntry encodes one export: name, kind (0 = func), index.
func exportEntry(name string) []byte {
	out := leb128(len(name))
	out = append(out, name...)
	out = append(out, 0x00) // kind: func
	out = append(out, leb128(0)...)
	return out
}

// buildWasmModule assembles a module with the given export names.
func buildWasmModule(exportNames ...string) []byte {
	mod := append([]byte{}, wasmHeader...)

	custom := buildSection(0, []byte{0x01, 0x02}) // filler custom section
	mod = append(mod, custom...)

	var exports []byte
	exports = append(exports, leb128(len(exportNames))...)
	for _, name := range exportNames {
		exports = append(exports, exportEntry(name)...)
	}
	mod = append(mod, buildSection(7, exports)...)

	return mod
}

func TestValidateWasm(t *testing.T) {
	if err := ValidateWasm(wasmHeader); err != nil {
		t.Errorf("bare header should validate: %v", err)
	}

	full := buildWasmModule("handler")
	if err := ValidateWasm(full); err != nil {
		t.Errorf("full module should validate: %v", err)
	}

	if err := ValidateWasm([]byte{0, 1, 2}); err == nil || !strings.Contains(err.Error(), "too short") {
		t.Errorf("short input error wrong: %v", err)
	}

	badMagic := append([]byte{0xDE, 0xAD, 0xBE, 0xEF}, wasmHeader[4:]...)
	if err := ValidateWasm(badMagic); err == nil || !strings.Contains(err.Error(), "magic") {
		t.Errorf("bad magic error wrong: %v", err)
	}

	badVersion := append(append([]byte{}, wasmHeader[:4]...), 2, 0, 0, 0)
	if err := ValidateWasm(badVersion); err == nil || !strings.Contains(err.Error(), "version") {
		t.Errorf("bad version error wrong: %v", err)
	}
}

func TestReadVarintLEB128(t *testing.T) {
	cases := []struct {
		bytes []byte
		want  int
	}{
		{[]byte{0x00}, 0},
		{[]byte{0x01}, 1},
		{[]byte{0x7F}, 127},
		{[]byte{0x80, 0x01}, 128},
		{[]byte{0xE5, 0x8E, 0x26}, 624_485}, // canonical LEB128 example
	}
	data := []byte{}
	offsets := []int{}
	for _, tc := range cases {
		offsets = append(offsets, len(data))
		data = append(data, tc.bytes...)
	}

	for i, tc := range cases {
		off := offsets[i]
		if got := readVarint(data, &off); got != tc.want {
			t.Errorf("readVarint(% x) = %d, want %d", tc.bytes, got, tc.want)
		}
	}
}

func TestParseExportSection(t *testing.T) {
	contents := leb128(2)
	contents = append(contents, exportEntry("_start")...)
	contents = append(contents, exportEntry("memory")...)

	exports := parseExportSection(contents)
	if len(exports) != 2 || exports[0] != "_start" || exports[1] != "memory" {
		t.Fatalf("exports = %v", exports)
	}

	// Truncated name must not panic and yields what it could read.
	truncated := leb128(1)
	truncated = append(truncated, 5, 'a', 'b')
	if got := parseExportSection(truncated); len(got) != 0 {
		t.Errorf("truncated entry should be skipped, got %v", got)
	}

	// Empty section.
	if got := parseExportSection(nil); len(got) != 0 {
		t.Errorf("empty section should give no exports, got %v", got)
	}
}

func TestValidateExportsAndEntryPoints(t *testing.T) {
	for _, ep := range []string{"_start", "main", "handler"} {
		mod := buildWasmModule(ep, "memory")
		exports, err := ValidateExports(mod)
		if err != nil {
			t.Fatalf("ValidateExports(%s): %v", ep, err)
		}
		found := false
		for _, e := range exports {
			if e == ep {
				found = true
			}
		}
		if !found {
			t.Errorf("export %s missing from %v", ep, exports)
		}
		if err := ValidateEntryPoints(mod); err != nil {
			t.Errorf("%s should satisfy entry-point validation: %v", ep, err)
		}
	}

	noEP := buildWasmModule("memory", "other_fn")
	err := ValidateEntryPoints(noEP)
	if err == nil || !strings.Contains(err.Error(), "entry point") {
		t.Fatalf("module without entry point must fail, got %v", err)
	}
	if !strings.Contains(err.Error(), "memory") {
		t.Errorf("error should list found exports: %v", err)
	}

	if _, err := ValidateExports([]byte("garbage")); err == nil {
		t.Error("invalid wasm should error in ValidateExports")
	}
}

func TestComputeDeterminismHash(t *testing.T) {
	m1 := buildWasmModule("handler")
	m2 := buildWasmModule("handler")
	if ComputeDeterminismHash(m1) != ComputeDeterminismHash(m2) {
		t.Error("identical modules must hash identically")
	}
	if ComputeDeterminismHash(m1) == ComputeDeterminismHash(buildWasmModule("main")) {
		t.Error("different modules must hash differently")
	}
	if len := len(ComputeDeterminismHash(m1)); len != 64 {
		t.Errorf("hash length = %d, want 64 hex chars", len)
	}
}

func TestGetWasmInfo(t *testing.T) {
	mod := buildWasmModule("handler")
	info, err := GetWasmInfo(mod)
	if err != nil {
		t.Fatal(err)
	}
	if info["size"] != len(mod) {
		t.Errorf("size = %v, want %d", info["size"], len(mod))
	}
	if info["export"] != true {
		t.Errorf("export section not detected: %v", info)
	}
	if info["custom"] != true {
		t.Errorf("custom section not detected: %v", info)
	}
	if info["hash"] == "" {
		t.Error("hash missing from info")
	}
	if _, ok := info["timestamp"]; !ok {
		t.Error("timestamp missing from info")
	}

	if _, err := GetWasmInfo([]byte("junk")); err == nil {
		t.Error("GetWasmInfo on junk must error")
	}
}

func TestGenerateCargoTomlContainsEssentials(t *testing.T) {
	for _, mode := range []string{"deterministic", "complex", "compatible"} {
		toml := generateCargoToml(mode)
		for _, want := range []string{`[package]`, `[lib]`, `crate-type = ["cdylib"]`, "[dependencies]", "serde_json"} {
			if !strings.Contains(toml, want) {
				t.Errorf("mode %s: Cargo.toml missing %q", mode, want)
			}
		}
	}

	// Complex/compatible mode pulls in the extra capability crates.
	extra := generateCargoToml("complex")
	for _, want := range []string{"csv", "sha2", "base64", "chrono"} {
		if !strings.Contains(extra, want) {
			t.Errorf("complex mode Cargo.toml missing %q", want)
		}
	}
	basic := generateCargoToml("deterministic")
	if strings.Contains(basic, "chrono") {
		t.Error("deterministic mode should not include chrono")
	}
}
