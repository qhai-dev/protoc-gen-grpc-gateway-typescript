// Package model defines the resolved data model consumed by the TypeScript type
// and client renderers. It is the only package that reads protogen and
// protoreflect descriptors.
package model

import (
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
	// TSName is the name used inside its own file: Outer_Inner for nested types.
	TSName string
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
	TSName   string
	FullName protoreflect.FullName
	Comment  string
	Values   []*EnumValue
	File     *File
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
