package plugin

import (
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/httprule"
)

// analyser resolves the request descriptors into rendering data. It is the
// registry pass: it owns descriptor lookups and all validation that must happen
// before a template sees the data.
type analyser struct {
	files          map[string]*File
	generated      map[*File]bool
	generatedPaths map[string]bool
	out            []*File
	messages       map[protoreflect.FullName]*Message
	enums          map[protoreflect.FullName]*Enum
	claims         map[*File][]nameClaim
}

type nameClaim struct {
	name     string
	fullName protoreflect.FullName
	retained func() bool
}

// analyse turns a CodeGeneratorRequest into prepared rendering data for every
// generated file.
func analyse(req *pluginpb.CodeGeneratorRequest) ([]*File, error) {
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

	a := &analyser{
		files:          map[string]*File{},
		generated:      map[*File]bool{},
		generatedPaths: map[string]bool{},
		messages:       map[protoreflect.FullName]*Message{},
		enums:          map[protoreflect.FullName]*Enum{},
		claims:         map[*File][]nameClaim{},
	}

	// Pass 1: create a File node for every proto file so a type can always name
	// the file it belongs to regardless of request order.
	descs := make([]protoreflect.FileDescriptor, 0, len(req.GetProtoFile()))
	for _, fdp := range req.GetProtoFile() {
		desc, err := registry.FindFileByPath(fdp.GetName())
		if err != nil {
			return nil, fmt.Errorf("file %q not found in request: %w", fdp.GetName(), err)
		}
		descs = append(descs, desc)
		file := &File{
			ProtoPath:  desc.Path(),
			OutputFile: outputFile(desc.Path()),
			Header:     header(desc.Path()),
			desc:       desc,
		}
		a.files[desc.Path()] = file
		if toGenerate[desc.Path()] && !skipProto(desc.Path()) {
			a.out = append(a.out, file)
			a.generated[file] = true
			a.generatedPaths[desc.Path()] = true
		}
	}

	// Pass 2: index every message and enum before resolving any field, so a
	// forward reference inside the same file resolves.
	for _, desc := range descs {
		file := a.files[desc.Path()]
		enums := desc.Enums()
		for i := 0; i < enums.Len(); i++ {
			a.indexEnum(enums.Get(i), file, nil)
		}
		messages := desc.Messages()
		for i := 0; i < messages.Len(); i++ {
			a.indexMessage(messages.Get(i), file, nil)
		}
	}

	// Pass 3: resolve fields and services for generated files only.
	for _, file := range a.out {
		a.resolveFile(file)
		if err := a.resolveServices(file); err != nil {
			return nil, err
		}
	}

	// Fields bound to a path variable are required in the generated request
	// type, so the client can interpolate them without runtime validation.
	a.markRequiredPathFields()

	// Emit only the declarations reachable from generated HTTP methods.
	a.retainReachable()

	if err := a.checkNameCollisions(); err != nil {
		return nil, err
	}

	for _, file := range a.out {
		if err := a.prepareFile(file); err != nil {
			return nil, err
		}
	}
	return a.out, nil
}

// indexEnum registers one enum.
func (a *analyser) indexEnum(pe protoreflect.EnumDescriptor, file *File, scope []string) {
	parts := append(slices.Clone(scope), string(pe.Name()))
	e := &Enum{
		Name:     string(pe.Name()),
		TSPath:   parts,
		FullName: pe.FullName(),
		File:     file,
		desc:     pe,
	}
	a.reserve(file, e.QualifiedName(), e.FullName, func() bool { return file.RetainsEnum(e) })
	values := pe.Values()
	for i := 0; i < values.Len(); i++ {
		v := values.Get(i)
		e.Values = append(e.Values, &EnumValue{
			Name:    string(v.Name()),
			Number:  int32(v.Number()),
			Comment: leadingComment(v),
		})
	}
	a.enums[e.FullName] = e
}

// indexMessage registers one message and recurses into its children.
func (a *analyser) indexMessage(pm protoreflect.MessageDescriptor, file *File, scope []string) {
	if pm.IsMapEntry() {
		return
	}
	parts := append(slices.Clone(scope), string(pm.Name()))
	m := &Message{
		Name:     string(pm.Name()),
		TSPath:   parts,
		FullName: pm.FullName(),
		WKT:      classifyMessage(pm),
		File:     file,
		desc:     pm,
	}
	a.reserve(file, m.QualifiedName(), m.FullName, func() bool { return file.RetainsMessage(m) })
	a.messages[m.FullName] = m

	enums := pm.Enums()
	for i := 0; i < enums.Len(); i++ {
		a.indexEnum(enums.Get(i), file, parts)
	}
	messages := pm.Messages()
	for i := 0; i < messages.Len(); i++ {
		a.indexMessage(messages.Get(i), file, parts)
	}
}

// reserve records the TypeScript name a declaration asks for. Collisions are
// checked once reachability is known.
func (a *analyser) reserve(file *File, tsName string, fullName protoreflect.FullName, retained func() bool) {
	a.claims[file] = append(a.claims[file], nameClaim{
		name:     tsName,
		fullName: fullName,
		retained: retained,
	})
}

// checkNameCollisions reports the first duplicate TypeScript name among the
// declarations each generated file actually emits.
func (a *analyser) checkNameCollisions() error {
	for _, file := range a.out {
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
		for _, claim := range a.claims[file] {
			if !claim.retained() {
				continue
			}
			if err := add(claim); err != nil {
				return err
			}
		}
		// A retained nested type still emits its namespace even when the parent
		// message itself was pruned. Reserve that root name too.
		for _, m := range file.Messages {
			if file.RetainsMessage(m) || !hasRetainedDescendant(file, m) {
				continue
			}
			if err := add(nameClaim{
				name:     m.RootName(),
				fullName: m.FullName,
				retained: func() bool { return true },
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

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

// resolveFile attaches fields, oneofs and nested declarations.
func (a *analyser) resolveFile(file *File) {
	enums := file.desc.Enums()
	for i := 0; i < enums.Len(); i++ {
		pe := enums.Get(i)
		if e := a.enums[pe.FullName()]; e != nil {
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
		if m := a.resolveMessage(pm); m != nil {
			file.Messages = append(file.Messages, m)
		}
	}
}

func (a *analyser) resolveMessage(pm protoreflect.MessageDescriptor) *Message {
	m := a.messages[pm.FullName()]
	if m == nil {
		return nil
	}
	m.Comment = leadingComment(pm)

	enums := pm.Enums()
	for i := 0; i < enums.Len(); i++ {
		pe := enums.Get(i)
		if e := a.enums[pe.FullName()]; e != nil {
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
		if nm := a.resolveMessage(nested); nm != nil {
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
			Name:      fieldName(string(pf.Name())),
			ProtoName: string(pf.Name()),
			Comment:   leadingComment(pf),
			Type:      a.resolveType(pf),
			Repeated:  pf.IsList(),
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
func (a *analyser) resolveType(fd protoreflect.FieldDescriptor) *Type {
	if fd.IsMap() {
		return &Type{
			Kind:     KindMap,
			MapValue: a.resolveSingular(fd.MapValue()),
		}
	}
	return a.resolveSingular(fd)
}

func (a *analyser) resolveSingular(fd protoreflect.FieldDescriptor) *Type {
	switch fd.Kind() {
	case protoreflect.EnumKind:
		return &Type{Kind: KindEnum, Enum: a.enums[fd.Enum().FullName()]}

	case protoreflect.MessageKind, protoreflect.GroupKind:
		wkt := classifyMessage(fd.Message())
		if wkt == WKTAny {
			return &Type{Kind: KindAny, WKT: WKTAny}
		}
		if wkt != WKTNone {
			return &Type{Kind: KindMessage, WKT: wkt}
		}
		return &Type{Kind: KindMessage, Message: a.messages[fd.Message().FullName()]}

	default:
		return &Type{Kind: KindScalar, Scalar: fd.Kind()}
	}
}

// markRequiredPathFields marks every field along a request path variable as a
// required TypeScript property. Oneof members stay optional.
func (a *analyser) markRequiredPathFields() {
	for _, file := range a.out {
		for _, svc := range file.Services {
			for _, method := range svc.Methods {
				if method.Binding == nil {
					continue
				}
				for _, pv := range method.Binding.PathVariables {
					if pv.Literal != "" {
						continue
					}
					a.markPathVariableRequired(pv)
				}
			}
		}
	}
}

func (a *analyser) markPathVariableRequired(pv *PathVariable) {
	fields := make([]*Field, 0, len(pv.Access.Steps))
	for _, step := range pv.Access.Steps {
		msg := a.messages[step.Message]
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
func (a *analyser) resolveServices(file *File) error {
	services := file.desc.Services()
	for i := 0; i < services.Len(); i++ {
		ps := services.Get(i)
		svc := &Service{
			Name:    string(ps.Name()),
			Comment: leadingComment(ps),
		}
		a.reserve(file, svc.Name, ps.FullName(), func() bool { return hasBindings(svc) })
		methods := ps.Methods()
		for j := 0; j < methods.Len(); j++ {
			m, err := a.buildMethod(methods.Get(j))
			if err != nil {
				return err
			}
			svc.Methods = append(svc.Methods, m)
		}
		file.Services = append(file.Services, svc)
	}
	return nil
}

func (a *analyser) buildMethod(pm protoreflect.MethodDescriptor) (*Method, error) {
	m := &Method{
		Name:            string(pm.Name()),
		Comment:         leadingComment(pm),
		Input:           a.messages[pm.Input().FullName()],
		Output:          a.messages[pm.Output().FullName()],
		ClientStreaming: pm.IsStreamingClient(),
		ServerStreaming: pm.IsStreamingServer(),
	}

	rule, err := httprule.RuleFor(pm)
	if err != nil {
		return nil, err
	}

	// grpc-gateway has no HTTP route for a client-streaming-only RPC; bidi and
	// server-streaming calls can be generated through the stream transport.
	if m.ClientStreaming && !m.ServerStreaming {
		m.SkipReason = "client-streaming RPC: not supported"
		return m, nil
	}
	if rule == nil {
		m.SkipReason = "no google.api.http annotation"
		return m, nil
	}

	tmpl, err := canonicalTemplate(pm.Input(), rule.Template, pm, 0)
	if err != nil {
		return nil, err
	}
	rule.Template = tmpl
	if !rule.Body.Empty() && !rule.Body.IsRoot() {
		body, err := canonicalFieldPath(pm.Input(), rule.Body)
		if err != nil {
			return nil, fmt.Errorf("%s: http rule %d: body: %w", pm.FullName(), 1, err)
		}
		rule.Body = body
	}
	if !rule.ResponseBody.Empty() {
		responseBody, err := canonicalFieldPath(pm.Output(), rule.ResponseBody)
		if err != nil {
			return nil, fmt.Errorf("%s: http rule %d: response_body: %w", pm.FullName(), 1, err)
		}
		rule.ResponseBody = responseBody
	}

	if classifyMessage(pm.Input()) != WKTNone {
		if err := validateWKTInputRule(pm.Input(), rule); err != nil {
			return nil, fmt.Errorf("%s: http rule %d: %w", pm.FullName(), 1, err)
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

	for _, seg := range rule.Template.Segments {
		switch seg.Kind {
		case httprule.LiteralSeg:
			binding.Segments = append(binding.Segments, BindingSegment{Literal: seg.Literal})
		case httprule.VariableSeg:
			v := seg.Variable
			acc, err := a.ResolveAccess(pm.Input(), v.FieldPath)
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
			return nil, fmt.Errorf("%s: http rule %d: path %q contains an unbound wildcard", pm.FullName(), 1, rule.Template.Raw)
		}
	}
	if !binding.BodyAll && !binding.Body.Empty() {
		acc, err := a.ResolveAccess(pm.Input(), binding.Body)
		if err != nil {
			return nil, err
		}
		binding.BodyAccess = acc
	}
	if !binding.ResponseBody.Empty() {
		acc, err := a.ResolveAccess(pm.Output(), binding.ResponseBody)
		if err != nil {
			return nil, err
		}
		binding.ResponseBodyAccess = acc
	}

	leaves, err := queryLeaves(pm.Input(), rule.Template.BoundPaths(), rule.Body, binding.BodyAll)
	if err != nil {
		return nil, err
	}
	for _, leaf := range leaves {
		if leaf.SkipReason != "" {
			binding.SkippedQueryFields = append(binding.SkippedQueryFields, &SkippedQueryField{
				Path:   leaf.Path.String(),
				Reason: leaf.SkipReason,
			})
			continue
		}
		qf, err := a.buildQueryField(pm.Input(), leaf)
		if err != nil {
			return nil, err
		}
		binding.QueryFields = append(binding.QueryFields, qf)
	}

	m.Binding = binding
	return m, nil
}

// ResolveAccess walks a proto field path from msg, using the contract's field
// naming for every hop, and returns the resolved chain.
func (a *analyser) ResolveAccess(msg protoreflect.MessageDescriptor, path []string) (*Access, error) {
	if len(path) == 0 {
		return &Access{}, nil
	}
	fds, err := resolveFields(msg, path)
	if err != nil {
		return nil, err
	}
	acc := &Access{}
	for _, fd := range fds {
		acc.Hops = append(acc.Hops, fieldName(string(fd.Name())))
		acc.Steps = append(acc.Steps, AccessStep{
			Message:   fd.ContainingMessage().FullName(),
			ProtoName: string(fd.Name()),
		})
	}
	last := fds[len(fds)-1]
	acc.Type = a.resolveType(last)
	acc.Repeated = last.IsList()
	acc.Map = last.IsMap()
	return acc, nil
}

func (a *analyser) buildQueryField(root protoreflect.MessageDescriptor, leaf queryLeaf) (*QueryField, error) {
	acc, err := a.ResolveAccess(root, leaf.Path)
	if err != nil {
		return nil, err
	}
	return &QueryField{
		Access:     acc,
		Key:        strings.Join(acc.Hops, "."),
		Leaf:       acc.Type,
		IsRepeated: leaf.Field.IsList(),
		IsMap:      leaf.Field.IsMap(),
	}, nil
}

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
	leaves, err := queryLeaves(input, nil, nil, false)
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
		if isNullValue(t.Enum.FullName) {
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
		if !isPathLeafKind(t.WKT) {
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
// field name or a JSON field name.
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
		if classifyMessage(fd.Message()) != WKTNone {
			return nil, fmt.Errorf(
				"field %q in %s is an inlined well-known type and cannot be traversed",
				name, current.FullName(),
			)
		}
		current = fd.Message()
	}
	return out, nil
}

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

// literalPattern returns the literal text of a variable's sub-template when it
// has no wildcard, e.g. {name=shippers} -> "shippers".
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

// retainReachable marks the declarations reachable from generated HTTP methods
// and drops everything else from the output.
func (a *analyser) retainReachable() {
	for _, f := range a.out {
		if len(f.Services) == 0 {
			continue
		}
		f.retainedMessages = map[protoreflect.FullName]bool{}
		f.retainedEnums = map[protoreflect.FullName]bool{}
	}

	r := &retainer{
		a:        a,
		messages: map[protoreflect.FullName]bool{},
		enums:    map[protoreflect.FullName]bool{},
	}
	for _, f := range a.out {
		if len(f.Services) == 0 {
			r.retainAllFile(f)
		}
	}
	for _, f := range a.out {
		for _, svc := range f.Services {
			for _, m := range svc.Methods {
				if m.Binding == nil {
					continue
				}
				r.message(m.Input)
				if m.Binding.ResponseBodyAccess != nil {
					r.typ(m.Binding.ResponseBodyAccess.Type)
					continue
				}
				r.message(m.Output)
			}
		}
	}
}

func (r *retainer) retainAllFile(f *File) {
	for _, e := range f.Enums {
		r.enum(e)
	}
	var walk func([]*Message)
	walk = func(msgs []*Message) {
		for _, m := range msgs {
			r.message(m)
			for _, e := range m.Enums {
				r.enum(e)
			}
			walk(m.Messages)
		}
	}
	walk(f.Messages)
}

type retainer struct {
	a        *analyser
	messages map[protoreflect.FullName]bool
	enums    map[protoreflect.FullName]bool
}

func (r *retainer) message(m *Message) {
	if m == nil || m.WKT != WKTNone || m.FullName == "" {
		return
	}
	if r.messages[m.FullName] {
		return
	}
	r.messages[m.FullName] = true
	if m.File != nil && r.a.generated[m.File] && m.File.retainedMessages != nil {
		m.File.retainedMessages[m.FullName] = true
	}
	for _, f := range m.Fields {
		r.typ(f.Type)
	}
}

func (r *retainer) enum(e *Enum) {
	if e == nil || isNullValue(e.FullName) {
		return
	}
	if r.enums[e.FullName] {
		return
	}
	r.enums[e.FullName] = true
	if e.File != nil && r.a.generated[e.File] && e.File.retainedEnums != nil {
		e.File.retainedEnums[e.FullName] = true
	}
}

func (r *retainer) typ(t *Type) {
	if t == nil || t.WKT != WKTNone {
		return
	}
	switch t.Kind {
	case KindMap:
		r.typ(t.MapValue)
	case KindEnum:
		r.enum(t.Enum)
	case KindMessage:
		r.message(t.Message)
	}
}
