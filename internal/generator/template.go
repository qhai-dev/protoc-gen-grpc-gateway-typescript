package generator

import (
	"strings"
	"text/template"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/codegen"
)

// templateFuncs holds the small formatting helpers used by the embedded
// templates. Layout decisions stay in the templates; helpers only format
// fragments that need TypeScript-aware quoting or indentation.
var templateFuncs = template.FuncMap{
	"indent": func(depth int) string {
		return strings.Repeat("  ", depth)
	},
	"jsdoc": func(text string, depth int) string {
		return codegen.JSDoc(text, strings.Repeat("  ", depth))
	},
	"property": codegen.Property,
	"quote":    codegen.Quote,
}

var typesTemplate = template.Must(
	template.New("types").Funcs(templateFuncs).Parse(typesTemplateText))

var clientTemplate = template.Must(
	template.New("client").Funcs(templateFuncs).Parse(clientTemplateText))

const typesTemplateText = `{{define "decl" -}}
{{with jsdoc .Comment .Depth}}{{.}}
{{end}}{{if eq .Kind "enum"}}{{indent .Depth}}export enum {{.Name}} {
{{range .Values}}{{with jsdoc .Comment .Depth}}{{.}}
{{end}}{{indent .Depth}}{{.Name}} = {{printf "%q" .Name}},
{{end}}{{indent .Depth}}}
{{else if eq .Kind "message"}}{{if .Empty}}{{indent .Depth}}export type {{.Name}} = Record<string, never>;
{{else if eq .Oneof "plain"}}{{indent .Depth}}export type {{.Name}} = {
{{range .Fields}}{{with jsdoc .Comment .Depth}}{{.}}
{{end}}{{indent .Depth}}{{property .Name}}?: {{.Type}};
{{end}}{{indent .Depth}}};
{{else if eq .Oneof "single"}}{{indent .Depth}}export type {{.Name}} =
{{range .Groups}}{{range .Arms}}{{indent .Depth}}| {
{{range .Fields}}{{indent .Depth}}{{property .Name}}{{if .Never}}?: never;{{else if .Optional}}?: {{.Type}};{{else}}: {{.Type}};{{end}}
{{end}}{{indent .Depth}}}{{.Terminator}}
{{end}}{{end}}{{else if eq .Oneof "intersection"}}{{if .Plain}}{{indent .Depth}}export type {{.Name}} = {
{{range .Plain}}{{indent .Depth}}{{property .Name}}?: {{.Type}};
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
{{range $i, $c := .Checks}}{{if $i}}
{{end}}    if ({{$c.Access}} == null) {
      throw new Error({{quote $c.Message}});
    }
{{end}}{{if and .Checks .HasQuery}}
{{end}}{{if .HasQuery}}    const query = new URLSearchParams();
{{range .QueryFields}}{{if eq .Kind "map"}}    Object.entries({{.Access}} ?? {}).forEach(([key, value]) => {
      query.append(` + "`" + `{{.Key}}[${key}]` + "`" + `, {{.Encode}}(value));
    });
{{else if eq .Kind "repeated"}}    ({{.Access}} ?? []).forEach((value) => {
      query.append({{quote .Key}}, {{.Encode}}(value));
    });
{{else}}    if ({{.Access}} != null) {
      query.append({{quote .Key}}, {{.Encode}}({{.Access}}));
    }
{{end}}{{end}}    const queryString = query.toString();
{{end}}{{if or .Checks .HasQuery}}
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
