package plugin

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// typeRef renders a field's TypeScript type, adding [] for repeated fields.
// Parentheses around the element are only emitted when the element contains a
// union or an object literal, where `[]` would otherwise bind wrongly.
func typeRef(file *File, t *Type, repeated bool) (string, error) {
	base, err := baseTypeRef(file, t)
	if err != nil {
		return "", err
	}
	if !repeated {
		return base, nil
	}
	if strings.ContainsAny(base, "|&") || strings.HasPrefix(base, "{") {
		return "(" + base + ")[]", nil
	}
	return base + "[]", nil
}

// baseTypeRef renders the TypeScript type for a proto type.
func baseTypeRef(file *File, t *Type) (string, error) {
	if t == nil {
		return "", fmt.Errorf("unresolved type")
	}
	// A well-known type is inlined before its Kind is considered.
	if t.WKT != WKTNone {
		return wktType(t.WKT)
	}
	switch t.Kind {
	case KindMap:
		value, err := baseTypeRef(file, t.MapValue)
		if err != nil {
			return "", fmt.Errorf("map value: %w", err)
		}
		return fmt.Sprintf("Record<string, %s>", value), nil

	case KindAny:
		return `{ "@type": string; [key: string]: unknown }`, nil

	case KindEnum:
		return enumRef(file, t.Enum)

	case KindMessage:
		return messageRef(file, t.Message)

	default:
		return scalarRef(t)
	}
}

// wktType renders a well-known type as the TypeScript type protojson produces.
func wktType(k WKTKind) (string, error) {
	switch k {
	case WKTTimestamp:
		return "string", nil // RFC3339
	case WKTDuration:
		return "string", nil // e.g. "3.5s"
	case WKTFieldMask:
		return "string", nil // comma-separated paths
	case WKTEmpty:
		return "Record<string, never>", nil
	case WKTStruct:
		return "Record<string, JsonValue>", nil
	case WKTValue:
		return "JsonValue", nil
	case WKTListValue:
		return "JsonValue[]", nil
	case WKTAny:
		return `{ "@type": string; [key: string]: unknown }`, nil
	case WKTDoubleValue, WKTFloatValue, WKTInt32Value, WKTUInt32Value,
		WKTInt64Value, WKTUInt64Value:
		return "number | null", nil
	case WKTBoolValue:
		return "boolean | null", nil
	case WKTStringValue, WKTBytesValue:
		return "string | null", nil
	case WKTHttpBody:
		return `{ contentType?: string; data?: string; extensions?: { "@type": string; [key: string]: unknown }[] }`, nil
	}
	return "", fmt.Errorf("unsupported well-known type %d", k)
}

func scalarRef(t *Type) (string, error) {
	switch t.Scalar {
	case protoreflect.DoubleKind, protoreflect.FloatKind,
		protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind,
		protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return "number", nil

	case protoreflect.BoolKind:
		return "boolean", nil

	case protoreflect.StringKind, protoreflect.BytesKind:
		// bytes is base64 in protojson.
		return "string", nil

	default:
		return "", fmt.Errorf("unsupported scalar kind %d", t.Scalar)
	}
}

func messageRef(file *File, m *Message) (string, error) {
	if m == nil {
		return "", fmt.Errorf("unresolved message")
	}
	if name, ok := file.localNames[m.FullName]; ok {
		return name, nil
	}
	if m.File == nil || file == nil {
		return "", fmt.Errorf("message %s has no generated file", m.FullName)
	}
	alias, ok := file.aliases[m.File.ProtoPath]
	if !ok {
		return "", fmt.Errorf("message %s has no import alias", m.FullName)
	}
	return alias + "." + m.QualifiedName(), nil
}

func enumRef(file *File, e *Enum) (string, error) {
	if e == nil {
		return "", fmt.Errorf("unresolved enum")
	}
	if isNullValue(e.FullName) {
		return "null", nil
	}
	if name, ok := file.localNames[e.FullName]; ok {
		return name, nil
	}
	if e.File == nil || file == nil {
		return "", fmt.Errorf("enum %s has no generated file", e.FullName)
	}
	alias, ok := file.aliases[e.File.ProtoPath]
	if !ok {
		return "", fmt.Errorf("enum %s has no import alias", e.FullName)
	}
	return alias + "." + e.QualifiedName(), nil
}

// messageType renders the TypeScript type of a message, inlining well-known
// types when the RPC takes or returns one directly.
func messageType(file *File, m *Message) (string, error) {
	if m == nil {
		return "", fmt.Errorf("unresolved message")
	}
	return typeRef(file, &Type{Kind: KindMessage, WKT: m.WKT, Message: m}, false)
}

// queryEncoder picks the conversion for one query value. JSON types are objects
// in TypeScript, and String() would send "[object Object]"; the gateway parses
// those as JSON. Every other leaf is a scalar or a WKT represented as a string.
func queryEncoder(t *Type) string {
	if t.Kind == KindAny ||
		t.WKT == WKTStruct || t.WKT == WKTValue ||
		t.WKT == WKTListValue || t.WKT == WKTHttpBody {
		return "JSON.stringify"
	}
	return "String"
}

func typeNeedsRecord(t *Type) bool {
	if t == nil {
		return false
	}
	return t.Kind == KindMap || t.WKT == WKTStruct || t.WKT == WKTEmpty
}

func messageNeedsRecord(m *Message) bool {
	return m != nil && (m.WKT == WKTStruct || m.WKT == WKTEmpty)
}

func isScalarKind(k protoreflect.Kind) bool {
	switch k {
	case protoreflect.DoubleKind, protoreflect.FloatKind,
		protoreflect.Int64Kind, protoreflect.Uint64Kind, protoreflect.Int32Kind,
		protoreflect.Fixed64Kind, protoreflect.Fixed32Kind, protoreflect.BoolKind,
		protoreflect.StringKind, protoreflect.BytesKind, protoreflect.Uint32Kind,
		protoreflect.Sfixed32Kind, protoreflect.Sfixed64Kind, protoreflect.Sint32Kind,
		protoreflect.Sint64Kind:
		return true
	}
	return false
}
