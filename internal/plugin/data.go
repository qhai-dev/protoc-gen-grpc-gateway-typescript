package plugin

import (
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/httprule"
)

// File is the rendering data for one generated proto file.
type File struct {
	ProtoPath  string
	OutputFile string
	Header     string

	Imports  []Import
	Decls    []*Decl
	Services []*Service

	// Helpers the file needs.
	JSONValue bool
	Transport bool
	Streaming bool

	desc             protoreflect.FileDescriptor
	Messages         []*Message
	Enums            []*Enum
	retainedMessages map[protoreflect.FullName]bool
	retainedEnums    map[protoreflect.FullName]bool
	localNames       map[protoreflect.FullName]string
	aliases          map[string]string
}

// Import is one namespace import.
type Import struct {
	ProtoPath string
	Module    string
	Alias     string
}

// RetainsMessage reports whether m is emitted in this file's output. When no
// pruning pass ran, every declaration is retained.
func (f *File) RetainsMessage(m *Message) bool {
	if f == nil || m == nil {
		return false
	}
	if f.retainedMessages == nil {
		return true
	}
	return f.retainedMessages[m.FullName]
}

// RetainsEnum reports whether e is emitted in this file's output. When no
// pruning pass ran, every declaration is retained.
func (f *File) RetainsEnum(e *Enum) bool {
	if f == nil || e == nil {
		return false
	}
	if f.retainedEnums == nil {
		return true
	}
	return f.retainedEnums[e.FullName]
}

// Message is a proto message with its TypeScript name resolved.
type Message struct {
	Name     string
	TSPath   []string
	FullName protoreflect.FullName
	Comment  string

	Fields   []*Field
	Oneofs   []*Oneof
	Messages []*Message
	Enums    []*Enum

	// WKT classifies types inlined as TS values and never imported from a
	// generated file.
	WKT  WKTKind
	File *File

	desc protoreflect.MessageDescriptor
}

// RootName is the top-level identifier that holds this message, including the
// namespace root when the message is nested.
func (m *Message) RootName() string {
	if len(m.TSPath) > 0 {
		return m.TSPath[0]
	}
	return m.Name
}

// QualifiedName is the TypeScript reference from file scope, e.g. Outer.Inner.
func (m *Message) QualifiedName() string {
	if len(m.TSPath) == 0 {
		return m.Name
	}
	return strings.Join(m.TSPath, ".")
}

// Enum is a proto enum with its TypeScript name resolved.
type Enum struct {
	Name     string
	TSPath   []string
	FullName protoreflect.FullName
	Comment  string
	Values   []*EnumValue
	File     *File

	desc protoreflect.EnumDescriptor
}

// RootName is the top-level identifier that holds this enum.
func (e *Enum) RootName() string {
	if len(e.TSPath) > 0 {
		return e.TSPath[0]
	}
	return e.Name
}

// QualifiedName is the TypeScript reference from file scope.
func (e *Enum) QualifiedName() string {
	if len(e.TSPath) == 0 {
		return e.Name
	}
	return strings.Join(e.TSPath, ".")
}

// EnumValue is one member of an enum.
type EnumValue struct {
	Name    string
	Number  int32
	Comment string
}

// Field is one proto field with everything the generators need.
type Field struct {
	Name      string // property name emitted in TypeScript
	ProtoName string
	Comment   string

	Type     *Type
	Repeated bool
	// Oneof is the containing business oneof, or nil.
	Oneof *Oneof
	// Required is true when a generated HTTP binding uses the field as a path
	// variable, so its TypeScript property is emitted without `?`.
	Required bool

	TSType string
}

// Oneof is a business oneof; synthetic ones are excluded.
type Oneof struct {
	Name   string
	Fields []*Field
}

// TypeKind is the shape of a Type.
type TypeKind int

const (
	KindScalar TypeKind = iota
	KindEnum
	KindMessage
	KindMap
	KindAny
)

// Type is a resolved proto type.
type Type struct {
	Kind     TypeKind
	Scalar   protoreflect.Kind
	Enum     *Enum
	Message  *Message
	MapValue *Type
	WKT      WKTKind
}

// Access is a chain of property names leading from the request root to a field.
type Access struct {
	Hops     []string
	Steps    []AccessStep
	Type     *Type
	Repeated bool
	Map      bool
}

// AccessStep identifies one field along an access chain.
type AccessStep struct {
	Message   protoreflect.FullName
	ProtoName string
}

// Service is one proto service.
type Service struct {
	Name    string
	Comment string
	Methods []*Method

	HasGenerated bool
	SkipComments []string
	Transport    string
}

// Method is one RPC with its rendering decisions resolved.
type Method struct {
	Name    string
	Comment string
	Input   *Message
	Output  *Message

	ClientStreaming bool
	ServerStreaming bool
	SkipReason      string
	Binding         *Binding

	// Rendering fields filled once imports and type strings are known.
	QuerySkipComments []string
	InputType         string
	OutputType        string
	Async             bool
	Params            string
	ReturnType        string
	HasQuery          bool
	QueryFields       []*QueryFieldRender
	VoidRequest       bool
	SendKind          string
	TypeArgs          string
	URLExpr           string
	HTTPMethod        string
	BodyKind          string
	BodyAccess        string
}

// QueryFieldRender is one query parameter with its TypeScript emission ready.
type QueryFieldRender struct {
	Kind       string // "map", "repeated", "scalar"
	KeyTS      string
	AccessExpr string
	Encode     string
}

// Binding is one HTTP binding with every rendering decision resolved.
type Binding struct {
	HTTPMethod string
	Template   *httprule.Template

	BodyAll    bool
	Body       httprule.FieldPath
	BodyAccess *Access

	ResponseBody       httprule.FieldPath
	ResponseBodyAccess *Access

	Segments      []BindingSegment
	PathVariables []*PathVariable
	QueryFields   []*QueryField

	SkippedQueryFields []*SkippedQueryField
}

// BindingSegment is one path segment: either a literal or a resolved variable.
type BindingSegment struct {
	Literal  string
	Variable *PathVariable
}

// PathVariable is one path template variable with its access chain resolved.
type PathVariable struct {
	FieldPath  httprule.FieldPath
	Access     *Access
	Required   bool
	Literal    string
	AccessExpr string
}

// SkippedQueryField is one request leaf that cannot be sent as a query parameter.
type SkippedQueryField struct {
	Path   string
	Reason string
}

// QueryField is one leaf field collected for query parameter encoding.
type QueryField struct {
	Access     *Access
	Key        string
	Leaf       *Type
	IsRepeated bool
	IsMap      bool
	Encode     string
}

// Decl is one node of the type declaration tree rendered into the file.
type Decl struct {
	Kind    string // "enum", "message", "namespace"
	Name    string
	Comment string
	Depth   int

	// Enum rendering.
	Values []EnumValueView

	// Message rendering.
	Empty  bool
	Oneof  string // "plain", "single", "intersection"
	Fields []FieldView
	Plain  []FieldView
	Groups []OneofGroupView

	Children []*Decl

	message *Message
	enum    *Enum
}

// EnumValueView is one enum member as the template renders it.
type EnumValueView struct {
	Comment string
	Name    string
	Depth   int
}

// FieldView is one plain field as the template renders it.
type FieldView struct {
	Comment  string
	Name     string
	Type     string
	Depth    int
	Optional bool
}

// OneofGroupView is one oneof choice group.
type OneofGroupView struct {
	Arms []ArmView
}

// ArmView is one union arm of a oneof group.
type ArmView struct {
	Depth      int
	Terminator string
	Fields     []ArmFieldView
}

// ArmFieldView is one property of a oneof arm.
type ArmFieldView struct {
	Name     string
	Type     string
	Depth    int
	Optional bool
	Never    bool
}
