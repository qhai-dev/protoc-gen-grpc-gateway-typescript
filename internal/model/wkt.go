package model

import (
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/wkt"
)

// WKT classifies a well-known type. It is an alias so the model and the rule
// package share one classification table.
type WKT = wkt.Kind

const (
	WKTNone        = wkt.None
	WKTTimestamp   = wkt.Timestamp
	WKTDuration    = wkt.Duration
	WKTFieldMask   = wkt.FieldMask
	WKTStruct      = wkt.Struct
	WKTValue       = wkt.Value
	WKTListValue   = wkt.ListValue
	WKTEmpty       = wkt.Empty
	WKTAny         = wkt.Any
	WKTDoubleValue = wkt.DoubleValue
	WKTFloatValue  = wkt.FloatValue
	WKTInt64Value  = wkt.Int64Value
	WKTUInt64Value = wkt.UInt64Value
	WKTInt32Value  = wkt.Int32Value
	WKTUInt32Value = wkt.UInt32Value
	WKTBoolValue   = wkt.BoolValue
	WKTStringValue = wkt.StringValue
	WKTBytesValue  = wkt.BytesValue
	WKTHttpBody    = wkt.HttpBody
)

// ClassifyMessage reports the well-known-type flavour of a message.
func ClassifyMessage(msg protoreflect.MessageDescriptor) WKT {
	return wkt.Classify(msg)
}

// IsNullValue reports whether an enum is google.protobuf.NullValue, which maps to
// the TypeScript null type.
func IsNullValue(name protoreflect.FullName) bool {
	return name == "google.protobuf.NullValue"
}

// IsPathLeafWKT reports whether a well-known type can be encoded as one URL path
// segment and parsed by the gateway's path binding.
func IsPathLeafWKT(k WKT) bool {
	return wkt.IsPathLeafKind(k)
}
