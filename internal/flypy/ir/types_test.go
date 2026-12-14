package ir

import (
	"strings"
	"testing"
)

func strPtr(b string) *IRType { t := IRType{Base: b}; return &t }

func TestIRTypeString(t *testing.T) {
	cases := []struct {
		name string
		typ  IRType
		want string
	}{
		{"plain int", IRType{Base: "int"}, "int"},
		{"plain string", IRType{Base: "string"}, "string"},
		{"none", IRTypeNone, "none"},
		{"unknown", IRTypeUnknown, "unknown"},
		{"list of string", IRType{Base: "list", Element: &IRTypeString}, "list[string]"},
		{"nested list", IRType{Base: "list", Element: strPtr("list")}, "list[list]"},
		{
			"dict with key",
			IRType{Base: "dict", Key: &IRTypeString, Element: &IRTypeInt},
			"dict[string,int]",
		},
		{
			"dict without key defaults to string",
			IRType{Base: "dict", Element: &IRTypeInt},
			"dict[string,int]",
		},
		{
			"nested dict value",
			IRType{Base: "dict", Key: &IRTypeString, Element: strPtr("list")},
			"dict[string,list]",
		},
		// Non-container with Element set falls back to base name.
		{"weird base with element", IRType{Base: "object", Element: &IRTypeString}, "object"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.typ.String(); got != tc.want {
				t.Errorf("String() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIRTypeEquals(t *testing.T) {
	base := IRType{Base: "int"}
	if !base.Equals(IRType{Base: "int"}) {
		t.Error("identical scalars must be equal")
	}
	if base.Equals(IRType{Base: "float"}) {
		t.Error("different bases must differ")
	}

	input := IRType{Base: "string", IsInput: true}
	if input.Equals(IRType{Base: "string"}) || (IRType{Base: "string"}).Equals(input) {
		t.Error("IsInput flag must participate in equality")
	}

	// Containers compare element and key recursively.
	l1 := IRType{Base: "list", Element: &IRTypeInt}
	l2 := IRType{Base: "list", Element: &IRTypeInt}
	l3 := IRType{Base: "list", Element: &IRTypeString}
	if !l1.Equals(l2) {
		t.Error("same-element lists must be equal")
	}
	if l1.Equals(l3) {
		t.Error("different-element lists must differ")
	}
	if l1.Equals(IRType{Base: "list"}) {
		t.Error("typed list vs elementless list must differ")
	}

	d1 := IRType{Base: "dict", Key: &IRTypeString, Element: &IRTypeInt}
	d2 := IRType{Base: "dict", Key: &IRTypeString, Element: &IRTypeInt}
	d3 := IRType{Base: "dict", Key: &IRTypeInt, Element: &IRTypeInt}
	if !d1.Equals(d2) {
		t.Error("same dicts must be equal")
	}
	if d1.Equals(d3) {
		t.Error("different dict keys must differ")
	}
	if d1.Equals(IRType{Base: "dict", Element: &IRTypeInt}) {
		t.Error("keyed vs unkeyed dicts must differ")
	}

	// Deep nesting still compares.
	n1 := IRType{Base: "list", Element: &IRType{Base: "list", Element: &IRTypeInt}}
	n2 := IRType{Base: "list", Element: &IRType{Base: "list", Element: &IRTypeInt}}
	if !n1.Equals(n2) {
		t.Error("deeply nested identical types must be equal")
	}
}

func TestPredefinedTypesRender(t *testing.T) {
	cases := map[IRType]string{
		IRTypeInt:     "int",
		IRTypeFloat:   "float",
		IRTypeString:  "string",
		IRTypeBool:    "bool",
		IRTypeList:    "list[string]",
		IRTypeDict:    "dict[string,string]",
		IRTypeNone:    "none",
		IRTypeBytes:   "bytes",
		IRTypeObject:  "object",
		IRTypeUnknown: "unknown",
	}
	for typ, want := range cases {
		if got := typ.String(); got != want {
			t.Errorf("%v renders %q, want %q", typ.Base, got, want)
		}
	}
}

func TestOperationConstantsUnique(t *testing.T) {
	all := []string{
		OpAssign, OpReturn, OpCall, OpBinOp, OpUnaryOp, OpCompare, OpBoolOp,
		OpSubscript, OpDict, OpList, OpIf, OpFor, OpWhile, OpTry, OpRaise,
		OpCSVReader, OpCSVWriter, OpCSVReadRow, OpCSVWriteRow, OpCSVGetFieldnames,
		OpStringIO, OpBytesIO, OpIOWrite, OpIORead, OpIOGetValue, OpIOSeek, OpIOTell,
		OpReMatch, OpReSearch, OpReSub, OpReFindall, OpReSplit, OpReCompile,
		OpDatetimeParse, OpDatetimeFormat, OpDatetimeNow, OpTimedelta, OpDateAdd, OpDateSub,
		OpJSONLoads, OpJSONDumps,
		OpHashMD5, OpHashSHA256,
		OpBase64Encode, OpBase64Decode,
	}
	seen := map[string]bool{}
	for _, op := range all {
		if seen[op] {
			t.Errorf("duplicate operation constant %q", op)
		}
		seen[op] = true
		if strings.ContainsAny(op, " \t\n") {
			t.Errorf("operation constant %q contains whitespace", op)
		}
	}
	if len(seen) < 40 {
		t.Errorf("expected a rich op set, got %d", len(seen))
	}
}
