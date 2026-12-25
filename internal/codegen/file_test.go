package codegen

import "testing"

func TestFileWriteString(t *testing.T) {
	f := NewFile("// header\n")
	f.AddImport("z/module", "Z")
	f.AddImport("a/module", "A")
	f.AddImport("a/module", "Other")
	f.P("export type Foo = {")
	f.Indent(func() {
		f.P("id: string;")
		f.P("")
		f.P("name: string;")
	})
	f.P("};")

	want := "// header\n\n" +
		"import type * as A from \"a/module\";\n" +
		"import type * as Z from \"z/module\";\n\n" +
		"export type Foo = {\n  id: string;\n\n  name: string;\n};\n"
	if got := f.WriteString(); got != want {
		t.Errorf("WriteString mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFileEmpty(t *testing.T) {
	f := NewFile("// header\n")
	if !f.Empty() {
		t.Error("new file must be empty")
	}
	f.PVerbatim("body\n")
	if f.Empty() {
		t.Error("file with body must not be empty")
	}
}
