package generator

import (
	"bytes"
	"fmt"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/codegen"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/model"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/naming"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/plan"
)

// TypesGenerator renders the message and enum declarations of one proto file
// into the file that will also carry its HTTP client.
type TypesGenerator struct{}

// NewTypesGenerator starts a types generator.
func NewTypesGenerator() *TypesGenerator {
	return &TypesGenerator{}
}

// Generate writes the type declarations for one proto file and returns the file
// plus the renderer bound to it. The plan supplies the declarations, imports
// and helper decisions; the client generator reuses the renderer, so a service
// signature references a sibling type by its local name and imports stay in
// one place.
func (g *TypesGenerator) Generate(fp *plan.FilePlan) (*codegen.File, *Renderer, error) {
	file := codegen.NewFile(naming.Header(pluginName, fp.ProtoPath))
	local := map[protoreflect.FullName]string{}
	for _, imp := range fp.Imports {
		file.AddImport(imp.Module, imp.Alias)
	}
	for _, d := range fp.Declarations {
		switch d.Kind {
		case plan.DeclarationMessage:
			local[d.Message.FullName] = d.Message.TSQualifiedName()
		case plan.DeclarationEnum:
			local[d.Enum.FullName] = d.Enum.TSQualifiedName()
		}
	}
	render := NewRenderer(fp, local)

	b := &typesBuilder{render: render}
	view := typesView{Nodes: b.nodes(buildDeclTree(fp.Declarations), 0)}
	if b.err != nil {
		return nil, nil, b.err
	}
	if len(view.Nodes) > 0 {
		var buf bytes.Buffer
		if err := typesTemplate.Execute(&buf, view); err != nil {
			return nil, nil, err
		}
		file.PVerbatim(buf.String())
	}
	return file, render, nil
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

// typesView is the data the types template renders.
type typesView struct {
	Nodes []declView
}

// declView is one enum, message, or namespace node in the declaration tree.
type declView struct {
	Kind     string
	Name     string
	Comment  string
	Depth    int
	Values   []enumValueView
	Empty    bool
	Oneof    string
	Fields   []fieldView
	Plain    []fieldView
	Groups   []oneofGroupView
	Children []declView
}

type enumValueView struct {
	Comment string
	Name    string
	Depth   int
}

type fieldView struct {
	Comment  string
	Name     string
	Type     string
	Depth    int
	Optional bool
}

type oneofGroupView struct {
	Arms []armView
}

type armView struct {
	Depth      int
	Terminator string
	Fields     []armFieldView
}

type armFieldView struct {
	Name     string
	Type     string
	Depth    int
	Optional bool
	Never    bool
}

// typesBuilder converts a declaration tree into template data.
type typesBuilder struct {
	render *Renderer
	err    error
}

func (b *typesBuilder) nodes(nodes []*declNode, depth int) []declView {
	out := make([]declView, 0, len(nodes))
	for _, n := range nodes {
		v := declView{Name: n.name, Depth: depth}
		if n.decl != nil {
			switch n.decl.Kind {
			case plan.DeclarationMessage:
				v.Kind = "message"
				v.Comment = n.decl.Message.Comment
				b.message(&v, n.decl.Message)
			case plan.DeclarationEnum:
				v.Kind = "enum"
				v.Comment = n.decl.Enum.Comment
				for _, value := range n.decl.Enum.Values {
					v.Values = append(v.Values, enumValueView{
						Comment: value.Comment,
						Name:    value.Name,
						Depth:   depth + 1,
					})
				}
			}
		} else {
			v.Kind = "namespace"
		}
		if len(n.children) > 0 {
			v.Children = b.nodes(n.children, depth+1)
		}
		out = append(out, v)
	}
	return out
}

func (b *typesBuilder) message(v *declView, m *model.Message) {
	if len(m.Oneofs) > 0 {
		plain, groups := plan.SplitOneofs(m)
		if len(groups) > 0 {
			if len(groups) == 1 {
				v.Oneof = "single"
				v.Groups = []oneofGroupView{b.singleGroup(plain, groups[0].Fields, v.Depth)}
				return
			}
			v.Oneof = "intersection"
			for _, f := range plain {
				v.Plain = append(v.Plain, fieldView{
					Name:     f.Name,
					Type:     b.fieldType(f),
					Depth:    v.Depth + 1,
					Optional: !f.Required,
				})
			}
			for _, o := range groups {
				v.Groups = append(v.Groups, b.intersectionGroup(o.Fields, v.Depth))
			}
			return
		}
	}

	v.Oneof = "plain"
	if len(m.Fields) == 0 {
		v.Empty = true
		return
	}
	for _, f := range plan.RenderedFields(m) {
		v.Fields = append(v.Fields, fieldView{
			Comment:  f.Comment,
			Name:     f.Name,
			Type:     b.fieldType(f),
			Depth:    v.Depth + 1,
			Optional: !f.Required,
		})
	}
}

func (b *typesBuilder) singleGroup(plain, members []*model.Field, depth int) oneofGroupView {
	var g oneofGroupView
	for _, f := range members {
		g.Arms = append(g.Arms, b.arm(plain, members, []*model.Field{f}, depth+1, ""))
	}
	g.Arms = append(g.Arms, b.arm(plain, members, nil, depth+1, ";"))
	return g
}

func (b *typesBuilder) intersectionGroup(members []*model.Field, depth int) oneofGroupView {
	var g oneofGroupView
	for _, f := range members {
		g.Arms = append(g.Arms, b.arm(nil, members, []*model.Field{f}, depth+1, ""))
	}
	g.Arms = append(g.Arms, b.arm(nil, members, nil, depth+1, ""))
	return g
}

func (b *typesBuilder) arm(plain, members, set []*model.Field, depth int, terminator string) armView {
	chosen := make(map[string]bool, len(set))
	for _, f := range set {
		chosen[f.Name] = true
	}
	a := armView{Depth: depth, Terminator: terminator}
	for _, f := range plain {
		a.Fields = append(a.Fields, armFieldView{
			Name:     f.Name,
			Type:     b.fieldType(f),
			Depth:    depth + 1,
			Optional: !f.Required,
		})
	}
	for _, f := range set {
		a.Fields = append(a.Fields, armFieldView{
			Name:  f.Name,
			Type:  b.fieldType(f),
			Depth: depth + 1,
		})
	}
	for _, f := range members {
		if chosen[f.Name] {
			continue
		}
		a.Fields = append(a.Fields, armFieldView{
			Name:  f.Name,
			Depth: depth + 1,
			Never: true,
		})
	}
	return a
}

// fieldType renders a field's TypeScript type.
func (b *typesBuilder) fieldType(f *model.Field) string {
	if b.err != nil {
		return ""
	}
	typ, err := b.render.Type(f.Type, f.Cardinality == model.Repeated)
	if err != nil {
		b.err = fmt.Errorf("field %s: %w", f.ProtoName, err)
		return ""
	}
	return typ
}
