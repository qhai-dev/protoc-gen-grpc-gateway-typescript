package model

import (
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/httprule"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/naming"
)

// Builder resolves protogen descriptors into a Model.
type Builder struct {
	cfg   *config.Options
	model *Model

	// generated marks the files that will produce output. A name collision only
	// breaks the build inside such a file; an imported proto we do not generate
	// is somebody else's file.
	generated map[*File]bool
	// claims records the TypeScript names declarations ask for. They are checked
	// after reachability pruning, so an unused declaration cannot cause a
	// duplicate-name error for a file that never emits it.
	claims map[*File][]nameClaim
}

// nameClaim is one TypeScript name claimed by a declaration in a generated file.
type nameClaim struct {
	name     string
	fullName protoreflect.FullName
	retained func() bool
}

// NewBuilder starts a builder.
func NewBuilder(cfg *config.Options) *Builder {
	return &Builder{
		cfg:       cfg,
		generated: map[*File]bool{},
		claims:    map[*File][]nameClaim{},
		model: &Model{
			messages: map[protoreflect.FullName]*Message{},
			enums:    map[protoreflect.FullName]*Enum{},
		},
	}
}

// Build indexes every file in the request and returns the Model.
//
// Every file is indexed, including imports that are never generated: a field may
// reference a type from an imported proto, and that type still has to be named.
// Only files that protogen marks for generation produce output.
func (b *Builder) Build(gen *protogen.Plugin) (*Model, error) {
	// Pass 1: create a File node for every proto file, so that a type can always
	// name the file it belongs to regardless of request order.
	//
	// The index is keyed by proto path, not package: a package may span several
	// files (google.type, google.api, and most business APIs do), and keying by
	// package made every file in it share the last file node, so cross-file
	// references resolved to the wrong proto or to the file itself.
	files := make(map[string]*File, len(gen.Files))
	for _, f := range gen.Files {
		file := &File{
			proto:     f,
			ProtoPath: f.Desc.Path(),
		}
		files[f.Desc.Path()] = file
		if f.Generate && !naming.SkipProto(f.Desc.Path()) {
			b.model.Files = append(b.model.Files, file)
			b.generated[file] = true
		}
	}

	// Pass 2: index every message and enum before resolving any field, so a
	// forward reference inside the same file resolves.
	for _, f := range gen.Files {
		file := files[f.Desc.Path()]
		for _, e := range f.Enums {
			b.indexEnum(e, file, nil)
		}
		for _, m := range f.Messages {
			b.indexMessage(m, file, nil)
		}

	}
	// Pass 3: fill in fields for generated files only.
	for _, file := range b.model.Files {
		b.resolveFile(file)
		if err := b.resolveServices(file); err != nil {
			return nil, err
		}
	}

	// Emit only the declarations reachable from generated HTTP methods. Files
	// with no services keep every declaration as shared type modules.
	b.retainReachable()

	if err := b.checkNameCollisions(); err != nil {
		return nil, err
	}

	return b.model, nil
}

// indexEnum registers one enum. Nested enums keep their simple TSName and are
// placed in the namespace of their enclosing message at render time.
func (b *Builder) indexEnum(pe *protogen.Enum, file *File, scope []string) {
	parts := append(slices.Clone(scope), string(pe.Desc.Name()))
	e := &Enum{
		TSName:   string(pe.Desc.Name()),
		TSPath:   parts,
		FullName: pe.Desc.FullName(),
		File:     file,
	}
	b.reserve(file, e.TSQualifiedName(), e.FullName, func() bool { return file.RetainsEnum(e) })
	for _, v := range pe.Values {
		e.Values = append(e.Values, &EnumValue{
			Name:    string(v.Desc.Name()),
			Number:  int32(v.Desc.Number()),
			Comment: string(v.Comments.Leading),
		})
	}
	b.model.putEnum(e)
}

// indexMessage registers one message and recurses into its children.
func (b *Builder) indexMessage(pm *protogen.Message, file *File, scope []string) {
	if pm.Desc.IsMapEntry() {
		return
	}
	parts := append(slices.Clone(scope), string(pm.Desc.Name()))
	m := &Message{
		TSName:   string(pm.Desc.Name()),
		TSPath:   parts,
		FullName: pm.Desc.FullName(),
		WKT:      ClassifyMessage(pm.Desc),
		File:     file,
	}
	b.reserve(file, m.TSQualifiedName(), m.FullName, func() bool { return file.RetainsMessage(m) })
	b.model.putMessage(m)

	for _, e := range pm.Enums {
		b.indexEnum(e, file, parts)
	}
	for _, nested := range pm.Messages {
		b.indexMessage(nested, file, parts)
	}
}

// reserve records the TypeScript name a declaration asks for. Collisions are
// checked once reachability is known, so pruned declarations never fail the
// build for a file that does not emit them.
//
// Nested types are scoped by namespace, so Outer.Inner and the top-level
// Outer_Inner are distinct names. Two declarations that resolve to the same
// qualified name would still make TypeScript reject the file (TS2300), so
// generation stops and asks for a rename instead.
func (b *Builder) reserve(file *File, tsName string, fullName protoreflect.FullName, retained func() bool) {
	b.claims[file] = append(b.claims[file], nameClaim{
		name:     tsName,
		fullName: fullName,
		retained: retained,
	})
}

// checkNameCollisions reports the first duplicate TypeScript name among the
// declarations each generated file actually emits.
func (b *Builder) checkNameCollisions() error {
	for _, file := range b.model.Files {
		if !b.generated[file] {
			continue
		}
		byName := map[string]nameClaim{}
		add := func(claim nameClaim) error {
			if prev, ok := byName[claim.name]; ok {
				return fmt.Errorf(
					"%s: TypeScript name %q is declared by both %s and %s; rename one of them",
					file.ProtoPath, claim.name, prev.fullName, claim.fullName,
				)
			}
			byName[claim.name] = claim
			return nil
		}
		for _, claim := range b.claims[file] {
			if !claim.retained() {
				continue
			}
			if err := add(claim); err != nil {
				return err
			}
		}
		// A retained nested type still emits its namespace even when the parent
		// message itself was pruned. Reserve that root name too, so a service or
		// another top-level declaration cannot collide with the namespace.
		for _, m := range file.Messages {
			if file.RetainsMessage(m) || !hasRetainedDescendant(file, m) {
				continue
			}
			if err := add(nameClaim{
				name:     m.TSRootName(),
				fullName: m.FullName,
				retained: func() bool { return true },
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// hasRetainedDescendant reports whether m has a retained enum or message at any
// depth below it.
func hasRetainedDescendant(file *File, m *Message) bool {
	for _, e := range m.Enums {
		if file.RetainsEnum(e) {
			return true
		}
	}
	for _, child := range m.Messages {
		if file.RetainsMessage(child) || hasRetainedDescendant(file, child) {
			return true
		}
	}
	return false
}

// resolveFile attaches fields, oneofs and nested declarations, using protogen
// nodes because they carry the source comments.
func (b *Builder) resolveFile(file *File) {
	for _, pe := range file.proto.Enums {
		if e := b.model.LookupEnum(pe.Desc.FullName()); e != nil {
			e.Comment = string(pe.Comments.Leading)
			file.Enums = append(file.Enums, e)
		}
	}
	for _, pm := range file.proto.Messages {
		if pm.Desc.IsMapEntry() {
			continue
		}
		file.Messages = append(file.Messages, b.resolveMessage(pm))
	}
}

func (b *Builder) resolveMessage(pm *protogen.Message) *Message {
	m := b.model.LookupMessage(pm.Desc.FullName())
	if m == nil {
		return nil
	}
	m.Comment = string(pm.Comments.Leading)

	for _, pe := range pm.Enums {
		if e := b.model.LookupEnum(pe.Desc.FullName()); e != nil {
			e.Comment = string(pe.Comments.Leading)
			m.Enums = append(m.Enums, e)
		}
	}
	for _, nested := range pm.Messages {
		if nested.Desc.IsMapEntry() {
			continue
		}
		if nm := b.resolveMessage(nested); nm != nil {
			m.Messages = append(m.Messages, nm)
		}
	}

	// A synthetic oneof exists only to carry proto3 `optional`; it must never be
	// modelled as a business oneof, or the field would be forced into a union.
	oneofs := make(map[string]*Oneof, len(pm.Oneofs))
	for _, po := range pm.Oneofs {
		if po.Desc.IsSynthetic() {
			continue
		}
		o := &Oneof{Name: string(po.Desc.Name())}
		oneofs[o.Name] = o
		m.Oneofs = append(m.Oneofs, o)
	}

	for _, pf := range pm.Fields {
		f := &Field{
			Name:      naming.FieldName(b.cfg, pf.Desc.JSONName(), string(pf.Desc.Name())),
			ProtoName: string(pf.Desc.Name()),
			JSONName:  pf.Desc.JSONName(),
			Comment:   string(pf.Comments.Leading),
			Type:      b.resolveType(pf.Desc),
		}
		if pf.Desc.IsList() {
			f.Cardinality = Repeated
		}
		if od := pf.Desc.ContainingOneof(); od != nil && !od.IsSynthetic() {
			if o, ok := oneofs[string(od.Name())]; ok {
				o.Fields = append(o.Fields, f)
				f.Oneof = o
			}
		}
		m.Fields = append(m.Fields, f)
	}
	return m
}

// resolveType maps a field descriptor to a Type.
func (b *Builder) resolveType(fd protoreflect.FieldDescriptor) *Type {
	if fd.IsMap() {
		// The key type never reaches the output: JSON object keys are always
		// strings, so only the value type is resolved.
		return &Type{
			Kind:     KindMap,
			MapValue: b.resolveSingular(fd.MapValue()),
		}
	}
	return b.resolveSingular(fd)
}

func (b *Builder) resolveSingular(fd protoreflect.FieldDescriptor) *Type {
	switch fd.Kind() {
	case protoreflect.EnumKind:
		// google.protobuf.NullValue also comes through here; the renderer turns
		// it into the TypeScript null type by name.
		return &Type{Kind: KindEnum, Enum: b.model.LookupEnum(fd.Enum().FullName())}

	case protoreflect.MessageKind, protoreflect.GroupKind:
		wkt := ClassifyMessage(fd.Message())
		if wkt == WKTAny {
			return &Type{Kind: KindAny, WKT: WKTAny}
		}
		if wkt != WKTNone {
			return &Type{Kind: KindMessage, WKT: wkt}
		}
		return &Type{Kind: KindMessage, Message: b.model.LookupMessage(fd.Message().FullName())}

	default:
		return &Type{Kind: KindScalar, Scalar: fd.Kind()}
	}
}

// resolveServices builds every service, method and HTTP binding of a generated
// file.
func (b *Builder) resolveServices(file *File) error {
	for _, ps := range file.proto.Services {
		svc := &Service{
			Name:    string(ps.Desc.Name()),
			Comment: string(ps.Comments.Leading),
		}
		emitted := func() bool { return b.serviceEmitted(svc) }
		b.reserve(file, svc.Name, ps.Desc.FullName(), emitted)
		for _, pm := range ps.Methods {
			m, err := b.buildMethod(pm)
			if err != nil {
				return err
			}
			svc.Methods = append(svc.Methods, m)
		}
		file.Services = append(file.Services, svc)
	}
	return nil
}

// serviceEmitted reports whether the client renders a class for svc. A service
// with no generated bindings only leaves skip comments and declares no name.
func (b *Builder) serviceEmitted(svc *Service) bool {
	for _, m := range svc.Methods {
		if len(m.Bindings) > 0 {
			return true
		}
	}
	return false
}

func (b *Builder) buildMethod(pm *protogen.Method) (*Method, error) {
	m := &Method{
		Name:            string(pm.Desc.Name()),
		Comment:         string(pm.Comments.Leading),
		Input:           b.model.LookupMessage(pm.Input.Desc.FullName()),
		Output:          b.model.LookupMessage(pm.Output.Desc.FullName()),
		Streaming:       pm.Desc.IsStreamingClient() || pm.Desc.IsStreamingServer(),
		ClientStreaming: pm.Desc.IsStreamingClient(),
		ServerStreaming: pm.Desc.IsStreamingServer(),
	}

	if m.Streaming && b.cfg.Streaming == config.StreamingError {
		return nil, fmt.Errorf("streaming RPCs are disabled (streaming=error)")
	}

	// Parse the primary rule before applying skip modes. strict_http must still
	// reject a missing annotation when the method would otherwise be skipped for
	// streaming or for being client-streaming-only.
	primaryRules, err := httprule.Rules(pm.Desc, false)
	if err != nil {
		return nil, err
	}
	if len(primaryRules) == 0 && b.cfg.StrictHTTP {
		return nil, fmt.Errorf("missing google.api.http annotation (strict_http=true)")
	}

	if m.Streaming && b.cfg.Streaming == config.StreamingSkip {
		m.SkipReason = "streaming RPC skipped (streaming=skip)"
		return m, nil
	}
	// grpc-gateway has no HTTP route for a client-streaming-only RPC; bidi and
	// server-streaming calls can be generated through the stream transport.
	if m.ClientStreaming && !m.ServerStreaming {
		m.SkipReason = "client-streaming RPC: not supported"
		return m, nil
	}
	if len(primaryRules) == 0 {
		m.SkipReason = "no google.api.http annotation"
		return m, nil
	}

	rules := primaryRules
	if b.cfg.AdditionalBindings == config.AdditionalBindingsMethods {
		rules, err = httprule.Rules(pm.Desc, true)
		if err != nil {
			return nil, err
		}
	}

	// Canonicalize every annotation path to proto field names before anything
	// downstream (query exclusion, access resolution) compares paths.
	for i, rule := range rules {
		tmpl, err := canonicalTemplate(pm.Desc.Input(), rule.Template, pm.Desc, i)
		if err != nil {
			return nil, err
		}
		rule.Template = tmpl
		if !rule.Body.Empty() && !rule.Body.IsRoot() {
			body, err := canonicalFieldPath(pm.Desc.Input(), rule.Body)
			if err != nil {
				return nil, fmt.Errorf("%s: http rule %d: body: %w", pm.Desc.FullName(), i+1, err)
			}
			rule.Body = body
		}
		if !rule.ResponseBody.Empty() {
			responseBody, err := canonicalFieldPath(pm.Desc.Output(), rule.ResponseBody)
			if err != nil {
				return nil, fmt.Errorf("%s: http rule %d: response_body: %w", pm.Desc.FullName(), i+1, err)
			}
			rule.ResponseBody = responseBody
		}
	}

	for i, rule := range rules {
		if ClassifyMessage(pm.Desc.Input()) != WKTNone {
			if err := validateWKTInputRule(pm.Desc.Input(), rule); err != nil {
				return nil, fmt.Errorf("%s: http rule %d: %w", pm.Desc.FullName(), i+1, err)
			}
		}
		binding := &Binding{
			HTTPMethod:   rule.Method,
			Template:     rule.Template,
			ResponseBody: rule.ResponseBody,
			BodyAll:      rule.Body.IsRoot(),
		}
		if !binding.BodyAll {
			binding.Body = rule.Body
		}

		// Resolve every access chain up front and pair each template segment
		// with its resolved variable, so rendering never looks a variable back
		// up by path spelling.
		for _, seg := range rule.Template.Segments {
			if seg.Variable == nil {
				binding.Segments = append(binding.Segments, BindingSegment{Literal: seg.Literal})
				continue
			}
			v := seg.Variable
			acc, err := b.ResolveAccess(pm.Desc.Input(), v.FieldPath)
			if err != nil {
				return nil, err
			}
			if err := validatePathVariable(v.FieldPath, acc); err != nil {
				return nil, fmt.Errorf("%s: %w", pm.Desc.FullName(), err)
			}
			pv := &PathVariable{
				FieldPath: v.FieldPath,
				Access:    acc,
				MultiSeg:  v.MultiSeg,
				Literal:   fixedSubTemplate(v.SubSegments),
			}
			binding.PathVariables = append(binding.PathVariables, pv)
			binding.Segments = append(binding.Segments, BindingSegment{Variable: pv})
		}
		if !binding.BodyAll && !binding.Body.Empty() {
			acc, err := b.ResolveAccess(pm.Desc.Input(), binding.Body)
			if err != nil {
				return nil, err
			}
			binding.BodyAccess = acc
		}
		if !binding.ResponseBody.Empty() {
			acc, err := b.ResolveAccess(pm.Desc.Output(), binding.ResponseBody)
			if err != nil {
				return nil, err
			}
			binding.ResponseBodyAccess = acc
		}

		leaves, err := httprule.QueryLeaves(
			pm.Desc.Input(), rule.Template.BoundPaths(), rule.Body, binding.BodyAll,
		)
		if err != nil {
			return nil, err
		}
		for _, leaf := range leaves {
			if leaf.SkipReason != "" {
				// The gateway cannot parse this leaf from a query parameter, so
				// emitting it would produce a runtime 400 on every call. Keep
				// the reason so rendering can surface the dropped field.
				binding.SkippedQueryFields = append(binding.SkippedQueryFields, &SkippedQueryField{
					Path:   leaf.Path.String(),
					Reason: leaf.SkipReason,
				})
				continue
			}
			qf, err := b.buildQueryField(pm.Desc.Input(), leaf)
			if err != nil {
				return nil, err
			}
			binding.QueryFields = append(binding.QueryFields, qf)
		}

		m.Bindings = append(m.Bindings, binding)
	}

	return m, nil
}

// validateWKTInputRule rejects field-level bindings on a request whose type is
// an inlined well-known type. Its TypeScript representation is the JSON value
// itself, not an object with proto field properties, so only body: "*" and a
// route with no path or query fields are representable.
func validateWKTInputRule(input protoreflect.MessageDescriptor, rule *httprule.Rule) error {
	if len(rule.Template.Variables()) > 0 {
		return fmt.Errorf(
			"request type %s is an inlined well-known type and cannot be bound by path variables; use body: \"*\"",
			input.FullName(),
		)
	}
	if rule.Body.IsRoot() {
		return nil
	}
	if !rule.Body.Empty() {
		return fmt.Errorf(
			"request type %s is an inlined well-known type and cannot bind a body field; use body: \"*\"",
			input.FullName(),
		)
	}
	leaves, err := httprule.QueryLeaves(input, nil, nil, false)
	if err != nil {
		return err
	}
	if len(leaves) > 0 {
		return fmt.Errorf(
			"request type %s is an inlined well-known type and its fields cannot be generated as query parameters; use body: \"*\"",
			input.FullName(),
		)
	}
	return nil
}

// validatePathVariable rejects field types the generated client cannot encode
// as one URL path segment and the gateway cannot parse from one path token.
func validatePathVariable(path httprule.FieldPath, acc *Access) error {
	if acc == nil || acc.Type == nil {
		return fmt.Errorf("path variable %q has an unresolved type", path)
	}
	if acc.Map || acc.Repeated {
		return fmt.Errorf(
			"path variable %q binds a repeated or map field, which cannot be encoded as a URL path segment",
			path,
		)
	}
	t := acc.Type
	switch t.Kind {
	case KindScalar:
		return nil
	case KindEnum:
		if t.Enum == nil {
			return fmt.Errorf("path variable %q has an unresolved enum type", path)
		}
		if IsNullValue(t.Enum.FullName) {
			return fmt.Errorf(
				"path variable %q binds google.protobuf.NullValue, which cannot be encoded as a URL path segment",
				path,
			)
		}
		return nil
	case KindMessage:
		if t.WKT == WKTNone {
			name := "message"
			if t.Message != nil {
				name = string(t.Message.FullName)
			}
			return fmt.Errorf(
				"path variable %q binds message type %s, which cannot be encoded as a URL path segment",
				path, name,
			)
		}
		if !IsPathLeafWKT(t.WKT) {
			return fmt.Errorf(
				"path variable %q binds well-known type kind %d, which cannot be encoded as a URL path segment",
				path, t.WKT,
			)
		}
		return nil
	case KindAny:
		return fmt.Errorf(
			"path variable %q binds google.protobuf.Any, which cannot be encoded as a URL path segment",
			path,
		)
	default:
		return fmt.Errorf(
			"path variable %q has type kind %d, which cannot be encoded as a URL path segment",
			path, t.Kind,
		)
	}
}

// resolveFields resolves path against msg. Each hop may be spelled as a proto
// field name or a JSON field name; the returned descriptors are the single
// source of field identity for path, body, response_body and query resolution.
func resolveFields(msg protoreflect.MessageDescriptor, path []string) ([]protoreflect.FieldDescriptor, error) {
	if msg == nil {
		return nil, fmt.Errorf("no message to resolve %q against", path)
	}
	out := make([]protoreflect.FieldDescriptor, 0, len(path))
	current := msg
	for i, name := range path {
		fd := current.Fields().ByName(protoreflect.Name(name))
		if fd == nil {
			fd = current.Fields().ByJSONName(name)
		}
		if fd == nil {
			return nil, fmt.Errorf("field %q not found in %s", name, current.FullName())
		}
		out = append(out, fd)
		if i == len(path)-1 {
			return out, nil
		}
		if fd.Message() == nil || fd.IsList() || fd.IsMap() {
			return nil, fmt.Errorf("field %q in %s is not a singular message", name, current.FullName())
		}
		if ClassifyMessage(fd.Message()) != WKTNone {
			return nil, fmt.Errorf(
				"field %q in %s is an inlined well-known type and cannot be traversed",
				name, current.FullName(),
			)
		}
		current = fd.Message()
	}
	return out, nil
}

// canonicalFieldPath resolves raw and rewrites it in proto field names. A "*"
// segment is a wildcard and is kept as-is, matching the gateway.
func canonicalFieldPath(msg protoreflect.MessageDescriptor, raw httprule.FieldPath) (httprule.FieldPath, error) {
	if slices.Contains(raw, "*") {
		return raw, nil
	}
	fds, err := resolveFields(msg, []string(raw))
	if err != nil {
		return nil, err
	}
	out := make(httprule.FieldPath, len(fds))
	for i, fd := range fds {
		out[i] = string(fd.Name())
	}
	return out, nil
}

// canonicalTemplate clones t with every variable field path in proto names and
// re-validates the template after canonicalization.
func canonicalTemplate(msg protoreflect.MessageDescriptor, t *httprule.Template, method protoreflect.MethodDescriptor, index int) (*httprule.Template, error) {
	out := &httprule.Template{Verb: t.Verb, Raw: t.Raw, Segments: make([]httprule.Segment, len(t.Segments))}
	for i, seg := range t.Segments {
		if seg.Variable == nil {
			out.Segments[i] = seg
			continue
		}
		v := *seg.Variable
		canonical, err := canonicalFieldPath(msg, v.FieldPath)
		if err != nil {
			return nil, fmt.Errorf("%s: http rule %d: path %q: %w", method.FullName(), index+1, t.Raw, err)
		}
		v.FieldPath = canonical
		out.Segments[i] = httprule.Segment{Variable: &v}
	}
	if err := out.Validate(); err != nil {
		return nil, fmt.Errorf("%s: http rule %d: %w", method.FullName(), index+1, err)
	}
	return out, nil
}

func (b *Builder) buildQueryField(root protoreflect.MessageDescriptor, leaf httprule.Leaf) (*QueryField, error) {
	acc, err := b.ResolveAccess(root, leaf.Path)
	if err != nil {
		return nil, err
	}
	// The query key uses the emitted field names joined with dots, so it matches
	// the property names in the generated request type. The gateway resolves both
	// proto and JSON spellings, so either is safe; consistency with the types file
	// is what makes the generated code readable.
	key := strings.Join(acc.Hops, ".")
	return &QueryField{
		Access:     acc,
		Key:        key,
		Leaf:       acc.Type,
		IsRepeated: leaf.Field.IsList(),
		IsMap:      leaf.Field.IsMap(),
	}, nil
}

// fixedSubTemplate returns the literal text of a sub-template with no wildcard,
// e.g. {name=shippers} -> "shippers". It returns "" when the value comes from the
// request, which is every template with "*" or "**".
func fixedSubTemplate(subs []string) string {
	if len(subs) == 0 {
		return ""
	}
	for _, s := range subs {
		if s == "*" || s == "**" {
			return ""
		}
	}
	return strings.Join(subs, "/")
}
