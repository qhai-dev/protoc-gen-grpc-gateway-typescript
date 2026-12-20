// Package wkt classifies message types that are inlined as TypeScript values:
// google.protobuf well-known types and google.api.HttpBody. No file is
// generated for them and no import is emitted for them.
package wkt

import "google.golang.org/protobuf/reflect/protoreflect"

// Kind is the well-known-type flavour of a message.
type Kind int

const (
	// None is an ordinary message.
	None Kind = iota
	Timestamp
	Duration
	FieldMask
	Struct
	Value
	ListValue
	Empty
	Any
	DoubleValue
	FloatValue
	Int64Value
	UInt64Value
	Int32Value
	UInt32Value
	BoolValue
	StringValue
	BytesValue
	HttpBody
)

// Classify reports the well-known-type flavour of a message.
func Classify(msg protoreflect.MessageDescriptor) Kind {
	if msg == nil {
		return None
	}
	return byName[string(msg.FullName())]
}

// IsQueryLeaf reports whether the gateway's query parser accepts this
// well-known type as one query string value. Every classified well-known type
// is non-recursive, but Any, ListValue, Empty and HttpBody fall through the
// gateway's parseMessage switch and are rejected at runtime.
func IsQueryLeaf(msg protoreflect.MessageDescriptor) bool {
	switch Classify(msg) {
	case Timestamp, Duration, FieldMask, Struct, Value,
		DoubleValue, FloatValue, Int64Value, UInt64Value,
		Int32Value, UInt32Value, BoolValue, StringValue, BytesValue:
		return true
	}
	return false
}

// IsPathLeafKind reports whether a well-known type kind can be encoded as one
// URL path segment with String(value) and parsed by the gateway's path binding.
// Struct and Value are parseable by the gateway from JSON text, but the path
// renderer has no JSON encoding path, so they are excluded here too.
func IsPathLeafKind(k Kind) bool {
	switch k {
	case Timestamp, Duration, FieldMask,
		DoubleValue, FloatValue, Int64Value, UInt64Value,
		Int32Value, UInt32Value, BoolValue, StringValue, BytesValue:
		return true
	}
	return false
}

var byName = map[string]Kind{
	"google.protobuf.Timestamp":   Timestamp,
	"google.protobuf.Duration":    Duration,
	"google.protobuf.FieldMask":   FieldMask,
	"google.protobuf.Struct":      Struct,
	"google.protobuf.Value":       Value,
	"google.protobuf.ListValue":   ListValue,
	"google.protobuf.Empty":       Empty,
	"google.protobuf.Any":         Any,
	"google.protobuf.DoubleValue": DoubleValue,
	"google.protobuf.FloatValue":  FloatValue,
	"google.protobuf.Int64Value":  Int64Value,
	"google.protobuf.UInt64Value": UInt64Value,
	"google.protobuf.Int32Value":  Int32Value,
	"google.protobuf.UInt32Value": UInt32Value,
	"google.protobuf.BoolValue":   BoolValue,
	"google.protobuf.StringValue": StringValue,
	"google.protobuf.BytesValue":  BytesValue,
	"google.api.HttpBody":         HttpBody,
}
