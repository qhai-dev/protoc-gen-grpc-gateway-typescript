// Package model defines the resolved data model consumed by the TypeScript type
// and client renderers. It is the only package that reads protogen and
// protoreflect descriptors.
package model

import (
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Model is the resolved view of one CodeGeneratorRequest.
type Model struct {
	// Files holds only the files that are actually generated, in request order.
	Files []*File

	messages map[protoreflect.FullName]*Message
	enums    map[protoreflect.FullName]*Enum
}

// File is one proto file scheduled for generation.
type File struct {
	proto     *protogen.File
	ProtoPath string

	Messages []*Message
	Enums    []*Enum
	Services []*Service

	// retainedMessages and retainedEnums hold the declarations that will be
	// emitted. They are nil for a file that was not pruned (no services or a
	// hand-built model), in which case every declaration is kept.
	retainedMessages map[protoreflect.FullName]bool
	retainedEnums    map[protoreflect.FullName]bool
}

// IsEmpty reports whether the file declares no messages, enums or services.
// Nested declarations cannot exist without a top-level message or enum, so
// checking the top level is enough.
func (f *File) IsEmpty() bool {
	return len(f.Messages) == 0 && len(f.Enums) == 0 && len(f.Services) == 0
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
	// TSName is the simple name declared inside its containing namespace:
	// Inner for Outer.Inner.
	TSName string
	// TSPath is the path from the file scope to this declaration, e.g.
	// [Outer Inner]. It is empty in hand-built models, where TSName is
	// treated as a top-level name.
	TSPath []string
	// FullName is the proto full name.
	FullName protoreflect.FullName
	Comment  string

	Fields   []*Field
	Oneofs   []*Oneof
	Messages []*Message
	Enums    []*Enum

	// WKT classifies types inlined as TS values and never imported from a
	// generated file.
	WKT WKT

	// File is nil for inlined well-known types, which are never generated.
	File *File
}

// Enum is a proto enum with its TypeScript name resolved.
type Enum struct {
	// TSName is the simple name declared inside its containing namespace:
	// Kind for Outer.Kind.
	TSName string
	// TSPath is the path from the file scope to this declaration, e.g.
	// [Outer Kind]. It is empty in hand-built models, where TSName is
	// treated as a top-level name.
	TSPath   []string
	FullName protoreflect.FullName
	Comment  string
	Values   []*EnumValue
	File     *File
}

// TSRootName is the top-level identifier that holds this message, including
// the namespace root when the message is nested.
func (m *Message) TSRootName() string {
	if len(m.TSPath) > 0 {
		return m.TSPath[0]
	}
	return m.TSName
}

// TSQualifiedName is the TypeScript reference from file scope, e.g. Outer.Inner.
func (m *Message) TSQualifiedName() string {
	if len(m.TSPath) == 0 {
		return m.TSName
	}
	return strings.Join(m.TSPath, ".")
}

// TSRootName is the top-level identifier that holds this enum, including the
// namespace root when the enum is nested.
func (e *Enum) TSRootName() string {
	if len(e.TSPath) > 0 {
		return e.TSPath[0]
	}
	return e.TSName
}

// TSQualifiedName is the TypeScript reference from file scope, e.g. Outer.Kind.
func (e *Enum) TSQualifiedName() string {
	if len(e.TSPath) == 0 {
		return e.TSName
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
	// Name is the property name emitted in TypeScript: json_name by default,
	// the proto name when use_proto_names=true.
	Name string
	// ProtoName is always the descriptor's name.
	ProtoName string
	// JSONName is the descriptor's canonical JSON name.
	JSONName string
	Comment  string

	Type        *Type
	Cardinality Cardinality
	// Oneof is the containing business oneof, or nil. Synthetic oneofs created
	// for proto3 optional fields are never reported here.
	Oneof *Oneof
}

// Oneof is a business oneof; synthetic ones are excluded.
type Oneof struct {
	Name   string
	Fields []*Field
}

// putMessage registers a message in the lookup index.
func (m *Model) putMessage(msg *Message) { m.messages[msg.FullName] = msg }

// putEnum registers an enum in the lookup index.
func (m *Model) putEnum(e *Enum) { m.enums[e.FullName] = e }

// LookupMessage resolves a proto full name.
func (m *Model) LookupMessage(name protoreflect.FullName) *Message { return m.messages[name] }

// LookupEnum resolves a proto full name.
func (m *Model) LookupEnum(name protoreflect.FullName) *Enum { return m.enums[name] }
