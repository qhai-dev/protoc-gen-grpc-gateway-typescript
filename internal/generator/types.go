package generator

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/codegen"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/model"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/naming"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/plan"
)

// TypesGenerator renders the message and enum declarations of one proto file
// into the file that will also carry its HTTP client.
type TypesGenerator struct {
	cfg *config.Options
}

// NewTypesGenerator starts a types generator.
func NewTypesGenerator(cfg *config.Options) *TypesGenerator {
	return &TypesGenerator{cfg: cfg}
}

// Generate writes the type declarations for one proto file and returns the file
// plus the renderer bound to it. The plan supplies the declarations, imports
// and helper decisions; the client generator reuses the renderer, so a service
// signature references a sibling type by its local name and imports stay in
// one place.
func (g *TypesGenerator) Generate(fp *plan.FilePlan) (*codegen.File, *Renderer, error) {
	w := &typesWriter{
		cfg:   g.cfg,
		file:  codegen.NewFile(naming.Header(pluginName, fp.ProtoPath)),
		local: map[protoreflect.FullName]string{},
	}
	for _, imp := range fp.Imports {
		w.file.AddImport(imp.Module, imp.Alias)
	}
	for _, d := range fp.Declarations {
		switch d.Kind {
		case plan.DeclarationMessage:
			w.local[d.Message.FullName] = d.Message.TSQualifiedName()
		case plan.DeclarationEnum:
			w.local[d.Enum.FullName] = d.Enum.TSQualifiedName()
		}
	}
	w.render = NewRenderer(fp, w.local)

	w.writeDeclTree(buildDeclTree(fp.Declarations))
	if w.err != nil {
		return nil, nil, w.err
	}
	return w.file, w.render, nil
}

// declNode is one declaration or namespace in the type declaration tree.
// Namespace nodes are synthetic when a parent message was pruned but one of
// its nested declarations was retained.
type declNode struct {
	decl     *plan.Declaration
	name     string
	children []*declNode
}

// buildDeclTree groups declarations by their TSPath so nested types are
// rendered inside the namespace of their enclosing message.
func buildDeclTree(decls []plan.Declaration) []*declNode {
	var roots []*declNode
	byPath := map[string]*declNode{}
	var ensure func(parts []string) *declNode
	ensure = func(parts []string) *declNode {
		key := strings.Join(parts, ".")
		if n, ok := byPath[key]; ok {
			return n
		}
		n := &declNode{name: parts[len(parts)-1]}
		byPath[key] = n
		if len(parts) == 1 {
			roots = append(roots, n)
		} else {
			parent := ensure(parts[:len(parts)-1])
			parent.children = append(parent.children, n)
		}
		return n
	}
	for i := range decls {
		d := &decls[i]
		parts := declarationTSPath(d)
		n := ensure(parts)
		n.decl = d
	}
	return roots
}

func declarationTSPath(d *plan.Declaration) []string {
	switch d.Kind {
	case plan.DeclarationMessage:
		if len(d.Message.TSPath) > 0 {
			return d.Message.TSPath
		}
		return []string{d.Message.TSName}
	case plan.DeclarationEnum:
		if len(d.Enum.TSPath) > 0 {
			return d.Enum.TSPath
		}
		return []string{d.Enum.TSName}
	}
	return nil
}

// writeDeclTree emits declarations and namespace blocks in tree order.
func (w *typesWriter) writeDeclTree(nodes []*declNode) {
	for i, n := range nodes {
		if i > 0 {
			w.file.P("")
		}
		if n.decl != nil {
			switch n.decl.Kind {
			case plan.DeclarationMessage:
				w.writeMessage(n.decl.Message)
			case plan.DeclarationEnum:
				w.writeEnum(n.decl.Enum)
			}
		}
		if len(n.children) > 0 {
			if n.decl != nil {
				w.file.P("")
			}
			w.file.P("export namespace %s {", n.name)
			w.file.Indent(func() {
				w.writeDeclTree(n.children)
			})
			w.file.P("}")
		}
	}
}

// typesWriter holds the state of one file's type rendering pass.
type typesWriter struct {
	cfg    *config.Options
	file   *codegen.File
	render *Renderer
	// local maps every type declared in this file to its TypeScript name, so a
	// field can reference a type declared later without an import.
	local map[protoreflect.FullName]string
	// err holds the first rendering error; the output is discarded when set.
	err error
}

// writeEnum emits one enum declaration.
func (w *typesWriter) writeEnum(e *model.Enum) {
	w.comment(e.Comment, w.file.Depth())

	switch w.cfg.EnumStyle {
	case config.EnumStyleConst:
		w.file.P("export const %s = {", e.TSName)
		w.file.Indent(func() {
			for _, v := range e.Values {
				w.comment(v.Comment, w.file.Depth())
				w.file.P("%s: %q,", v.Name, v.Name)
			}
		})
		w.file.P("} as const;")
		w.file.P("")
		w.file.P("export type %s = (typeof %s)[keyof typeof %s];", e.TSName, e.TSName, e.TSName)

	case config.EnumStyleEnum:
		w.file.P("export enum %s {", e.TSName)
		w.file.Indent(func() {
			for _, v := range e.Values {
				w.comment(v.Comment, w.file.Depth())
				w.file.P("%s = %q,", v.Name, v.Name)
			}
		})
		w.file.P("}")

	default: // union
		w.file.P("export type %s =", e.TSName)
		w.file.Indent(func() {
			for i, v := range e.Values {
				if i == len(e.Values)-1 {
					w.file.P("| %q;", v.Name)
					continue
				}
				w.file.P("| %q", v.Name)
			}
		})
	}
}

// writeMessage emits one message declaration.
func (w *typesWriter) writeMessage(m *model.Message) {
	w.comment(m.Comment, w.file.Depth())

	if w.cfg.OneofStyle == config.OneofStyleUnion && len(m.Oneofs) > 0 {
		w.writeOneofUnion(m)
	} else {
		w.writeFlatObject(m)
	}
}

// writeFlatObject emits the plain object form: every field optional.
func (w *typesWriter) writeFlatObject(m *model.Message) {
	if len(m.Fields) == 0 {
		// An empty message is `{}` on the wire, which leaves no members to name.
		w.file.P("export type %s = Record<string, never>;", m.TSName)
		return
	}
	w.file.P("export type %s = {", m.TSName)
	w.file.Indent(func() {
		for _, f := range plan.RenderedFields(m, w.cfg) {
			w.comment(f.Comment, w.file.Depth())
			w.file.P("%s?: %s;", codegen.Property(f.Name), w.fieldType(f))
		}
	})
	w.file.P("};")
}

// writeOneofUnion emits the mutually exclusive union form: a member of a oneof
// becomes an alternative that sets it and forbids its siblings with `?: never`.
//
// proto3 has an important case the union must represent: a oneof may be *unset*, and
// the wire form is then simply the message with none of those fields present. So every
// group's union includes a "no member chosen" arm. Without it, a response that leaves
// the oneof unset would not type-check against its own generated type, which is the
// situation a server returning an unstamped Book would create.
//
// Several oneofs in one message must not be combined as a cartesian product: proto3
// allows a member of one group to be set while another group stays unset, and the
// product can express neither that combination nor a single group's all-unset arm.
// Each group therefore contributes its own union, and the groups are intersected.
func (w *typesWriter) writeOneofUnion(m *model.Message) {
	plain, groups := plan.SplitOneofs(m)
	if len(groups) == 0 {
		// Every oneof has at most one member, where "set" and "unset" are already
		// an optional property.
		w.writeFlatObject(m)
		return
	}
	if len(groups) == 1 {
		w.writeSingleOneofUnion(m.TSName, plain, groups[0].Fields)
		return
	}
	w.writeIntersectionUnion(m.TSName, plain, groups)
}

// writeSingleOneofUnion emits the one-group form, which is linear in the number of
// members and leaves the documented output for the common case unchanged.
func (w *typesWriter) writeSingleOneofUnion(name string, plain, members []*model.Field) {
	w.file.P("export type %s =", name)
	w.file.Indent(func() {
		for _, f := range members {
			w.writeArm(plain, members, []*model.Field{f}, "")
		}
		// The all-unset arm: every oneof member is absent. This is the shape of a
		// message whose oneof was never set, which proto3 permits.
		w.writeArm(plain, members, nil, ";")
	})
}

// writeIntersectionUnion emits one union per oneof and intersects them with the
// plain fields. Each group stays independent, so `{ a1 }`, `{ b2 }` and `{}` are
// all valid while two members of the same group remain mutually exclusive. The
// output grows with the number of members, not their product.
func (w *typesWriter) writeIntersectionUnion(name string, plain []*model.Field, groups []*model.Oneof) {
	prefix := "export type " + name + " = "
	if len(plain) > 0 {
		w.file.P("%s{", prefix)
		w.file.Indent(func() {
			for _, f := range plain {
				w.file.P("%s?: %s;", codegen.Property(f.Name), w.fieldType(f))
			}
		})
	}
	for i, o := range groups {
		switch {
		case i > 0:
			w.file.P(") & (")
		case len(plain) > 0:
			w.file.P("} & (")
		default:
			w.file.P("%s(", prefix)
		}
		w.file.Indent(func() {
			for _, f := range o.Fields {
				w.writeArm(nil, o.Fields, []*model.Field{f}, "")
			}
			w.writeArm(nil, o.Fields, nil, "")
		})
	}
	w.file.P(");")
}

// writeArm emits one alternative of a oneof union. Passing an empty set produces the
// arm in which no oneof member is set, which proto3 permits.
func (w *typesWriter) writeArm(plain, members, set []*model.Field, terminator string) {
	chosen := make(map[string]bool, len(set))
	for _, f := range set {
		chosen[f.Name] = true
	}

	w.file.P("| {")
	w.file.Indent(func() {
		for _, f := range plain {
			w.file.P("%s?: %s;", codegen.Property(f.Name), w.fieldType(f))
		}
		for _, f := range set {
			w.file.P("%s: %s;", codegen.Property(f.Name), w.fieldType(f))
		}
		for _, f := range members {
			if chosen[f.Name] {
				continue
			}
			w.file.P("%s?: never;", codegen.Property(f.Name))
		}
	})
	if terminator == "" {
		w.file.P("}")
		return
	}
	w.file.P("}%s", terminator)
}

// fieldType renders a field's TypeScript type.
func (w *typesWriter) fieldType(f *model.Field) string {
	if w.err != nil {
		return ""
	}
	typ, err := w.render.Type(f.Type, f.Cardinality == model.Repeated)
	if err != nil {
		w.err = fmt.Errorf("field %s: %w", f.ProtoName, err)
		return ""
	}
	return typ
}

// comment writes a JSDoc block at the current indent level.
func (w *typesWriter) comment(text string, depth int) {
	if !w.cfg.EmitComment {
		return
	}
	doc := codegen.JSDoc(text, strings.Repeat("  ", depth))
	if doc == "" {
		return
	}
	// JSDoc is rendered with its own indent, so it must not be re-indented.
	w.file.PVerbatim(doc)
}
