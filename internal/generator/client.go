package generator

import (
	"bytes"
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
	b := &clientBuilder{cfg: g.cfg, render: render}
	view := clientView{Services: b.services(fp)}
	if b.err != nil {
		return "", b.err
	}
	if len(view.Services) == 0 {
		return "", nil
	}
	var buf bytes.Buffer
	if err := clientTemplate.Execute(&buf, view); err != nil {
		return "", err
	}
	return buf.String(), nil
}

type clientView struct {
	Services []serviceView
}

type serviceView struct {
	Comment      string
	Name         string
	HasGenerated bool
	SkipComments []string
	Transport    string
	Methods      []methodView
}

type methodView struct {
	QuerySkipComments []string
	Comment           string
	Async             bool
	Name              string
	Params            string
	ReturnType        string
	Checks            []checkView
	HasQuery          bool
	QueryFields       []queryFieldView
	VoidRequest       bool
	SendKind          string
	TypeArgs          string
	URLExpr           string
	HTTPMethod        string
	BodyKind          string
	BodyAccess        string
}

type checkView struct {
	Access  string
	Message string
}

type queryFieldView struct {
	Kind   string
	Key    string
	Access string
	Encode string
}

// clientBuilder converts a file plan into template data.
type clientBuilder struct {
	cfg    *config.Options
	render *Renderer
	err    error
}

func (b *clientBuilder) services(fp *plan.FilePlan) []serviceView {
	var out []serviceView
	for _, svc := range fp.Services {
		generated := generatedBindings(svc)
		v := serviceView{
			Comment:      svc.Comment,
			Name:         svc.Name,
			HasGenerated: len(generated) > 0,
		}
		for _, m := range svc.Methods {
			if m.SkipReason == "" {
				continue
			}
			v.SkipComments = append(v.SkipComments, fmt.Sprintf("// %s not generated: %s", m.Name, m.SkipReason))
		}
		if len(generated) == 0 {
			out = append(out, v)
			continue
		}
		v.Transport = serviceTransportType(generated)
		for _, mb := range generated {
			v.Methods = append(v.Methods, b.method(mb))
		}
		out = append(out, v)
	}
	return out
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

func (b *clientBuilder) method(mb methodBinding) methodView {
	kind := streamKindFor(mb.method)
	v := methodView{
		Comment:    mb.method.Comment,
		Async:      kind == streamNone,
		Name:       mb.binding.ClientName,
		Params:     b.methodParams(mb.method, mb.binding),
		ReturnType: b.returnType(mb.method, mb.binding),
		URLExpr:    b.urlExpression(mb.binding),
		HTTPMethod: mb.binding.HTTPMethod,
	}

	for _, skipped := range mb.binding.SkippedQueryFields {
		v.QuerySkipComments = append(v.QuerySkipComments, fmt.Sprintf(
			"// %s: query field %q is not encoded: %s",
			mb.binding.ClientName, skipped.Path, skipped.Reason))
	}

	var required []*model.PathVariable
	for _, pv := range mb.binding.PathVariables {
		if pv.Literal == "" {
			required = append(required, pv)
		}
	}
	for _, pv := range required {
		v.Checks = append(v.Checks, checkView{
			Access:  codegen.AccessChain("request", pv.Access.Hops),
			Message: "missing required path parameter: " + pv.FieldPath.String(),
		})
	}

	for _, qf := range mb.binding.QueryFields {
		q := queryFieldView{
			Access: codegen.AccessChain("request", qf.Access.Hops),
			Encode: codegen.QueryEncoder(qf.Encode),
		}
		switch {
		case qf.IsMap:
			q.Kind = "map"
			q.Key = escapeTemplate(qf.Key)
		case qf.IsRepeated:
			q.Kind = "repeated"
			q.Key = qf.Key
		default:
			q.Kind = "scalar"
			q.Key = qf.Key
		}
		v.QueryFields = append(v.QueryFields, q)
	}
	v.HasQuery = len(v.QueryFields) > 0

	hasRequest := b.needsRequest(mb.method, mb.binding)
	if kind == streamNone || hasRequest {
		v.VoidRequest = len(required) == 0 && len(v.QueryFields) == 0 &&
			!mb.binding.BodyAll && mb.binding.BodyAccess == nil
	}

	switch kind {
	case streamServer:
		v.SendKind = "serverStream"
		v.TypeArgs = b.outputType(mb.method, mb.binding)
	case streamDuplex:
		v.SendKind = "duplexStream"
		v.TypeArgs = b.inputType(mb.method) + ", " + b.outputType(mb.method, mb.binding)
	default:
		v.TypeArgs = b.outputType(mb.method, mb.binding)
	}

	switch {
	case mb.binding.BodyAll:
		v.BodyKind = "all"
	case mb.binding.BodyAccess != nil:
		v.BodyKind = "access"
		v.BodyAccess = codegen.AccessChain("request", mb.binding.BodyAccess.Hops)
	}
	return v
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
func (b *clientBuilder) methodParams(m *plan.MethodPlan, binding *plan.BindingPlan) string {
	var parts []string
	if b.needsRequest(m, binding) {
		parts = append(parts, "request: "+b.inputType(m))
	}
	parts = append(parts, "options?: HttpCallOptions")
	return strings.Join(parts, ", ")
}

func (b *clientBuilder) needsRequest(m *plan.MethodPlan, binding *plan.BindingPlan) bool {
	if streamKindFor(m) != streamDuplex {
		return true
	}
	for _, v := range binding.PathVariables {
		if v.Literal == "" {
			return true
		}
	}
	return len(binding.QueryFields) > 0 || binding.BodyAll || binding.BodyAccess != nil
}

func (b *clientBuilder) returnType(m *plan.MethodPlan, binding *plan.BindingPlan) string {
	output := b.outputType(m, binding)
	switch streamKindFor(m) {
	case streamServer:
		return "ServerStream<" + output + ">"
	case streamDuplex:
		return "DuplexStream<" + b.inputType(m) + ", " + output + ">"
	default:
		return "Promise<" + output + ">"
	}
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
func (b *clientBuilder) inputType(m *plan.MethodPlan) string {
	return b.messageType(m.Input)
}

// outputType renders the response type. response_body makes the gateway marshal
// only that field, so the HTTP body is the field value, never the wrapper.
func (b *clientBuilder) outputType(m *plan.MethodPlan, binding *plan.BindingPlan) string {
	if binding.ResponseBodyAccess != nil {
		return b.renderType(binding.ResponseBodyAccess.Type, binding.ResponseBodyAccess.Repeated)
	}
	return b.messageType(m.Output)
}

func (b *clientBuilder) messageType(m *model.Message) string {
	if b.err != nil {
		return ""
	}
	if m == nil {
		b.err = fmt.Errorf("unresolved message")
		return ""
	}
	typ, err := b.render.Base(&model.Type{Kind: model.KindMessage, WKT: m.WKT, Message: m})
	if err != nil {
		b.err = err
		return ""
	}
	return typ
}

func (b *clientBuilder) renderType(t *model.Type, repeated bool) string {
	if b.err != nil {
		return ""
	}
	typ, err := b.render.Type(t, repeated)
	if err != nil {
		b.err = err
		return ""
	}
	return typ
}

// urlExpression renders the URL assembly, including query string appending.
func (b *clientBuilder) urlExpression(binding *plan.BindingPlan) string {
	var literal strings.Builder
	literal.WriteString("`")
	if len(binding.Segments) == 0 {
		// The root template "/" has no segments and would otherwise render as "".
		literal.WriteString("/")
	}
	for _, seg := range binding.Segments {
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
	if binding.Verb != "" {
		// The verb is part of the registered route, so it stays outside the
		// variable and outside the encoding.
		literal.WriteString(":")
		literal.WriteString(escapeTemplate(binding.Verb))
	}
	literal.WriteString("`")

	if len(binding.QueryFields) == 0 {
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
