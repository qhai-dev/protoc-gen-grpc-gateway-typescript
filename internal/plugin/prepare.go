package plugin

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// declRef is one retained declaration in emission order.
type declRef struct {
	kind    string // "message" or "enum"
	message *Message
	enum    *Enum
}

func buildDeclarations(f *File) []declRef {
	var out []declRef
	for _, e := range f.Enums {
		if f.RetainsEnum(e) {
			out = append(out, declRef{kind: "enum", enum: e})
		}
	}
	var walk func([]*Message)
	walk = func(msgs []*Message) {
		for _, m := range msgs {
			if f.RetainsMessage(m) {
				out = append(out, declRef{kind: "message", message: m})
			}
			for _, e := range m.Enums {
				if f.RetainsEnum(e) {
					out = append(out, declRef{kind: "enum", enum: e})
				}
			}
			walk(m.Messages)
		}
	}
	walk(f.Messages)
	return out
}

// importSet assigns namespace import aliases in first-use order.
type importSet struct {
	modules map[string]string
	aliases map[string]string
}

func newImportSet() *importSet {
	return &importSet{
		modules: map[string]string{},
		aliases: map[string]string{},
	}
}

func (s *importSet) reserve(names ...string) {
	for _, name := range names {
		if name == "" {
			continue
		}
		if _, taken := s.aliases[name]; !taken {
			s.aliases[name] = ""
		}
	}
}

func (s *importSet) add(module, baseAlias string) string {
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

func (s *importSet) alias(module string) (string, bool) {
	alias, ok := s.modules[module]
	return alias, ok
}

// importTarget is one external proto file the rendered file references.
type importTarget struct {
	protoPath string
	module    string
	baseAlias string
}

// collector walks every type expression the renderers will emit, in emission
// order, recording namespace imports and whether JsonValue is needed.
type collector struct {
	source      string
	file        *File
	generated   map[string]bool
	targets     []importTarget
	seenTargets map[string]bool
	jsonValue   bool
}

func (c *collector) collectFile(decls []declRef) error {
	for _, d := range decls {
		if d.kind != "message" {
			continue
		}
		where := string(d.message.FullName)
		for _, field := range renderedFields(d.message) {
			if err := c.collectType(field.Type, where+"."+field.ProtoName); err != nil {
				return err
			}
		}
	}
	for _, svc := range c.file.Services {
		for _, m := range svc.Methods {
			if m.Binding == nil {
				continue
			}
			where := svc.Name + "." + m.Name
			if err := c.collectMessageType(m.Input, where+" request"); err != nil {
				return err
			}
			if m.Binding.ResponseBodyAccess != nil {
				if err := c.collectType(m.Binding.ResponseBodyAccess.Type, where+" response_body"); err != nil {
					return err
				}
				continue
			}
			if err := c.collectMessageType(m.Output, where+" response"); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *collector) collectType(t *Type, where string) error {
	if t == nil {
		return fmt.Errorf("%s: %s has an unresolved type", c.source, where)
	}
	if t.WKT != WKTNone {
		if wktNeedsJSON(t.WKT) {
			c.jsonValue = true
		}
		return nil
	}
	switch t.Kind {
	case KindMap:
		return c.collectType(t.MapValue, where+" map value")
	case KindAny:
		return nil
	case KindEnum:
		return c.collectEnum(t.Enum, where)
	case KindMessage:
		return c.collectMessageType(t.Message, where)
	default:
		if !isScalarKind(t.Scalar) {
			return fmt.Errorf("%s: %s has unsupported scalar kind %d", c.source, where, t.Scalar)
		}
		return nil
	}
}

func (c *collector) collectMessageType(m *Message, where string) error {
	if m == nil {
		return fmt.Errorf("%s: %s references an unresolved message", c.source, where)
	}
	if m.WKT != WKTNone {
		if wktNeedsJSON(m.WKT) {
			c.jsonValue = true
		}
		return nil
	}
	if m.File == nil {
		return fmt.Errorf("%s: %s references message %s, which has no generated file", c.source, where, m.FullName)
	}
	if m.File.ProtoPath == c.source {
		if !c.file.RetainsMessage(m) {
			return fmt.Errorf(
				"%s: %s references message %s, which was pruned from this file",
				c.source, where, m.FullName,
			)
		}
		return nil
	}
	return c.addImport(m.File.ProtoPath, where)
}

func (c *collector) collectEnum(e *Enum, where string) error {
	if e == nil {
		return fmt.Errorf("%s: %s references an unresolved enum", c.source, where)
	}
	if isNullValue(e.FullName) {
		return nil
	}
	if e.File == nil {
		return fmt.Errorf("%s: %s references enum %s, which has no generated file", c.source, where, e.FullName)
	}
	if e.File.ProtoPath == c.source {
		if !c.file.RetainsEnum(e) {
			return fmt.Errorf(
				"%s: %s references enum %s, which was pruned from this file",
				c.source, where, e.FullName,
			)
		}
		return nil
	}
	return c.addImport(e.File.ProtoPath, where)
}

func (c *collector) addImport(targetProto, where string) error {
	if !c.generated[targetProto] {
		return fmt.Errorf(
			"%s: %s references %s, which is not generated by this request; add it to the protoc invocation",
			c.source, where, targetProto,
		)
	}
	module, baseAlias, ok := importPath(c.source, targetProto)
	if !ok {
		return fmt.Errorf("%s: %s references %s, which cannot be imported", c.source, where, targetProto)
	}
	if c.seenTargets[targetProto] {
		return nil
	}
	c.seenTargets[targetProto] = true
	c.targets = append(c.targets, importTarget{
		protoPath: targetProto,
		module:    module,
		baseAlias: baseAlias,
	})
	return nil
}

// prepareFile resolves imports, type strings, helper needs and method rendering
// fields for one generated file.
func (a *analyser) prepareFile(f *File) error {
	decls := buildDeclarations(f)

	transport := false
	streaming := false
	for _, svc := range f.Services {
		for _, m := range svc.Methods {
			if m.Binding == nil {
				continue
			}
			transport = true
			if m.ClientStreaming || m.ServerStreaming {
				streaming = true
			}
		}
	}

	c := &collector{
		source:      f.ProtoPath,
		file:        f,
		generated:   a.generatedPaths,
		seenTargets: map[string]bool{},
	}
	if err := c.collectFile(decls); err != nil {
		return err
	}
	f.JSONValue = c.jsonValue
	f.Transport = transport
	f.Streaming = streaming

	// Resolve query encoders once so collision checks and rendering agree.
	for _, svc := range f.Services {
		for _, m := range svc.Methods {
			if m.Binding == nil {
				continue
			}
			for _, qf := range m.Binding.QueryFields {
				leaf := qf.Leaf
				if qf.IsMap && leaf != nil {
					leaf = leaf.MapValue
				}
				if leaf == nil {
					return fmt.Errorf("%s: %s.%s: query field %q has no resolved type",
						f.ProtoPath, svc.Name, m.Name, qf.Key)
				}
				qf.Encode = queryEncoder(leaf)
			}
		}
	}

	var helperNames []string
	if f.JSONValue {
		helperNames = append(helperNames, "JsonValue")
	}
	if f.Transport {
		helperNames = append(helperNames, "HttpRequest", "HttpRequestOptions", "HttpCallOptions")
	}
	if f.Streaming {
		helperNames = append(helperNames, "StreamingHttpRequest", "ServerStream", "DuplexStream")
	}

	declared := declaredNames(f, decls)
	if err := checkHelperCollisions(f.ProtoPath, helperNames, declared); err != nil {
		return err
	}
	if err := checkTypeScriptNameCollisions(f, decls); err != nil {
		return err
	}

	usedTypes, usedValues := usedTypeScriptGlobals(f, decls)
	importSet := newImportSet()
	reservedNames := slices.Concat(
		helperNames,
		slices.Collect(maps.Keys(declared)),
		slices.Collect(maps.Keys(declarationSimpleNames(decls))),
		slices.Collect(maps.Keys(usedTypes)),
		slices.Collect(maps.Keys(usedValues)),
	)
	slices.Sort(reservedNames)
	importSet.reserve(reservedNames...)
	f.aliases = map[string]string{}
	for _, target := range c.targets {
		alias, exists := importSet.alias(target.module)
		if !exists {
			alias = importSet.add(target.module, target.baseAlias)
			f.Imports = append(f.Imports, Import{
				ProtoPath: target.protoPath,
				Module:    target.module,
				Alias:     alias,
			})
		}
		f.aliases[target.protoPath] = alias
	}

	f.localNames = map[protoreflect.FullName]string{}
	for _, d := range decls {
		switch d.kind {
		case "message":
			f.localNames[d.message.FullName] = d.message.QualifiedName()
		case "enum":
			f.localNames[d.enum.FullName] = d.enum.QualifiedName()
		}
	}

	for _, d := range decls {
		if d.kind != "message" {
			continue
		}
		for _, field := range renderedFields(d.message) {
			typ, err := typeRef(f, field.Type, field.Repeated)
			if err != nil {
				return fmt.Errorf("%s: field %s: %w", f.ProtoPath, field.ProtoName, err)
			}
			field.TSType = typ
		}
	}

	if err := prepareServices(f); err != nil {
		return err
	}

	f.Decls = buildDeclTree(decls)
	return nil
}

func prepareServices(f *File) error {
	for _, svc := range f.Services {
		svc.HasGenerated = false
		svc.SkipComments = nil
		svc.Transport = "HttpRequest"
		hasStreaming := false
		generated := make([]*Method, 0, len(svc.Methods))
		for _, m := range svc.Methods {
			if m.SkipReason != "" {
				svc.SkipComments = append(svc.SkipComments, fmt.Sprintf("// %s not generated: %s", m.Name, m.SkipReason))
			}
			if m.Binding == nil {
				continue
			}
			svc.HasGenerated = true
			generated = append(generated, m)
			if m.ClientStreaming || m.ServerStreaming {
				hasStreaming = true
			}
			if err := prepareMethod(f, m); err != nil {
				return err
			}
		}
		svc.Methods = generated
		if hasStreaming {
			svc.Transport = "StreamingHttpRequest"
		}
	}
	return nil
}

func prepareMethod(f *File, m *Method) error {
	b := m.Binding
	kind := streamKindFor(m)

	inType, err := messageType(f, m.Input)
	if err != nil {
		return fmt.Errorf("%s: %w", f.ProtoPath, err)
	}
	outType, err := methodOutputType(f, m)
	if err != nil {
		return fmt.Errorf("%s: %w", f.ProtoPath, err)
	}

	m.InputType = inType
	m.OutputType = outType
	m.HTTPMethod = b.HTTPMethod
	m.Async = kind == streamNone
	switch kind {
	case streamServer:
		m.SendKind = "serverStream"
		m.TypeArgs = outType
		m.ReturnType = "ServerStream<" + outType + ">"
	case streamDuplex:
		m.SendKind = "duplexStream"
		m.TypeArgs = inType + ", " + outType
		m.ReturnType = "DuplexStream<" + inType + ", " + outType + ">"
	default:
		m.TypeArgs = outType
		m.ReturnType = "Promise<" + outType + ">"
	}

	m.QuerySkipComments = nil
	for _, skipped := range b.SkippedQueryFields {
		m.QuerySkipComments = append(m.QuerySkipComments, fmt.Sprintf(
			"// %s: query field %q is not encoded: %s", m.Name, skipped.Path, skipped.Reason))
	}

	m.QueryFields = nil
	for _, qf := range b.QueryFields {
		r := &QueryFieldRender{
			AccessExpr: accessChain("request", qf.Access.Hops),
			Encode:     qf.Encode,
		}
		switch {
		case qf.IsMap:
			r.Kind = "map"
			r.KeyTS = "`" + escapeTemplate(qf.Key) + "[${key}]`"
		case qf.IsRepeated:
			r.Kind = "repeated"
			r.KeyTS = quote(qf.Key)
		default:
			r.Kind = "scalar"
			r.KeyTS = quote(qf.Key)
		}
		m.QueryFields = append(m.QueryFields, r)
	}
	m.HasQuery = len(m.QueryFields) > 0

	usesRequestPath := false
	for _, pv := range b.PathVariables {
		if pv.Literal != "" {
			continue
		}
		usesRequestPath = true
		if pv.Required {
			pv.AccessExpr = requiredAccessChain("request", pv.Access.Hops)
		} else {
			pv.AccessExpr = accessChain("request", pv.Access.Hops)
		}
	}

	needsRequest := true
	if kind == streamDuplex {
		needsRequest = usesRequestPath || len(b.QueryFields) > 0 || b.BodyAll || b.BodyAccess != nil
	}
	if needsRequest {
		m.Params = "request: " + inType + ", options?: HttpCallOptions"
	} else {
		m.Params = "options?: HttpCallOptions"
	}
	if kind == streamNone || needsRequest {
		m.VoidRequest = !usesRequestPath && len(b.QueryFields) == 0 && !b.BodyAll && b.BodyAccess == nil
	}

	m.URLExpr = urlExpression(b)

	m.BodyKind = ""
	m.BodyAccess = ""
	switch {
	case b.BodyAll:
		m.BodyKind = "all"
	case b.BodyAccess != nil:
		m.BodyKind = "access"
		m.BodyAccess = accessChain("request", b.BodyAccess.Hops)
	}
	return nil
}

func methodOutputType(f *File, m *Method) (string, error) {
	if m.Binding.ResponseBodyAccess != nil {
		acc := m.Binding.ResponseBodyAccess
		return typeRef(f, acc.Type, acc.Repeated)
	}
	return messageType(f, m.Output)
}

type streamKind int

const (
	streamNone streamKind = iota
	streamServer
	streamDuplex
)

func streamKindFor(m *Method) streamKind {
	if m.ClientStreaming && m.ServerStreaming {
		return streamDuplex
	}
	if m.ServerStreaming {
		return streamServer
	}
	return streamNone
}

// urlExpression renders the URL assembly, including query string appending.
func urlExpression(b *Binding) string {
	var literal strings.Builder
	literal.WriteString("`")
	if len(b.Segments) == 0 {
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
			literal.WriteString(escapeTemplate(pv.Literal))
			continue
		}
		literal.WriteString("${")
		literal.WriteString(pv.AccessExpr)
		literal.WriteString("}")
	}
	if b.Template.Verb != "" {
		literal.WriteString(":")
		literal.WriteString(escapeTemplate(b.Template.Verb))
	}
	literal.WriteString("`")

	if len(b.QueryFields) == 0 {
		return literal.String()
	}
	return fmt.Sprintf("%s.concat(queryString === \"\" ? \"\" : `?${queryString}`)", literal.String())
}

func hasBindings(svc *Service) bool {
	for _, m := range svc.Methods {
		if m.Binding != nil {
			return true
		}
	}
	return false
}

// declaredNames collects the top-level TypeScript identifiers the file emits:
// each declaration's namespace root plus every service class.
func declaredNames(f *File, decls []declRef) map[string]bool {
	names := map[string]bool{}
	for _, d := range decls {
		switch d.kind {
		case "message":
			names[d.message.RootName()] = true
		case "enum":
			names[d.enum.RootName()] = true
		}
	}
	for _, svc := range f.Services {
		if hasBindings(svc) {
			names[svc.Name] = true
		}
	}
	return names
}

// declarationSimpleNames collects every emitted message and enum's simple name.
func declarationSimpleNames(decls []declRef) map[string]bool {
	names := map[string]bool{}
	for _, d := range decls {
		switch d.kind {
		case "message":
			names[d.message.Name] = true
		case "enum":
			names[d.enum.Name] = true
		}
	}
	return names
}

// nestedDeclarationNames returns the simple names of declarations below the
// file scope, which are emitted inside a namespace.
func nestedDeclarationNames(decls []declRef) map[string]bool {
	names := map[string]bool{}
	for _, d := range decls {
		switch d.kind {
		case "message":
			if len(d.message.TSPath) > 1 {
				names[d.message.Name] = true
			}
		case "enum":
			if len(d.enum.TSPath) > 1 {
				names[d.enum.Name] = true
			}
		}
	}
	return names
}

func checkHelperCollisions(protoPath string, helperNames []string, declared map[string]bool) error {
	names := slices.Clone(helperNames)
	slices.Sort(names)
	for _, name := range names {
		if declared[name] {
			return fmt.Errorf(
				"%s: declaration %q collides with a generated helper of the same name; rename it in the proto",
				protoPath, name,
			)
		}
	}
	return nil
}

func checkTypeScriptNameCollisions(f *File, decls []declRef) error {
	typeNames, valueNames := emittedNamespaces(f, decls)
	nested := nestedDeclarationNames(decls)

	all := maps.Clone(typeNames)
	maps.Copy(all, valueNames)
	maps.Copy(all, nested)
	for _, name := range slices.Sorted(maps.Keys(all)) {
		if isReservedIdentifier(name) {
			return fmt.Errorf(
				"%s: declaration %q is a TypeScript reserved word; rename it in the proto",
				f.ProtoPath, name,
			)
		}
	}
	topLevel := declaredNames(f, decls)
	for _, name := range slices.Sorted(maps.Keys(nested)) {
		if topLevel[name] {
			return fmt.Errorf(
				"%s: nested declaration %q shadows a top-level declaration of the same name inside its namespace; rename it in the proto",
				f.ProtoPath, name,
			)
		}
	}
	allTypes := maps.Clone(typeNames)
	maps.Copy(allTypes, nested)
	for _, name := range slices.Sorted(maps.Keys(allTypes)) {
		if isReservedTypeName(name) {
			return fmt.Errorf(
				"%s: declaration %q is a TypeScript type keyword and cannot name a type; rename it in the proto",
				f.ProtoPath, name,
			)
		}
	}

	usedTypes, usedValues := usedTypeScriptGlobals(f, decls)
	for _, name := range slices.Sorted(maps.Keys(usedTypes)) {
		if typeNames[name] || (name == "Record" && nested[name]) {
			return fmt.Errorf(
				"%s: declaration %q shadows TypeScript type %q used by generated code; rename it in the proto",
				f.ProtoPath, name, name,
			)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(usedValues)) {
		if valueNames[name] {
			return fmt.Errorf(
				"%s: declaration %q shadows TypeScript global %q used by generated code; rename it in the proto",
				f.ProtoPath, name, name,
			)
		}
	}
	if f.JSONValue && nested["JsonValue"] {
		return fmt.Errorf(
			"%s: declaration %q collides with a generated helper of the same name; rename it in the proto",
			f.ProtoPath, "JsonValue",
		)
	}
	return nil
}

func emittedNamespaces(f *File, decls []declRef) (typeNames, valueNames map[string]bool) {
	typeNames = map[string]bool{}
	valueNames = map[string]bool{}
	for _, d := range decls {
		switch d.kind {
		case "message":
			typeNames[d.message.RootName()] = true
		case "enum":
			typeNames[d.enum.RootName()] = true
			valueNames[d.enum.RootName()] = true
		}
	}
	for _, svc := range f.Services {
		if !hasBindings(svc) {
			continue
		}
		typeNames[svc.Name] = true
		valueNames[svc.Name] = true
	}
	return typeNames, valueNames
}

func usedTypeScriptGlobals(f *File, decls []declRef) (types, values map[string]bool) {
	types = map[string]bool{}
	values = map[string]bool{}

	if f.Transport {
		for _, name := range []string{"Promise", "Omit", "HeadersInit", "AbortSignal"} {
			types[name] = true
		}
	}
	if f.Streaming {
		types["Error"] = true
	}

	recordNeeded := false
	for _, d := range decls {
		if d.kind != "message" {
			continue
		}
		if len(d.message.Fields) == 0 {
			recordNeeded = true
		}
		for _, field := range renderedFields(d.message) {
			if typeNeedsRecord(field.Type) {
				recordNeeded = true
			}
		}
	}
	for _, svc := range f.Services {
		for _, m := range svc.Methods {
			if messageNeedsRecord(m.Input) || messageNeedsRecord(m.Output) {
				recordNeeded = true
			}
			if m.Binding == nil {
				continue
			}
			if m.Binding.ResponseBodyAccess != nil && typeNeedsRecord(m.Binding.ResponseBodyAccess.Type) {
				recordNeeded = true
			}
			if len(m.Binding.QueryFields) > 0 {
				values["URLSearchParams"] = true
			}
			for _, qf := range m.Binding.QueryFields {
				if qf.IsMap {
					values["Object"] = true
				}
				if qf.Encode == "JSON.stringify" {
					values["JSON"] = true
				} else {
					values["String"] = true
				}
			}
		}
	}
	if recordNeeded {
		types["Record"] = true
	}
	return types, values
}

// splitOneofs separates fields that are plain optional properties from oneofs
// with a real choice.
func splitOneofs(m *Message) (plain []*Field, groups []*Oneof) {
	for _, f := range m.Fields {
		if f.Oneof == nil || len(f.Oneof.Fields) == 1 {
			plain = append(plain, f)
		}
	}
	for _, o := range m.Oneofs {
		if len(o.Fields) > 1 {
			groups = append(groups, o)
		}
	}
	return plain, groups
}

// renderedFields returns fields in the order the type renderer first renders
// them.
func renderedFields(m *Message) []*Field {
	if len(m.Oneofs) == 0 {
		return m.Fields
	}
	plain, groups := splitOneofs(m)
	if len(groups) == 0 {
		return m.Fields
	}
	out := slices.Clone(plain)
	for _, o := range groups {
		out = append(out, o.Fields...)
	}
	return out
}
