package codegen

import (
	"strings"
	"testing"
)

// TestImportSetCollapsesRepeatedModule pins the dedupe behaviour that keeps
// output stable when many fields reference one external file.
func TestImportSetCollapsesRepeatedModule(t *testing.T) {
	set := NewImportSet()
	first := set.Add("./address_type", "common_v1_address_type")
	second := set.Add("./address_type", "common_v1_address_type")

	if first != "common_v1_address_type" || second != first {
		t.Fatalf("aliases differ: %q / %q", first, second)
	}
	f := NewFile("// header\n")
	f.AddImport("./address_type", first)
	f.AddImport("./address_type", first)
	if got := strings.Count(f.WriteString(), "import type * as"); got != 1 {
		t.Errorf("expected exactly one import, got %d:\n%s", got, f.WriteString())
	}
}

// TestBodyAndImports checks that imports are written in module order while the
// body accessor exposes only the rendered body.
func TestBodyAndImports(t *testing.T) {
	f := NewFile("// header\n")
	f.AddImport("./z", "z_ns")
	f.AddImport("./a", "a_ns")
	f.P("export const x = 1;")

	if got := f.Body(); got != "export const x = 1;\n" {
		t.Errorf("Body() = %q", got)
	}
	out := f.WriteString()
	if strings.Index(out, `from "./a"`) > strings.Index(out, `from "./z"`) {
		t.Errorf("imports are not sorted:\n%s", out)
	}
}

// TestImportSetResolvesAliasCollisions covers the folding hazard: a.b/c.proto
// and a/b.c.proto both fold to a_b_c_type, and duplicate bindings would not
// compile.
func TestImportSetResolvesAliasCollisions(t *testing.T) {
	set := NewImportSet()
	first := set.Add("./a.b/c_type", "a_b_c_type")
	second := set.Add("./a/b.c_type", "a_b_c_type")

	if first != "a_b_c_type" {
		t.Errorf("first alias = %q, want a_b_c_type", first)
	}
	if second == first {
		t.Errorf("colliding modules got the same alias %q", second)
	}
	if second != "a_b_c_type_2" {
		t.Errorf("second alias = %q, want a_b_c_type_2", second)
	}

	f := NewFile("// header\n")
	f.AddImport("./a.b/c_type", first)
	f.AddImport("./a/b.c_type", second)
	out := f.WriteString()
	for _, want := range []string{
		`import type * as a_b_c_type from "./a.b/c_type";`,
		`import type * as a_b_c_type_2 from "./a/b.c_type";`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
