package plugin

import "google.golang.org/protobuf/reflect/protoreflect"

// WKTKind classifies message types that are inlined as TypeScript values:
// google.protobuf well-known types and google.api.HttpBody.
type WKTKind int

const (
	WKTNone WKTKind = iota
	WKTTimestamp
	WKTDuration
	WKTFieldMask
	WKTStruct
	WKTValue
	WKTListValue
	WKTEmpty
	WKTAny
	WKTDoubleValue
	WKTFloatValue
	WKTInt64Value
	WKTUInt64Value
	WKTInt32Value
	WKTUInt32Value
	WKTBoolValue
	WKTStringValue
	WKTBytesValue
	WKTHttpBody
)

// classifyMessage reports the well-known-type flavour of a message.
func classifyMessage(msg protoreflect.MessageDescriptor) WKTKind {
	if msg == nil {
		return WKTNone
	}
	return byFullName[string(msg.FullName())]
}

// isQueryLeaf reports whether the gateway's query parser accepts this
// well-known type as one query string value.
func isQueryLeaf(msg protoreflect.MessageDescriptor) bool {
	switch classifyMessage(msg) {
	case WKTTimestamp, WKTDuration, WKTFieldMask, WKTStruct, WKTValue,
		WKTDoubleValue, WKTFloatValue, WKTInt64Value, WKTUInt64Value,
		WKTInt32Value, WKTUInt32Value, WKTBoolValue, WKTStringValue, WKTBytesValue:
		return true
	}
	return false
}

// isPathLeafKind reports whether a well-known type kind can be encoded as one
// URL path segment and parsed by the gateway's path binding.
func isPathLeafKind(k WKTKind) bool {
	switch k {
	case WKTTimestamp, WKTDuration, WKTFieldMask,
		WKTDoubleValue, WKTFloatValue, WKTInt64Value, WKTUInt64Value,
		WKTInt32Value, WKTUInt32Value, WKTBoolValue, WKTStringValue, WKTBytesValue:
		return true
	}
	return false
}

// isNullValue reports whether an enum is google.protobuf.NullValue.
func isNullValue(name protoreflect.FullName) bool {
	return name == "google.protobuf.NullValue"
}

// wktNeedsJSON reports whether rendering k needs the JsonValue helper.
func wktNeedsJSON(k WKTKind) bool {
	return k == WKTStruct || k == WKTValue || k == WKTListValue
}

var byFullName = map[string]WKTKind{
	"google.protobuf.Timestamp":   WKTTimestamp,
	"google.protobuf.Duration":    WKTDuration,
	"google.protobuf.FieldMask":   WKTFieldMask,
	"google.protobuf.Struct":      WKTStruct,
	"google.protobuf.Value":       WKTValue,
	"google.protobuf.ListValue":   WKTListValue,
	"google.protobuf.Empty":       WKTEmpty,
	"google.protobuf.Any":         WKTAny,
	"google.protobuf.DoubleValue": WKTDoubleValue,
	"google.protobuf.FloatValue":  WKTFloatValue,
	"google.protobuf.Int64Value":  WKTInt64Value,
	"google.protobuf.UInt64Value": WKTUInt64Value,
	"google.protobuf.Int32Value":  WKTInt32Value,
	"google.protobuf.UInt32Value": WKTUInt32Value,
	"google.protobuf.BoolValue":   WKTBoolValue,
	"google.protobuf.StringValue": WKTStringValue,
	"google.protobuf.BytesValue":  WKTBytesValue,
	"google.api.HttpBody":         WKTHttpBody,
}
