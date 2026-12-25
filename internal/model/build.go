package model

import (
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/httprule"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/naming"
)

// Builder resolves protoreflect descriptors into a Model.
type Builder struct {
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
func NewBuilder() *Builder {
	return &Builder{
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
// Only files listed in FileToGenerate produce output.
func (b *Builder) Build(req *pluginpb.CodeGeneratorRequest) (*Model, error) {
	registry, err := protodesc.NewFiles(&descriptorpb.FileDescriptorSet{File: req.GetProtoFile()})
	if err != nil {
		return nil, fmt.Errorf("building descriptor registry: %w", err)
	}

	toGenerate := make(map[string]bool, len(req.GetFileToGenerate()))
	for _, path := range req.GetFileToGenerate() {
		if _, err := registry.FindFileByPath(path); err != nil {
			return nil, fmt.Errorf("file to generate %q not found in request: %w", path, err)
		}
		toGenerate[path] = true
	}

	// Pass 1: create a File node for every proto file, so that a type can always
	// name the file it belongs to regardless of request order.
	//
	// The index is keyed by proto path, not package: a package may span several
	// files (google.type, google.api, and most business APIs do), and keying by
	// package made every file in it share the last file node, so cross-file
	// references resolved to the wrong proto or to the file itself.
	descs := make([]protoreflect.FileDescriptor, 0, len(req.GetProtoFile()))
	files := make(map[string]*File, len(req.GetProtoFile()))
	for _, fdp := range req.GetProtoFile() {
		desc, err := registry.FindFileByPath(fdp.GetName())
		if err != nil {
			return nil, fmt.Errorf("file %q not found in request: %w", fdp.GetName(), err)
		}
		descs = append(descs, desc)
		file := &File{
			desc:      desc,
			ProtoPath: desc.Path(),
		}
		files[desc.Path()] = file
		if toGenerate[desc.Path()] && !naming.SkipProto(desc.Path()) {
			b.model.Files = append(b.model.Files, file)
			b.generated[file] = true
		}
	}

	// Pass 2: index every message and enum before resolving any field, so a
	// forward reference inside the same file resolves.
	for _, desc := range descs {
		file := files[desc.Path()]
		enums := desc.Enums()
		for i := 0; i < enums.Len(); i++ {
			b.indexEnum(enums.Get(i), file, nil)
		}
		messages := desc.Messages()
		for i := 0; i < messages.Len(); i++ {
			b.indexMessage(messages.Get(i), file, nil)
		}
	}
	// Pass 3: fill in fields for generated files only.
	for _, file := range b.model.Files {
		b.resolveFile(file)
		if err := b.resolveServices(file); err != nil {
			return nil, err
		}
	}

	// Fields bound to a path variable are required in the generated request
	// type, so the client can interpolate them without runtime validation.
	b.markRequiredPathFields()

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
func (b *Builder) indexEnum(pe protoreflect.EnumDescriptor, file *File, scope []string) {
	parts := append(slices.Clone(scope), string(pe.Name()))
	e := &Enum{
		TSName:   string(pe.Name()),
		TSPath:   parts,
		FullName: pe.FullName(),
		File:     file,
	}
	b.reserve(file, e.TSQualifiedName(), e.FullName, func() bool { return file.RetainsEnum(e) })
	values := pe.Values()
	for i := 0; i < values.Len(); i++ {
		v := values.Get(i)
		e.Values = append(e.Values, &EnumValue{
			Name:    string(v.Name()),
			Number:  int32(v.Number()),
			Comment: leadingComment(v),
		})
	}
	b.model.putEnum(e)
}

// indexMessage registers one message and recurses into its children.
func (b *Builder) indexMessage(pm protoreflect.MessageDescriptor, file *File, scope []string) {
	if pm.IsMapEntry() {
		return
	}
	parts := append(slices.Clone(scope), string(pm.Name()))
	m := &Message{
		TSName:   string(pm.Name()),
		TSPath:   parts,
		FullName: pm.FullName(),
		WKT:      ClassifyMessage(pm),
		File:     file,
	}
	b.reserve(file, m.TSQualifiedName(), m.FullName, func() bool { return file.RetainsMessage(m) })
	b.model.putMessage(m)

	enums := pm.Enums()
	for i := 0; i < enums.Len(); i++ {
		b.indexEnum(enums.Get(i), file, parts)
	}
	messages := pm.Messages()
	for i := 0; i < messages.Len(); i++ {
		b.indexMessage(messages.Get(i), file, parts)
	}
}

// leadingComment returns the proto source comment attached to desc.
func leadingComment(desc protoreflect.Descriptor) string {
	return desc.ParentFile().SourceLocations().ByDescriptor(desc).LeadingComments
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

// resolveFile attaches fields, oneofs and nested declarations, using
// protoreflect descriptors because they carry the source comments.
func (b *Builder) resolveFile(file *File) {
	enums := file.desc.Enums()
	for i := 0; i < enums.Len(); i++ {
		pe := enums.Get(i)
		if e := b.model.LookupEnum(pe.FullName()); e != nil {
			e.Comment = leadingComment(pe)
			file.Enums = append(file.Enums, e)
		}
	}
	messages := file.desc.Messages()
	for i := 0; i < messages.Len(); i++ {
		pm := messages.Get(i)
		if pm.IsMapEntry() {
			continue
		}
		file.Messages = append(file.Messages, b.resolveMessage(pm))
	}
}

func (b *Builder) resolveMessage(pm protoreflect.MessageDescriptor) *Message {
	m := b.model.LookupMessage(pm.FullName())
	if m == nil {
		return nil
	}
	m.Comment = leadingComment(pm)

	enums := pm.Enums()
	for i := 0; i < enums.Len(); i++ {
		pe := enums.Get(i)
		if e := b.model.LookupEnum(pe.FullName()); e != nil {
			e.Comment = leadingComment(pe)
			m.Enums = append(m.Enums, e)
		}
	}
	messages := pm.Messages()
	for i := 0; i < messages.Len(); i++ {
		nested := messages.Get(i)
		if nested.IsMapEntry() {
			continue
		}
		if nm := b.resolveMessage(nested); nm != nil {
			m.Messages = append(m.Messages, nm)
		}
	}

	// A synthetic oneof exists only to carry proto3 `optional`; it must never be
	// modelled as a business oneof, or the field would be forced into a union.
	oneofs := make(map[string]*Oneof, pm.Oneofs().Len())
	poList := pm.Oneofs()
	for i := 0; i < poList.Len(); i++ {
		po := poList.Get(i)
		if po.IsSynthetic() {
			continue
		}
		o := &Oneof{Name: string(po.Name())}
		oneofs[o.Name] = o
		m.Oneofs = append(m.Oneofs, o)
	}

	fields := pm.Fields()
	for i := 0; i < fields.Len(); i++ {
		pf := fields.Get(i)
		f := &Field{
			Name:      naming.FieldName(string(pf.Name())),
			ProtoName: string(pf.Name()),
			Comment:   leadingComment(pf),
			Type:      b.resolveType(pf),
		}
		if pf.IsList() {
			f.Cardinality = Repeated
		}
		if od := pf.ContainingOneof(); od != nil && !od.IsSynthetic() {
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

// markRequiredPathFields marks every field along a request path variable as a
// required TypeScript property. Oneof members stay optional because their
// rendered union still includes an all-unset arm.
func (b *Builder) markRequiredPathFields() {
	for _, file := range b.model.Files {
		for _, svc := range file.Services {
			for _, method := range svc.Methods {
				for _, binding := range method.Bindings {
					for _, pv := range binding.PathVariables {
						if pv.Literal != "" {
							continue
						}
						b.markPathVariableRequired(pv)
					}
				}
			}
		}
	}
}

func (b *Builder) markPathVariableRequired(pv *PathVariable) {
	fields := make([]*Field, 0, len(pv.Access.Steps))
	for _, step := range pv.Access.Steps {
		msg := b.model.LookupMessage(step.Message)
		if msg == nil {
			return
		}
		var field *Field
		for _, f := range msg.Fields {
			if f.ProtoName == step.ProtoName {
				field = f
				break
			}
		}
		if field == nil || field.Oneof != nil {
			return
		}
		fields = append(fields, field)
	}
	if len(fields) == 0 {
		return
	}
	for _, field := range fields {
		field.Required = true
	}
	pv.Required = true
}

// resolveServices builds every service, method and HTTP binding of a generated
// file.
func (b *Builder) resolveServices(file *File) error {
	services := file.desc.Services()
	for i := 0; i < services.Len(); i++ {
		ps := services.Get(i)
		svc := &Service{
			Name:    string(ps.Name()),
			Comment: leadingComment(ps),
		}
		emitted := func() bool { return b.serviceEmitted(svc) }
		b.reserve(file, svc.Name, ps.FullName(), emitted)
		methods := ps.Methods()
		for j := 0; j < methods.Len(); j++ {
			m, err := b.buildMethod(methods.Get(j))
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

func (b *Builder) buildMethod(pm protoreflect.MethodDescriptor) (*Method, error) {
	m := &Method{
		Name:            string(pm.Name()),
		Comment:         leadingComment(pm),
		Input:           b.model.LookupMessage(pm.Input().FullName()),
		Output:          b.model.LookupMessage(pm.Output().FullName()),
		Streaming:       pm.IsStreamingClient() || pm.IsStreamingServer(),
		ClientStreaming: pm.IsStreamingClient(),
		ServerStreaming: pm.IsStreamingServer(),
	}

	rules, err := httprule.Rules(pm)
	if err != nil {
		return nil, err
	}

	// grpc-gateway has no HTTP route for a client-streaming-only RPC; bidi and
	// server-streaming calls can be generated through the stream transport.
	if m.ClientStreaming && !m.ServerStreaming {
		m.SkipReason = "client-streaming RPC: not supported"
		return m, nil
	}
	if len(rules) == 0 {
		m.SkipReason = "no google.api.http annotation"
		return m, nil
	}

	// Canonicalize every annotation path to proto field names before anything
	// downstream (query exclusion, access resolution) compares paths.
	for i, rule := range rules {
		tmpl, err := canonicalTemplate(pm.Input(), rule.Template, pm, i)
		if err != nil {
			return nil, err
		}
		rule.Template = tmpl
		if !rule.Body.Empty() && !rule.Body.IsRoot() {
			body, err := canonicalFieldPath(pm.Input(), rule.Body)
			if err != nil {
				return nil, fmt.Errorf("%s: http rule %d: body: %w", pm.FullName(), i+1, err)
			}
			rule.Body = body
		}
		if !rule.ResponseBody.Empty() {
			responseBody, err := canonicalFieldPath(pm.Output(), rule.ResponseBody)
			if err != nil {
				return nil, fmt.Errorf("%s: http rule %d: response_body: %w", pm.FullName(), i+1, err)
			}
			rule.ResponseBody = responseBody
		}
	}

	for i, rule := range rules {
		if ClassifyMessage(pm.Input()) != WKTNone {
			if err := validateWKTInputRule(pm.Input(), rule); err != nil {
				return nil, fmt.Errorf("%s: http rule %d: %w", pm.FullName(), i+1, err)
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
			switch seg.Kind {
			case httprule.LiteralSeg:
				binding.Segments = append(binding.Segments, BindingSegment{Literal: seg.Literal})
			case httprule.VariableSeg:
				v := seg.Variable
				acc, err := b.ResolveAccess(pm.Input(), v.FieldPath)
				if err != nil {
					return nil, err
				}
				if err := validatePathVariable(v.FieldPath, acc); err != nil {
					return nil, fmt.Errorf("%s: %w", pm.FullName(), err)
				}
				pv := &PathVariable{
					FieldPath: v.FieldPath,
					Access:    acc,
					Literal:   literalPattern(v.Pattern),
				}
				binding.PathVariables = append(binding.PathVariables, pv)
				binding.Segments = append(binding.Segments, BindingSegment{Variable: pv})
			default:
				// canonicalTemplate rejects unbound wildcards before this point.
				return nil, fmt.Errorf("%s: http rule %d: path %q contains an unbound wildcard", pm.FullName(), i+1, rule.Template.Raw)
			}
		}
		if !binding.BodyAll && !binding.Body.Empty() {
			acc, err := b.ResolveAccess(pm.Input(), binding.Body)
			if err != nil {
				return nil, err
			}
			binding.BodyAccess = acc
		}
		if !binding.ResponseBody.Empty() {
			acc, err := b.ResolveAccess(pm.Output(), binding.ResponseBody)
			if err != nil {
				return nil, err
			}
			binding.ResponseBodyAccess = acc
		}

		leaves, err := httprule.QueryLeaves(
			pm.Input(), rule.Template.BoundPaths(), rule.Body, binding.BodyAll,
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
			qf, err := b.buildQueryField(pm.Input(), leaf)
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
// re-validates the template after canonicalization. A top-level "*" or "**" is
// rejected: the gateway would route it, but the client has no request field to
// take the matched value from.
func canonicalTemplate(msg protoreflect.MessageDescriptor, t *httprule.Template, method protoreflect.MethodDescriptor, index int) (*httprule.Template, error) {
	out := &httprule.Template{Verb: t.Verb, Raw: t.Raw, Segments: make([]httprule.Segment, len(t.Segments))}
	for i, seg := range t.Segments {
		switch seg.Kind {
		case httprule.WildcardSeg, httprule.DeepWildcardSeg:
			return nil, fmt.Errorf(
				"%s: http rule %d: path %q contains an unbound wildcard segment; bind it to a request field with {field=...}",
				method.FullName(), index+1, t.Raw,
			)
		case httprule.VariableSeg:
			v := *seg.Variable
			canonical, err := canonicalFieldPath(msg, v.FieldPath)
			if err != nil {
				return nil, fmt.Errorf("%s: http rule %d: path %q: %w", method.FullName(), index+1, t.Raw, err)
			}
			v.FieldPath = canonical
			out.Segments[i] = httprule.Segment{Kind: httprule.VariableSeg, Variable: &v}
		default:
			out.Segments[i] = seg
		}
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

// literalPattern returns the literal text of a variable's sub-template when it
// has no wildcard, e.g. {name=shippers} -> "shippers". It returns "" when the
// value comes from the request, i.e. the pattern contains "*" or "**".
func literalPattern(pattern []httprule.Segment) string {
	if len(pattern) == 0 {
		return ""
	}
	parts := make([]string, 0, len(pattern))
	for _, seg := range pattern {
		if seg.Kind != httprule.LiteralSeg {
			return ""
		}
		parts = append(parts, seg.Literal)
	}
	return strings.Join(parts, "/")
}
