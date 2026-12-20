package generator

import (
	"fmt"
	"strings"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/codegen"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/model"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/plan"
)

// ClientGenerator renders the HTTP client declarations of one proto file.
//
// Every method is generated explicitly: the URL is assembled from literals and
// interpolated path variables, query parameters are appended to a URLSearchParams,
// and the body is picked out of the request. Nothing is left to a transport's
// default parameter serialization, because that serialization is not what
// grpc-gateway parses.
type ClientGenerator struct {
	cfg *config.Options
}

// NewClient starts a client generator.
func NewClient(cfg *config.Options) *ClientGenerator {
	return &ClientGenerator{cfg: cfg}
}

// Generate renders the service declarations for one proto file. render is bound
// to the output file, so type references use the local declarations and any
// cross-file import lands in the same file. It returns "" when the file declares
// no service.
func (g *ClientGenerator) Generate(fp *plan.FilePlan, render *Renderer) (string, error) {
	w := &clientWriter{
		cfg:    g.cfg,
		body:   codegen.NewFile(""),
		render: render,
	}
	w.writeBody(fp)
	if w.err != nil {
		return "", w.err
	}

	if strings.TrimSpace(w.body.Body()) == "" {
		return "", nil
	}
	return w.body.Body(), nil
}

// clientWriter holds the state of one file's client rendering pass.
type clientWriter struct {
	cfg    *config.Options
	body   *codegen.File
	render *Renderer
	// err holds the first rendering error; the output is discarded when set.
	err error
}

// writeBody renders every service of the file.
func (w *clientWriter) writeBody(fp *plan.FilePlan) {
	wrote := false
	for _, svc := range fp.Services {
		if wrote {
			w.body.P("")
		}
		w.writeService(svc)
		wrote = true
	}
}

// writeService renders one service.
func (w *clientWriter) writeService(svc *plan.ServicePlan) {
	generated := generatedBindings(svc)
	if len(generated) == 0 {
		if doc := w.doc(svc.Comment, 0); doc != "" {
			w.body.PVerbatim(doc)
		}
		w.body.P("// %s has no generated methods.", svc.Name)
		w.writeSkipComments(svc)
		return
	}

	w.writeSkipComments(svc)
	w.writeClassService(svc, generated)
}

type methodBinding struct {
	method  *plan.MethodPlan
	binding *plan.BindingPlan
}

func generatedBindings(svc *plan.ServicePlan) []methodBinding {
	var out []methodBinding
	for _, m := range svc.Methods {
		for _, b := range m.Bindings {
			out = append(out, methodBinding{method: m, binding: b})
		}
	}
	return out
}

func (w *clientWriter) writeSkipComments(svc *plan.ServicePlan) {
	for _, m := range svc.Methods {
		if m.SkipReason == "" {
			continue
		}
		w.body.P("// %s not generated: %s", m.Name, m.SkipReason)
	}
}

// writeQuerySkipComments surfaces request fields the gateway cannot read from
// the query string, so a dropped field is visible in the generated contract.
func (w *clientWriter) writeQuerySkipComments(mb methodBinding) {
	for _, skipped := range mb.binding.SkippedQueryFields {
		w.body.P("// %s: query field %q is not encoded: %s",
			mb.binding.ClientName, skipped.Path, skipped.Reason)
	}
}

// writeClassService renders one exported service class. The constructor stores
// the injected transport; each method calls it through this.send.
func (w *clientWriter) writeClassService(svc *plan.ServicePlan, methods []methodBinding) {
	transport := serviceTransportType(methods)
	if doc := w.doc(svc.Comment, 0); doc != "" {
		w.body.PVerbatim(doc)
	}
	w.body.P("export class %s {", svc.Name)
	w.body.Indent(func() {
		w.body.P("private readonly send: %s;", transport)
		w.body.P("")
		w.body.P("constructor(send: %s) {", transport)
		w.body.Indent(func() {
			w.body.P("this.send = send;")
		})
		w.body.P("}")
		for _, mb := range methods {
			w.body.P("")
			w.writeQuerySkipComments(mb)
			if doc := w.doc(mb.method.Comment, w.body.Depth()); doc != "" {
				w.body.PVerbatim(doc)
			}
			prefix := ""
			if streamKindFor(mb.method) == streamNone {
				prefix = "async "
			}
			w.body.P("%s%s(%s): %s {",
				prefix,
				mb.binding.ClientName,
				w.methodParams(mb.method, mb.binding),
				w.returnType(mb.method, mb.binding))
			w.body.Indent(func() {
				w.writeMethodBody(mb)
			})
			w.body.P("}")
		}
	})
	w.body.P("}")
}

type streamKind int

const (
	streamNone streamKind = iota
	streamServer
	streamDuplex
)

func streamKindFor(m *plan.MethodPlan) streamKind {
	if m.ClientStreaming && m.ServerStreaming {
		return streamDuplex
	}
	if m.ServerStreaming {
		return streamServer
	}
	return streamNone
}

// methodParams renders the parameter list. Streaming methods return a stream
// handle synchronously; a bidi method without path variables, query fields or a
// body needs no request argument because messages are sent on the stream.
func (w *clientWriter) methodParams(m *plan.MethodPlan, b *plan.BindingPlan) string {
	var parts []string
	if w.needsRequest(m, b) {
		parts = append(parts, "request: "+w.inputType(m))
	}
	parts = append(parts, "options?: HttpCallOptions")
	return strings.Join(parts, ", ")
}

func (w *clientWriter) needsRequest(m *plan.MethodPlan, b *plan.BindingPlan) bool {
	if streamKindFor(m) != streamDuplex {
		return true
	}
	for _, v := range b.PathVariables {
		if v.Literal == "" {
			return true
		}
	}
	return len(b.QueryFields) > 0 || b.BodyAll || b.BodyAccess != nil
}

func (w *clientWriter) returnType(m *plan.MethodPlan, b *plan.BindingPlan) string {
	output := w.outputType(m, b)
	switch streamKindFor(m) {
	case streamServer:
		return "ServerStream<" + output + ">"
	case streamDuplex:
		return "DuplexStream<" + w.inputType(m) + ", " + output + ">"
	default:
		return "Promise<" + output + ">"
	}
}

// doc renders a JSDoc block at depth, unless emit_comments=false.
func (w *clientWriter) doc(text string, depth int) string {
	if !w.cfg.EmitComment {
		return ""
	}
	return codegen.JSDoc(text, strings.Repeat("  ", depth))
}

// serviceTransportType widens the class constructor's transport type when any
// method in that service streams.
func serviceTransportType(methods []methodBinding) string {
	for _, mb := range methods {
		if streamKindFor(mb.method) != streamNone {
			return "StreamingHttpRequest"
		}
	}
	return "HttpRequest"
}

// inputType renders the request message type, inlining a well-known type when the
// RPC takes one directly.
func (w *clientWriter) inputType(m *plan.MethodPlan) string {
	return w.messageType(m.Input)
}

// outputType renders the response type. response_body makes the gateway marshal
// only that field, so the HTTP body is the field value, never the wrapper.
func (w *clientWriter) outputType(m *plan.MethodPlan, b *plan.BindingPlan) string {
	if b.ResponseBodyAccess != nil {
		return w.renderType(b.ResponseBodyAccess.Type, b.ResponseBodyAccess.Repeated)
	}
	return w.messageType(m.Output)
}

func (w *clientWriter) messageType(m *model.Message) string {
	if w.err != nil {
		return ""
	}
	if m == nil {
		w.err = fmt.Errorf("unresolved message")
		return ""
	}
	typ, err := w.render.Base(&model.Type{Kind: model.KindMessage, WKT: m.WKT, Message: m})
	if err != nil {
		w.err = err
		return ""
	}
	return typ
}

func (w *clientWriter) renderType(t *model.Type, repeated bool) string {
	if w.err != nil {
		return ""
	}
	typ, err := w.render.Type(t, repeated)
	if err != nil {
		w.err = err
		return ""
	}
	return typ
}

// writeMethodBody renders the body of one unary or streaming method.
func (w *clientWriter) writeMethodBody(mb methodBinding) {
	kind := streamKindFor(mb.method)
	hasRequest := w.needsRequest(mb.method, mb.binding)
	if kind == streamNone || hasRequest {
		w.writePrelude(mb.binding)
	}
	switch kind {
	case streamServer:
		w.writeStreamRequest(mb.binding, "serverStream", w.outputType(mb.method, mb.binding))
	case streamDuplex:
		w.writeStreamRequest(mb.binding, "duplexStream", w.inputType(mb.method), w.outputType(mb.method, mb.binding))
	default:
		w.writeRequest(mb.binding, w.outputType(mb.method, mb.binding))
	}
}

// writePrelude validates path variables, collects query parameters, and keeps an
// unused request parameter referenced.
func (w *clientWriter) writePrelude(b *plan.BindingPlan) {
	// Path variables must be present: a missing one produces a URL such as
	// `/v1/users/undefined`, which the gateway may route to a handler with a
	// literal "undefined" id. A variable with a fixed sub-template carries no
	// request value, so it needs no check.
	var required []*model.PathVariable
	for _, v := range b.PathVariables {
		if v.Literal == "" {
			required = append(required, v)
		}
	}
	for i, v := range required {
		if i > 0 {
			w.body.P("")
		}
		// Only `== null` is used. A truthiness test would reject 0, false and "",
		// all of which are legitimate values.
		w.body.P("if (%s == null) {", codegen.AccessChain("request", v.Access.Hops))
		w.body.P("  throw new Error(%s);", codegen.Quote("missing required path parameter: "+v.FieldPath.String()))
		w.body.P("}")
	}

	if len(b.QueryFields) > 0 {
		if len(required) > 0 {
			w.body.P("")
		}
		w.writeQuery(b)
	}

	if len(required) > 0 || len(b.QueryFields) > 0 {
		w.body.P("")
	}
	// A route with no path variable, no query field and no body never reads the
	// request. Referencing it keeps the generated file compiling under
	// noUnusedParameters without changing the public signature.
	if len(required) == 0 && len(b.QueryFields) == 0 && !b.BodyAll && b.BodyAccess == nil {
		w.body.P("void request;")
		w.body.P("")
	}
}

// writeQuery collects query parameters into a URLSearchParams.
//
// URLSearchParams is used rather than a transport's `params` option because it
// applies the encoding the gateway's url.ParseQuery expects, needs no global
// paramsSerializer, and keeps the generated code readable.
func (w *clientWriter) writeQuery(b *plan.BindingPlan) {
	w.body.P("const query = new URLSearchParams();")
	for _, qf := range b.QueryFields {
		w.writeQueryField(qf)
	}
	w.body.P("const queryString = query.toString();")
}

// writeQueryField emits the append statements for one leaf field.
func (w *clientWriter) writeQueryField(qf *plan.QueryFieldPlan) {
	key := qf.Key
	access := codegen.AccessChain("request", qf.Access.Hops)
	encode := codegen.QueryEncoder(qf.Encode)

	switch {
	case qf.IsMap:
		// The bracket form is mandatory: the gateway parses `name[key]=value` and
		// URL-decodes both halves. `name.key=value` would be read as a field path
		// and rejected.
		w.body.P("Object.entries(%s ?? {}).forEach(([key, value]) => {", access)
		w.body.P("  query.append(`%s[${key}]`, %s(value));", escapeTemplate(key), encode)
		w.body.P("});")

	case qf.IsRepeated:
		// Repeated values become same-name repeated parameters: ids=1&ids=2.
		w.body.P("(%s ?? []).forEach((value) => {", access)
		w.body.P("  query.append(%s, %s(value));", codegen.Quote(key), encode)
		w.body.P("});")

	default:
		// Only null and undefined are omitted, so 0, false and "" still reach the
		// gateway.
		w.body.P("if (%s != null) {", access)
		w.body.P("  query.append(%s, %s(%s));", codegen.Quote(key), encode, access)
		w.body.P("}")
	}
}

// writeRequest emits the unary transport call.
func (w *clientWriter) writeRequest(b *plan.BindingPlan, responseType string) {
	w.body.P("return this.send<%s>({", responseType)
	w.body.Indent(func() {
		w.writeRequestFields(b)
	})
	w.body.P("});")
}

// writeStreamRequest emits the streaming transport call. method is serverStream
// or duplexStream; typeArgs are the stream type arguments.
func (w *clientWriter) writeStreamRequest(b *plan.BindingPlan, method string, typeArgs ...string) {
	w.body.P("return this.send.%s<%s>({", method, strings.Join(typeArgs, ", "))
	w.body.Indent(func() {
		w.writeRequestFields(b)
	})
	w.body.P("});")
}

func (w *clientWriter) writeRequestFields(b *plan.BindingPlan) {
	w.body.P("...options,")
	w.body.P("url: %s,", w.urlExpression(b))
	w.body.P("method: %s,", codegen.Quote(b.HTTPMethod))
	switch {
	case b.BodyAll:
		w.body.P("body: request,")
	case b.BodyAccess != nil:
		w.body.P("body: %s,", codegen.AccessChain("request", b.BodyAccess.Hops))
	}
}

// urlExpression renders the URL assembly, including query string appending.
func (w *clientWriter) urlExpression(b *plan.BindingPlan) string {
	var literal strings.Builder
	literal.WriteString("`")
	if len(b.Segments) == 0 {
		// The root template "/" has no segments and would otherwise render as "".
		literal.WriteString("/")
	}
	for _, seg := range b.Segments {
		literal.WriteString("/")
		if seg.Variable == nil {
			literal.WriteString(escapeTemplate(seg.Literal))
			continue
		}
		pv := seg.Variable
		if pv.Literal != "" {
			// {name=shippers} names a fixed URL segment: sending the request value
			// would produce a path the gateway does not match.
			literal.WriteString(escapeTemplate(pv.Literal))
			continue
		}
		literal.WriteString("${")
		if pv.MultiSeg {
			// A multi-segment value keeps its slashes literal.
			literal.WriteString(codegen.HelperSpecFor(codegen.HelperEncodePathSegments).Name + "(")
			literal.WriteString(codegen.AccessChain("request", pv.Access.Hops))
			literal.WriteString(")")
		} else {
			literal.WriteString("encodeURIComponent(String(")
			literal.WriteString(codegen.AccessChain("request", pv.Access.Hops))
			literal.WriteString("))")
		}
		literal.WriteString("}")
	}
	if b.Verb != "" {
		// The verb is part of the registered route, so it stays outside the
		// variable and outside the encoding.
		literal.WriteString(":")
		literal.WriteString(escapeTemplate(b.Verb))
	}
	literal.WriteString("`")

	if len(b.QueryFields) == 0 {
		return literal.String()
	}
	// The separator is only added when there is actually a query string, so a call
	// with no parameters produces the bare registered path.
	return fmt.Sprintf("%s.concat(queryString === \"\" ? \"\" : `?${queryString}`)", literal.String())
}

// escapeTemplate escapes backslashes, backticks and interpolation markers, so a
// literal path segment cannot break out of the template string.
func escapeTemplate(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "`", "\\`")
	return strings.ReplaceAll(s, "${", "\\${")
}
