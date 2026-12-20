// Package codegen renders TypeScript source with stable formatting: deterministic
// import ordering, deterministic declaration order, and no environment-dependent
// output.
package codegen

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Import is one namespace import statement.
type Import struct {
	Module string
	Alias  string
}

// ImportSet assigns namespace import aliases in first-use order. The plan uses
// it to decide imports before rendering; File stores the finished imports.
//
// Two different modules can fold to the same base alias (`a.b/c_type` and
// `a/b.c_type` both become `a_b_c_type`); the second module then gets a numeric
// suffix so the file keeps compiling.
type ImportSet struct {
	modules map[string]string
	aliases map[string]string
}

// NewImportSet starts an empty import table.
func NewImportSet() *ImportSet {
	return &ImportSet{
		modules: map[string]string{},
		aliases: map[string]string{},
	}
}

// Reserve marks identifiers as taken so Add does not assign them to an import.
// The plan reserves local declarations and generated helpers before it asks
// for aliases.
func (s *ImportSet) Reserve(names ...string) {
	for _, name := range names {
		if name == "" {
			continue
		}
		if _, taken := s.aliases[name]; !taken {
			s.aliases[name] = ""
		}
	}
}

// Add records a module under baseAlias and returns the alias actually assigned.
// Repeated calls for the same module return the existing alias.
func (s *ImportSet) Add(module, baseAlias string) string {
	if alias, ok := s.modules[module]; ok {
		return alias
	}
	unique := baseAlias
	for n := 2; ; n++ {
		if owner, taken := s.aliases[unique]; !taken || owner == module {
			break
		}
		unique = fmt.Sprintf("%s_%d", baseAlias, n)
	}
	s.aliases[unique] = module
	s.modules[module] = unique
	return unique
}

// Alias returns the alias already assigned to a module.
func (s *ImportSet) Alias(module string) (string, bool) {
	alias, ok := s.modules[module]
	return alias, ok
}

// File accumulates the body of one generated file and the imports it needs.
type File struct {
	header  string
	imports map[string]*Import
	body    strings.Builder
	indent  int
}

// NewFile starts a generated file with the standard contract header.
func NewFile(header string) *File {
	return &File{
		header:  header,
		imports: map[string]*Import{},
	}
}

// AddImport records `import type * as alias from "module"`. The plan has
// already chosen the alias; repeated calls for the same module are collapsed.
func (f *File) AddImport(module, alias string) {
	if _, ok := f.imports[module]; ok {
		return
	}
	f.imports[module] = &Import{Module: module, Alias: alias}
}

// Body returns the accumulated body without the header or imports.
func (f *File) Body() string {
	return f.body.String()
}

// P writes one line at the current indent level. With no args the format string
// is used verbatim; an empty line becomes a newline.
func (f *File) P(format string, args ...any) {
	line := format
	if len(args) > 0 {
		line = fmt.Sprintf(format, args...)
	}
	f.writeIndented(line)
}

// PRaw writes a multi-line block, indenting every non-empty line. Used for
// content the caller has already formatted but not indented.
func (f *File) PRaw(block string) {
	for _, line := range strings.Split(strings.TrimRight(block, "\n"), "\n") {
		f.writeIndented(line)
	}
}

// PVerbatim writes a multi-line block exactly as given: the caller has already
// applied indentation to every line. Used for JSDoc, whose continuation lines
// carry their own indent.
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
		for _, m := range slices.Sorted(maps.Keys(f.imports)) {
			fmt.Fprintf(&b, "import type * as %s from %q;\n", f.imports[m].Alias, m)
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
