package plugin

import (
	"bytes"
	"strings"
	"text/template"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/codegen"
)

var templateFuncs = template.FuncMap{
	"indent": func(depth int) string {
		return strings.Repeat("  ", depth)
	},
	"jsdoc":    jsdoc,
	"property": property,
	"quote":    quote,
}

var typesTemplate = template.Must(
	template.New("types").Funcs(templateFuncs).Parse(typesTemplateText))

var clientTemplate = template.Must(
	template.New("client").Funcs(templateFuncs).Parse(clientTemplateText))

// buildDeclTree groups retained declarations by their TSPath so nested types
// render inside the namespace of their enclosing message.
func buildDeclTree(decls []declRef) []*Decl {
	var roots []*Decl
	byPath := map[string]*Decl{}
	var ensure func(parts []string) *Decl
	ensure = func(parts []string) *Decl {
		key := strings.Join(parts, ".")
		if n, ok := byPath[key]; ok {
			return n
		}
		n := &Decl{Kind: "namespace", Name: parts[len(parts)-1]}
		byPath[key] = n
		if len(parts) == 1 {
			roots = append(roots, n)
		} else {
			parent := ensure(parts[:len(parts)-1])
			parent.Children = append(parent.Children, n)
		}
		return n
	}
	for _, d := range decls {
		var parts []string
		switch d.kind {
		case "message":
			parts = d.message.TSPath
		case "enum":
			parts = d.enum.TSPath
		}
		if len(parts) == 0 {
			continue
		}
		n := ensure(parts)
		if d.kind == "message" {
			n.Kind = "message"
			n.message = d.message
		} else {
			n.Kind = "enum"
			n.enum = d.enum
		}
	}

	var fill func(nodes []*Decl, depth int)
	fill = func(nodes []*Decl, depth int) {
		for _, n := range nodes {
			n.Depth = depth
			switch n.Kind {
			case "enum":
				n.Name = n.enum.Name
				n.Comment = n.enum.Comment
				for _, v := range n.enum.Values {
					n.Values = append(n.Values, EnumValueView{
						Comment: v.Comment,
						Name:    v.Name,
						Depth:   depth + 1,
					})
				}
			case "message":
				n.Name = n.message.Name
				n.Comment = n.message.Comment
				fillMessageView(n, depth)
			}
			fill(n.Children, depth+1)
		}
	}
	fill(roots, 0)
	return roots
}

func fillMessageView(n *Decl, depth int) {
	m := n.message
	if len(m.Oneofs) > 0 {
		plain, groups := splitOneofs(m)
		if len(groups) > 0 {
			if len(groups) == 1 {
				n.Oneof = "single"
				n.Groups = []OneofGroupView{singleGroup(plain, groups[0].Fields, depth)}
				return
			}
			n.Oneof = "intersection"
			for _, f := range plain {
				n.Plain = append(n.Plain, fieldView(f, depth+1, !f.Required))
			}
			for _, o := range groups {
				n.Groups = append(n.Groups, intersectionGroup(o.Fields, depth))
			}
			return
		}
	}

	n.Oneof = "plain"
	if len(m.Fields) == 0 {
		n.Empty = true
		return
	}
	for _, f := range renderedFields(m) {
		n.Fields = append(n.Fields, fieldView(f, depth+1, !f.Required))
	}
}

func fieldView(f *Field, depth int, optional bool) FieldView {
	return FieldView{
		Comment:  f.Comment,
		Name:     f.Name,
		Type:     f.TSType,
		Depth:    depth,
		Optional: optional,
	}
}

func singleGroup(plain, members []*Field, depth int) OneofGroupView {
	var g OneofGroupView
	for _, f := range members {
		g.Arms = append(g.Arms, oneofArm(plain, members, []*Field{f}, depth+1, ""))
	}
	g.Arms = append(g.Arms, oneofArm(plain, members, nil, depth+1, ";"))
	return g
}

func intersectionGroup(members []*Field, depth int) OneofGroupView {
	var g OneofGroupView
	for _, f := range members {
		g.Arms = append(g.Arms, oneofArm(nil, members, []*Field{f}, depth+1, ""))
	}
	g.Arms = append(g.Arms, oneofArm(nil, members, nil, depth+1, ""))
	return g
}

func oneofArm(plain, members, set []*Field, depth int, terminator string) ArmView {
	chosen := make(map[*Field]bool, len(set))
	for _, f := range set {
		chosen[f] = true
	}
	a := ArmView{Depth: depth, Terminator: terminator}
	for _, f := range plain {
		a.Fields = append(a.Fields, ArmFieldView{
			Name:     f.Name,
			Type:     f.TSType,
			Depth:    depth + 1,
			Optional: !f.Required,
		})
	}
	for _, f := range set {
		a.Fields = append(a.Fields, ArmFieldView{
			Name:  f.Name,
			Type:  f.TSType,
			Depth: depth + 1,
		})
	}
	for _, f := range members {
		if chosen[f] {
			continue
		}
		a.Fields = append(a.Fields, ArmFieldView{
			Name:  f.Name,
			Depth: depth + 1,
			Never: true,
		})
	}
	return a
}

type typesView struct {
	Nodes []*Decl
}

type clientView struct {
	Services []*Service
}

// renderFile renders one prepared file into its final TypeScript text.
func renderFile(f *File) (string, error) {
	out := codegen.NewFile(f.Header)
	for _, imp := range f.Imports {
		out.AddImport(imp.Module, imp.Alias)
	}

	if len(f.Decls) > 0 {
		var buf bytes.Buffer
		if err := typesTemplate.Execute(&buf, typesView{Nodes: f.Decls}); err != nil {
			return "", err
		}
		out.PVerbatim(buf.String())
	}

	body := ""
	if len(f.Services) > 0 {
		var buf bytes.Buffer
		if err := clientTemplate.Execute(&buf, clientView{Services: f.Services}); err != nil {
			return "", err
		}
		body = buf.String()
	}

	writeSections(out, f, body)
	return out.WriteString(), nil
}

// writeSections assembles the final file from the prepared data: type
// declarations, the JsonValue alias they may reference, the transport helpers
// in their fixed order, then the client body.
func writeSections(file *codegen.File, f *File, body string) {
	if f.JSONValue {
		if !file.Empty() {
			file.P("")
		}
		writeJSONValue(file)
	}
	if body == "" {
		return
	}
	if !file.Empty() {
		file.P("")
	}
	if f.Transport {
		writeTransportTypes(file)
		file.P("")
	}
	if f.Streaming {
		writeStreamTransportTypes(file)
		file.P("")
	}
	file.PVerbatim(body)
}

const typesTemplateText = `{{define "decl" -}}
{{with jsdoc .Comment .Depth}}{{.}}
{{end}}{{if eq .Kind "enum"}}{{indent .Depth}}export enum {{.Name}} {
{{range .Values}}{{with jsdoc .Comment .Depth}}{{.}}
{{end}}{{indent .Depth}}{{.Name}} = {{printf "%q" .Name}},
{{end}}{{indent .Depth}}}
{{else if eq .Kind "message"}}{{if .Empty}}{{indent .Depth}}export type {{.Name}} = Record<string, never>;
{{else if eq .Oneof "plain"}}{{indent .Depth}}export type {{.Name}} = {
{{range .Fields}}{{with jsdoc .Comment .Depth}}{{.}}
{{end}}{{indent .Depth}}{{property .Name}}{{if .Optional}}?{{end}}: {{.Type}};
{{end}}{{indent .Depth}}};
{{else if eq .Oneof "single"}}{{indent .Depth}}export type {{.Name}} =
{{range .Groups}}{{range .Arms}}{{indent .Depth}}| {
{{range .Fields}}{{indent .Depth}}{{property .Name}}{{if .Never}}?: never;{{else if .Optional}}?: {{.Type}};{{else}}: {{.Type}};{{end}}
{{end}}{{indent .Depth}}}{{.Terminator}}
{{end}}{{end}}{{else if eq .Oneof "intersection"}}{{if .Plain}}{{indent .Depth}}export type {{.Name}} = {
{{range .Plain}}{{indent .Depth}}{{property .Name}}{{if .Optional}}?{{end}}: {{.Type}};
{{end}}{{else}}{{indent .Depth}}export type {{.Name}} = (
{{end}}{{range $gi, $g := .Groups}}{{if $gi}}{{indent $.Depth}}) & (
{{else if $.Plain}}{{indent $.Depth}}} & (
{{end}}{{range $g.Arms}}{{indent .Depth}}| {
{{range .Fields}}{{indent .Depth}}{{property .Name}}{{if .Never}}?: never;{{else if .Optional}}?: {{.Type}};{{else}}: {{.Type}};{{end}}
{{end}}{{indent .Depth}}}
{{end}}{{end}}{{indent .Depth}});
{{end}}{{end}}{{if .Children}}{{if ne .Kind "namespace"}}
{{end}}{{indent .Depth}}export namespace {{.Name}} {
{{range $i, $c := .Children}}{{if $i}}
{{end}}{{template "decl" $c}}{{end}}{{indent .Depth}}}
{{end}}{{end -}}
{{range $i, $n := .Nodes}}{{if $i}}
{{end}}{{template "decl" $n}}{{end}}`

const clientTemplateText = `{{define "service" -}}
{{if .HasGenerated}}{{range .SkipComments}}{{.}}
{{end}}{{with jsdoc .Comment 0}}{{.}}
{{end}}export class {{.Name}} {
  private readonly send: {{.Transport}};

  constructor(send: {{.Transport}}) {
    this.send = send;
  }
{{range .Methods}}
{{range .QuerySkipComments}}  {{.}}
{{end}}{{with jsdoc .Comment 1}}{{.}}
{{end}}  {{if .Async}}async {{end}}{{.Name}}({{.Params}}): {{.ReturnType}} {
{{if .HasQuery}}    const query = new URLSearchParams();
{{range .QueryFields}}{{if eq .Kind "map"}}    Object.entries({{.AccessExpr}} ?? {}).forEach(([key, value]) => {
      query.append({{.KeyTS}}, {{.Encode}}(value));
    });
{{else if eq .Kind "repeated"}}    ({{.AccessExpr}} ?? []).forEach((value) => {
      query.append({{.KeyTS}}, {{.Encode}}(value));
    });
{{else}}    if ({{.AccessExpr}} != null) {
      query.append({{.KeyTS}}, {{.Encode}}({{.AccessExpr}}));
    }
{{end}}{{end}}    const queryString = query.toString();
{{end}}{{if .HasQuery}}
{{end}}{{if .VoidRequest}}    void request;
{{end}}{{if .VoidRequest}}
{{end}}    return this.send{{if eq .SendKind "serverStream"}}.serverStream{{else if eq .SendKind "duplexStream"}}.duplexStream{{end}}<{{.TypeArgs}}>({
      ...options,
      url: {{.URLExpr}},
      method: {{quote .HTTPMethod}},{{if eq .BodyKind "all"}}
      body: request,{{else if eq .BodyKind "access"}}
      body: {{.BodyAccess}},{{end}}
    });
  }
{{end}}}
{{else}}{{with jsdoc .Comment 0}}{{.}}
{{end}}// {{.Name}} has no generated methods.
{{range .SkipComments}}{{.}}
{{end}}{{end}}{{end -}}
{{range $i, $s := .Services}}{{if $i}}
{{end}}{{template "service" $s}}{{end}}`
