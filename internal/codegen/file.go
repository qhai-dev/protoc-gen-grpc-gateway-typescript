// Package codegen accumulates generated TypeScript source with stable
// formatting: deterministic import order and deterministic declaration order.
package codegen

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// File accumulates one generated file: a header, sorted imports and a body.
type File struct {
	header  string
	imports map[string]string // module -> alias
	body    strings.Builder
	indent  int
}

// NewFile starts a generated file with the given header.
func NewFile(header string) *File {
	return &File{
		header:  header,
		imports: map[string]string{},
	}
}

// AddImport records `import type * as alias from "module"`. Repeated calls for
// the same module are collapsed; the first alias wins.
func (f *File) AddImport(module, alias string) {
	if _, ok := f.imports[module]; !ok {
		f.imports[module] = alias
	}
}

// Body returns the accumulated body without the header or imports.
func (f *File) Body() string {
	return f.body.String()
}

// P writes one line at the current indent level.
func (f *File) P(format string, args ...any) {
	line := format
	if len(args) > 0 {
		line = fmt.Sprintf(format, args...)
	}
	f.writeIndented(line)
}

// PRaw writes a multi-line block, indenting every line.
func (f *File) PRaw(block string) {
	for _, line := range strings.Split(strings.TrimRight(block, "\n"), "\n") {
		f.writeIndented(line)
	}
}

// PVerbatim writes a block whose lines already carry their own indentation.
func (f *File) PVerbatim(block string) {
	f.body.WriteString(strings.TrimRight(block, "\n"))
	f.body.WriteString("\n")
}

func (f *File) writeIndented(line string) {
	if line == "" {
		f.body.WriteString("\n")
		return
	}
	f.body.WriteString(strings.Repeat("  ", f.indent))
	f.body.WriteString(line)
	f.body.WriteString("\n")
}

// Indent runs fn one level deeper.
func (f *File) Indent(fn func()) {
	f.indent++
	defer func() { f.indent-- }()
	fn()
}

// Empty reports whether nothing but the header has been written.
func (f *File) Empty() bool {
	return strings.TrimSpace(f.body.String()) == ""
}

// WriteString renders the complete file: header, sorted imports, body.
func (f *File) WriteString() string {
	var b strings.Builder
	b.WriteString(f.header)

	if len(f.imports) > 0 {
		b.WriteString("\n")
		for _, module := range slices.Sorted(maps.Keys(f.imports)) {
			fmt.Fprintf(&b, "import type * as %s from %q;\n", f.imports[module], module)
		}
		b.WriteString("\n")
	}

	body := strings.TrimRight(f.body.String(), "\n")
	if body != "" {
		b.WriteString(body)
		b.WriteString("\n")
	}
	return b.String()
}
