package vdf

import (
	"errors"
	"reflect"
	"testing"
)

// toMap flattens an Object into nested maps so tests can compare whole trees
// with reflect.DeepEqual, the way the TypeScript tests used assertEquals.
func toMap(o *Object) map[string]any {
	m := map[string]any{}
	for _, e := range o.Entries {
		if e.Object != nil {
			m[e.Key] = toMap(e.Object)
		} else {
			m[e.Key] = e.Value
		}
	}
	return m
}

// The first six cases are ported from cache-parser.test.ts.
func TestParse(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  map[string]any
	}{
		{
			name:  "basic key-value parsing",
			input: "\"key1\"\n{\n\t\"value1\"\t\"data1\"\n}",
			want:  map[string]any{"key1": map[string]any{"value1": "data1"}},
		},
		{
			name:  "nested structure parsing",
			input: "root\n{\n\tkey1\n\t{\n\t\tvalue1\tdata1\n\t}\n\tkey2\tdata2\n}",
			want: map[string]any{"root": map[string]any{
				"key1": map[string]any{"value1": "data1"},
				"key2": "data2",
			}},
		},
		{
			name:  "handles quoted values",
			input: "key1\n{\n\tvalue1\t\"quoted data\"\n}",
			want:  map[string]any{"key1": map[string]any{"value1": "quoted data"}},
		},
		{
			name:  "handles multiple siblings",
			input: "root\n{\n\tsibling1\n\t{\n\t\tkey1\tvalue1\n\t}\n\tsibling2\n\t{\n\t\tkey2\tvalue2\n\t}\n}",
			want: map[string]any{"root": map[string]any{
				"sibling1": map[string]any{"key1": "value1"},
				"sibling2": map[string]any{"key2": "value2"},
			}},
		},
		{
			name:  "windows line endings",
			input: "key1\r\n{\r\n\tvalue1\tdata1\r\n}",
			want:  map[string]any{"key1": map[string]any{"value1": "data1"}},
		},
		{
			name:  "unix line endings",
			input: "key1\n{\n\tvalue1\tdata1\n}",
			want:  map[string]any{"key1": map[string]any{"value1": "data1"}},
		},
		// New cases: things real Steam files contain that the line-based parser
		// could not handle.
		{
			name: "comments and same-line braces (compatibilitytool.vdf style)",
			input: `"compatibilitytools"
{
  "compat_tools"
  {
    "GE-Proton10-25" // Internal name of this tool
    {
      // a comment line
      "install_path" "."
      "display_name" "GE-Proton10-25"
    }
  }
}`,
			want: map[string]any{"compatibilitytools": map[string]any{
				"compat_tools": map[string]any{
					"GE-Proton10-25": map[string]any{"install_path": ".", "display_name": "GE-Proton10-25"},
				},
			}},
		},
		{
			name:  "escaped characters",
			input: `"a" { "path" "C:\\Games\\Steam" "q" "say \"hi\"" }`,
			want:  map[string]any{"a": map[string]any{"path": `C:\Games\Steam`, "q": `say "hi"`}},
		},
		{
			name:  "newline and tab escapes",
			input: `"a" { "k" "one\ntwo\tthree" }`,
			want:  map[string]any{"a": map[string]any{"k": "one\ntwo\tthree"}},
		},
		{
			name:  "unknown escapes are kept as written",
			input: `"a" { "path" "D:\Program Files\Steam" }`,
			want:  map[string]any{"a": map[string]any{"path": `D:\Program Files\Steam`}},
		},
		{
			name:  "conditionals are skipped",
			input: `"a" { "k" "v" [$WIN32] "k2" "v2" }`,
			want:  map[string]any{"a": map[string]any{"k": "v", "k2": "v2"}},
		},
		{
			name:  "byte order mark",
			input: "\uFEFF\"a\" { \"k\" \"v\" }",
			want:  map[string]any{"a": map[string]any{"k": "v"}},
		},
		{
			name:  "empty value",
			input: `"a" { "label" "" }`,
			want:  map[string]any{"a": map[string]any{"label": ""}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.input)
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if !reflect.DeepEqual(toMap(got), tt.want) {
				t.Errorf("Parse() = %#v, want %#v", toMap(got), tt.want)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := Parse(""); !errors.Is(err, ErrEmpty) {
		t.Errorf("Parse(\"\") error = %v, want ErrEmpty", err)
	}
	bad := map[string]string{
		"unclosed brace":    `"a" { "k" "v"`,
		"stray close brace": `"a" "b" }`,
		"unterminated str":  `"a" { "k" "v }`,
		"missing value":     `"a"`,
		"unterminated cond": `"a" { "k" "v" [$WIN32 }`,
		"brace for key":     `{ "k" "v" }`,
	}
	for name, input := range bad {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(input); err == nil {
				t.Errorf("Parse(%q) expected an error", input)
			}
		})
	}
}

func TestLookupIsCaseInsensitive(t *testing.T) {
	obj, err := Parse(`"InstallConfigStore" { "Software" { "valve" { "Steam" { "x" "1" } } } }`)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := obj.String("installconfigstore", "Software", "Valve", "steam", "X")
	if !ok || got != "1" {
		t.Errorf("String() = %q, %v; want \"1\", true", got, ok)
	}
	if _, ok := obj.Lookup("InstallConfigStore", "Missing"); ok {
		t.Error("Lookup() found a missing key")
	}
}

func TestGetLastDuplicateWins(t *testing.T) {
	obj, err := Parse(`"k" "first" "k" "second"`)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := obj.String("k"); v != "second" {
		t.Errorf("String(k) = %q, want second", v)
	}
}
