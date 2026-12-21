// Package plan turns the resolved proto model into per-file rendering plans.
//
// A FilePlan answers every question a renderer would otherwise discover while
// writing TypeScript: which declarations the file has and in what order, which
// fixed helpers and imports it needs, which names those helpers reserve, how
// method bindings are named, and how each query field and path segment is
// encoded. The renderer consumes the plan and only produces text.
package plan

import (
	"fmt"
	"maps"
	"slices"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/codegen"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/model"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/naming"
)

// DeclarationKind identifies one emitted type declaration.
type DeclarationKind int

const (
	DeclarationMessage DeclarationKind = iota
	DeclarationEnum
)

// Declaration is one message or enum in output order.
type Declaration struct {
	Kind    DeclarationKind
	Message *model.Message
	Enum    *model.Enum
}

// Plan is the complete rendering plan for one CodeGeneratorRequest.
type Plan struct {
	Files []*FilePlan
}

// FilePlan is the rendering plan for one proto file.
type FilePlan struct {
	Model      *model.File
	ProtoPath  string
	OutputFile string

	// Declarations lists every emitted message and enum in output order.
	Declarations []Declaration
	// Helpers lists the fixed helpers the file needs, in emission order.
	Helpers []codegen.HelperKind
	// Imports lists the namespace imports the file needs, in first-use order.
	Imports []ImportSpec
	// Services describes the client declarations to render.
	Services []*ServicePlan

	importsByProto map[string]ImportSpec
	reserved       map[string]bool
}

// ImportSpec is one namespace import and the alias it must use.
type ImportSpec struct {
	ProtoPath string
	Module    string
	Alias     string
}

// ServicePlan is one service's client declarations.
type ServicePlan struct {
	Name    string
	Comment string
	Methods []*MethodPlan
}

// MethodPlan is one RPC and the bindings that will be rendered for it.
type MethodPlan struct {
	Name       string
	Comment    string
	SkipReason string

	Input  *model.Message
	Output *model.Message

	ClientStreaming bool
	ServerStreaming bool
	Bindings        []*BindingPlan
}

// BindingPlan is one HTTP binding with every rendering decision resolved.
type BindingPlan struct {
	ClientName string
	HTTPMethod string
	Verb       string

	BodyAll            bool
	BodyAccess         *model.Access
	ResponseBodyAccess *model.Access

	Segments           []model.BindingSegment
	PathVariables      []*model.PathVariable
	QueryFields        []*QueryFieldPlan
	SkippedQueryFields []*model.SkippedQueryField
}

// QueryFieldPlan is one query parameter with its encoding resolved.
type QueryFieldPlan struct {
	Key        string
	Access     *model.Access
	IsRepeated bool
	IsMap      bool
	Encode     codegen.QueryEncode
}

// Build computes the rendering plan for every generated file in m.
func Build(m *model.Model, cfg *config.Options) (*Plan, error) {
	generated := make(map[string]bool, len(m.Files))
	for _, f := range m.Files {
		generated[f.ProtoPath] = true
	}
	out := &Plan{}
	for _, f := range m.Files {
		fp, err := buildFile(f, cfg, generated)
		if err != nil {
			return nil, err
		}
		out.Files = append(out.Files, fp)
	}
	return out, nil
}

func buildFile(f *model.File, cfg *config.Options, generated map[string]bool) (*FilePlan, error) {
	fp := &FilePlan{
		Model:          f,
		ProtoPath:      f.ProtoPath,
		OutputFile:     naming.OutputFile(f.ProtoPath),
		Declarations:   buildDeclarations(f),
		importsByProto: map[string]ImportSpec{},
	}

	services, transport, streaming, multiSeg, err := buildServices(f)
	if err != nil {
		return nil, err
	}
	fp.Services = services

	collector := &collector{
		cfg:         cfg,
		source:      f.ProtoPath,
		fp:          fp,
		generated:   generated,
		seenTargets: map[string]bool{},
	}
	if err := collector.collectFile(); err != nil {
		return nil, err
	}

	if collector.jsonValue {
		fp.Helpers = append(fp.Helpers, codegen.HelperJSONValue)
	}
	if transport {
		fp.Helpers = append(fp.Helpers, codegen.HelperTransportContract)
		if streaming {
			fp.Helpers = append(fp.Helpers, codegen.HelperStreamTransportContract)
		}
	}
	if multiSeg {
		fp.Helpers = append(fp.Helpers, codegen.HelperEncodePathSegments)
	}

	fp.reserved = map[string]bool{}
	for _, kind := range fp.Helpers {
		for _, name := range codegen.HelperSpecFor(kind).ReservedNames() {
			fp.reserved[name] = true
		}
	}

	declared := declaredNames(fp)
	if err := checkHelperCollisions(f.ProtoPath, fp.reserved, declared); err != nil {
		return nil, err
	}
	if err := checkTypeScriptNameCollisions(f.ProtoPath, fp, cfg); err != nil {
		return nil, err
	}

	// Reserve every top-level identifier, nested simple name, helper name and
	// TypeScript global the file uses before assigning import aliases, so an
	// imported file cannot shadow a local declaration, a generated helper or a
	// global such as Record. Nested simple names are reserved too because a
	// namespace body can shadow an import alias used inside it.
	importSet := codegen.NewImportSet()
	usedTypes, usedValues := usedTypeScriptGlobals(fp, cfg)
	reservedNames := slices.Concat(
		slices.Collect(maps.Keys(fp.reserved)),
		slices.Collect(maps.Keys(declared)),
		slices.Collect(maps.Keys(declarationSimpleNames(fp))),
		slices.Collect(maps.Keys(usedTypes)),
		slices.Collect(maps.Keys(usedValues)),
	)
	slices.Sort(reservedNames)
	importSet.Reserve(reservedNames...)
	for _, target := range collector.targets {
		alias, exists := importSet.Alias(target.module)
		if !exists {
			alias = importSet.Add(target.module, target.baseAlias)
			fp.Imports = append(fp.Imports, ImportSpec{
				ProtoPath: target.protoPath,
				Module:    target.module,
				Alias:     alias,
			})
		}
		fp.importsByProto[target.protoPath] = ImportSpec{
			ProtoPath: target.protoPath,
			Module:    target.module,
			Alias:     alias,
		}
	}

	return fp, nil
}

// buildDeclarations lists retained declarations in the exact order the types
// renderer emits them: top-level enums, then each message followed by its
// enums and nested messages.
func buildDeclarations(f *model.File) []Declaration {
	var out []Declaration
	for _, e := range f.Enums {
		if f.RetainsEnum(e) {
			out = append(out, Declaration{Kind: DeclarationEnum, Enum: e})
		}
	}
	var walk func([]*model.Message)
	walk = func(msgs []*model.Message) {
		for _, m := range msgs {
			if f.RetainsMessage(m) {
				out = append(out, Declaration{Kind: DeclarationMessage, Message: m})
			}
			for _, e := range m.Enums {
				if f.RetainsEnum(e) {
					out = append(out, Declaration{Kind: DeclarationEnum, Enum: e})
				}
			}
			walk(m.Messages)
		}
	}
	walk(f.Messages)
	return out
}

// buildServices resolves every binding into a rendering plan and reports the
// client-wide helper needs: whether any binding exists, whether any binding is
// streaming, and whether any path variable spans multiple segments.
func buildServices(f *model.File) ([]*ServicePlan, bool, bool, bool, error) {
	var out []*ServicePlan
	transport := false
	streaming := false
	multiSeg := false

	for _, svc := range f.Services {
		sp := &ServicePlan{
			Name:    svc.Name,
			Comment: svc.Comment,
		}
		// Class methods live on a per-service type, so names only have to be
		// unique inside that service.
		scope := map[string]int{}
		for _, m := range svc.Methods {
			mp := &MethodPlan{
				Name:            m.Name,
				Comment:         m.Comment,
				SkipReason:      m.SkipReason,
				Input:           m.Input,
				Output:          m.Output,
				ClientStreaming: m.ClientStreaming,
				ServerStreaming: m.ServerStreaming,
			}
			for i, b := range m.Bindings {
				transport = true
				if m.Streaming {
					streaming = true
				}
				name := m.Name
				if i > 0 {
					name = fmt.Sprintf("%sBinding%d", m.Name, i+1)
				}
				bp := &BindingPlan{
					ClientName:         uniqueName(name, scope),
					HTTPMethod:         b.HTTPMethod,
					Verb:               b.Template.Verb,
					BodyAll:            b.BodyAll,
					BodyAccess:         b.BodyAccess,
					ResponseBodyAccess: b.ResponseBodyAccess,
					Segments:           b.Segments,
					PathVariables:      b.PathVariables,
					SkippedQueryFields: b.SkippedQueryFields,
				}
				for _, seg := range b.Segments {
					if seg.Variable != nil && seg.Variable.Literal == "" && seg.Variable.MultiSeg {
						multiSeg = true
					}
				}
				for _, qf := range b.QueryFields {
					leaf := qf.Leaf
					if qf.IsMap && leaf != nil {
						leaf = leaf.MapValue
					}
					if leaf == nil {
						return nil, false, false, false, fmt.Errorf(
							"%s: %s.%s: query field %q has no resolved type",
							f.ProtoPath, svc.Name, m.Name, qf.Key,
						)
					}
					bp.QueryFields = append(bp.QueryFields, &QueryFieldPlan{
						Key:        qf.Key,
						Access:     qf.Access,
						IsRepeated: qf.IsRepeated,
						IsMap:      qf.IsMap,
						Encode:     queryEncode(leaf),
					})
				}
				mp.Bindings = append(mp.Bindings, bp)
			}
			sp.Methods = append(sp.Methods, mp)
		}
		out = append(out, sp)
	}
	return out, transport, streaming, multiSeg, nil
}

// declaredNames collects the top-level TypeScript identifiers the file emits:
// each declaration's namespace root plus every service class.
func declaredNames(fp *FilePlan) map[string]bool {
	names := map[string]bool{}
	for _, d := range fp.Declarations {
		switch d.Kind {
		case DeclarationMessage:
			names[d.Message.TSRootName()] = true
		case DeclarationEnum:
			names[d.Enum.TSRootName()] = true
		}
	}
	for _, svc := range fp.Services {
		if hasBindings(svc) {
			names[svc.Name] = true
		}
	}
	return names
}

// declarationSimpleNames collects every emitted message and enum's simple name,
// including nested declarations that live inside a namespace.
func declarationSimpleNames(fp *FilePlan) map[string]bool {
	names := map[string]bool{}
	for _, d := range fp.Declarations {
		switch d.Kind {
		case DeclarationMessage:
			names[d.Message.TSName] = true
		case DeclarationEnum:
			names[d.Enum.TSName] = true
		}
	}
	return names
}

// nestedDeclarationNames returns the simple names of declarations below the
// file scope, which are emitted inside a namespace.
func nestedDeclarationNames(fp *FilePlan) map[string]bool {
	names := map[string]bool{}
	for _, d := range fp.Declarations {
		switch d.Kind {
		case DeclarationMessage:
			if len(d.Message.TSPath) > 1 {
				names[d.Message.TSName] = true
			}
		case DeclarationEnum:
			if len(d.Enum.TSPath) > 1 {
				names[d.Enum.TSName] = true
			}
		}
	}
	return names
}

func hasBindings(svc *ServicePlan) bool {
	for _, m := range svc.Methods {
		if len(m.Bindings) > 0 {
			return true
		}
	}
	return false
}

// RenderedFields returns fields in the order the type renderer first renders
// them, which decides alias assignment when two imports share a base alias.
func RenderedFields(m *model.Message, cfg *config.Options) []*model.Field {
	if cfg.OneofStyle != config.OneofStyleUnion || len(m.Oneofs) == 0 {
		return m.Fields
	}
	plain, groups := SplitOneofs(m)
	if len(groups) == 0 {
		return m.Fields
	}
	out := slices.Clone(plain)
	for _, o := range groups {
		out = append(out, o.Fields...)
	}
	return out
}

// checkHelperCollisions fails generation when an emitted declaration shares a
// name with a fixed helper. A duplicate declaration is a TypeScript compile
// error, so the proto has to rename its declaration instead.
func checkHelperCollisions(protoPath string, reserved, declared map[string]bool) error {
	// Sorted so a proto with several collisions always reports the same one.
	for _, name := range slices.Sorted(maps.Keys(reserved)) {
		if declared[name] {
			return fmt.Errorf(
				"%s: declaration %q collides with a generated helper of the same name; rename it in the proto",
				protoPath, name,
			)
		}
	}
	return nil
}

// checkTypeScriptNameCollisions rejects declarations that are TypeScript
// keywords or that shadow global types and values used by the generated file.
// A message named Record would turn every map type into a reference to the
// local non-generic Record alias.
func checkTypeScriptNameCollisions(protoPath string, fp *FilePlan, cfg *config.Options) error {
	typeNames, valueNames := emittedNamespaces(fp, cfg)
	nested := nestedDeclarationNames(fp)

	all := maps.Clone(typeNames)
	maps.Copy(all, valueNames)
	maps.Copy(all, nested)
	for _, name := range slices.Sorted(maps.Keys(all)) {
		if naming.IsReservedIdentifier(name) {
			return fmt.Errorf(
				"%s: declaration %q is a TypeScript reserved word; rename it in the proto",
				protoPath, name,
			)
		}
	}
	// Inside a namespace, an unqualified reference to a top-level type resolves
	// to a nested declaration of the same simple name. Reject that shadowing
	// instead of silently changing which type a field refers to.
	topLevel := declaredNames(fp)
	for _, name := range slices.Sorted(maps.Keys(nested)) {
		if topLevel[name] {
			return fmt.Errorf(
				"%s: nested declaration %q shadows a top-level declaration of the same name inside its namespace; rename it in the proto",
				protoPath, name,
			)
		}
	}
	allTypes := maps.Clone(typeNames)
	maps.Copy(allTypes, nested)
	for _, name := range slices.Sorted(maps.Keys(allTypes)) {
		if naming.IsReservedTypeName(name) {
			return fmt.Errorf(
				"%s: declaration %q is a TypeScript type keyword and cannot name a type; rename it in the proto",
				protoPath, name,
			)
		}
	}

	usedTypes, usedValues := usedTypeScriptGlobals(fp, cfg)
	for _, name := range slices.Sorted(maps.Keys(usedTypes)) {
		if typeNames[name] || (name == "Record" && nested[name]) {
			return fmt.Errorf(
				"%s: declaration %q shadows TypeScript type %q used by generated code; rename it in the proto",
				protoPath, name, name,
			)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(usedValues)) {
		if valueNames[name] {
			return fmt.Errorf(
				"%s: declaration %q shadows TypeScript global %q used by generated code; rename it in the proto",
				protoPath, name, name,
			)
		}
	}
	if fp.HasHelper(codegen.HelperJSONValue) && nested["JsonValue"] {
		return fmt.Errorf(
			"%s: declaration %q collides with a generated helper of the same name; rename it in the proto",
			protoPath, "JsonValue",
		)
	}
	return nil
}

// emittedNamespaces returns the top-level type-namespace and value-namespace
// names the file will declare. A nested enum with a runtime value makes its
// namespace root a runtime value too.
func emittedNamespaces(fp *FilePlan, cfg *config.Options) (typeNames, valueNames map[string]bool) {
	typeNames = map[string]bool{}
	valueNames = map[string]bool{}
	for _, d := range fp.Declarations {
		switch d.Kind {
		case DeclarationMessage:
			typeNames[d.Message.TSRootName()] = true
		case DeclarationEnum:
			typeNames[d.Enum.TSRootName()] = true
			if cfg.EnumStyle != config.EnumStyleUnion {
				valueNames[d.Enum.TSRootName()] = true
			}
		}
	}
	for _, svc := range fp.Services {
		if !hasBindings(svc) {
			continue
		}
		typeNames[svc.Name] = true
		valueNames[svc.Name] = true
	}
	return typeNames, valueNames
}

func usedTypeScriptGlobals(fp *FilePlan, cfg *config.Options) (types, values map[string]bool) {
	types = map[string]bool{}
	values = map[string]bool{}

	if fp.HasHelper(codegen.HelperTransportContract) {
		for _, name := range []string{"Promise", "Omit", "HeadersInit", "AbortSignal"} {
			types[name] = true
		}
	}
	if fp.HasHelper(codegen.HelperStreamTransportContract) {
		types["Error"] = true
	}
	if fp.HasHelper(codegen.HelperEncodePathSegments) {
		values["String"] = true
		values["encodeURIComponent"] = true
	}

	recordNeeded := false
	for _, d := range fp.Declarations {
		if d.Kind != DeclarationMessage {
			continue
		}
		if len(d.Message.Fields) == 0 {
			recordNeeded = true
		}
		for _, field := range RenderedFields(d.Message, cfg) {
			if typeNeedsRecord(field.Type) {
				recordNeeded = true
			}
		}
	}
	for _, svc := range fp.Services {
		for _, m := range svc.Methods {
			if messageNeedsRecord(m.Input) || messageNeedsRecord(m.Output) {
				recordNeeded = true
			}
			for _, b := range m.Bindings {
				if b.ResponseBodyAccess != nil && typeNeedsRecord(b.ResponseBodyAccess.Type) {
					recordNeeded = true
				}
				if len(b.QueryFields) > 0 {
					values["URLSearchParams"] = true
				}
				for _, qf := range b.QueryFields {
					if qf.IsMap {
						values["Object"] = true
					}
					switch qf.Encode {
					case codegen.QueryEncodeJSON:
						values["JSON"] = true
					default:
						values["String"] = true
					}
				}
				for _, pv := range b.PathVariables {
					if pv.Literal != "" {
						continue
					}
					values["String"] = true
					values["Error"] = true
					if !pv.MultiSeg {
						values["encodeURIComponent"] = true
					}
				}
			}
		}
	}
	if recordNeeded {
		types["Record"] = true
	}
	return types, values
}

func typeNeedsRecord(t *model.Type) bool {
	if t == nil {
		return false
	}
	if t.Kind == model.KindMap || t.WKT == model.WKTStruct || t.WKT == model.WKTEmpty {
		return true
	}
	return false
}

func messageNeedsRecord(m *model.Message) bool {
	return m != nil && (m.WKT == model.WKTStruct || m.WKT == model.WKTEmpty)
}

// SplitOneofs separates fields that are plain optional properties from oneofs
// with a real choice. A single-member oneof has no combination to enforce, so
// its member is emitted as a plain optional property.
func SplitOneofs(m *model.Message) (plain []*model.Field, groups []*model.Oneof) {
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

// uniqueName keeps exported names unique inside one rendering scope.
func uniqueName(name string, used map[string]int) string {
	used[name]++
	if used[name] == 1 {
		return name
	}
	return fmt.Sprintf("%s%d", name, used[name])
}

// queryEncode picks the conversion for one query value. JSON types are objects
// in TypeScript, and String() would send "[object Object]"; the gateway parses
// those as JSON. Every other leaf is a scalar or a WKT that protojson
// represents as a string.
func queryEncode(t *model.Type) codegen.QueryEncode {
	if t.Kind == model.KindAny ||
		t.WKT == model.WKTStruct || t.WKT == model.WKTValue ||
		t.WKT == model.WKTListValue || t.WKT == model.WKTHttpBody {
		return codegen.QueryEncodeJSON
	}
	return codegen.QueryEncodeString
}

// HasHelper reports whether the file needs a fixed helper.
func (f *FilePlan) HasHelper(kind codegen.HelperKind) bool {
	return slices.Contains(f.Helpers, kind)
}

// AliasFor returns the namespace alias assigned to an imported proto file.
func (f *FilePlan) AliasFor(protoPath string) (string, bool) {
	imp, ok := f.importsByProto[protoPath]
	if !ok {
		return "", false
	}
	return imp.Alias, true
}
