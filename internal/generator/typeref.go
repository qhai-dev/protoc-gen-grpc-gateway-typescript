package generator

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/model"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/plan"
)

// Renderer renders proto types as TypeScript type expressions for one output
// file. Imports and helper needs were decided by the plan; the renderer only
// resolves names.
type Renderer struct {
	cfg *config.Options
	fp  *plan.FilePlan
	// local maps a proto type name to the TypeScript name declared in the types
	// file of the same proto.
	local map[protoreflect.FullName]string
}

// NewRenderer starts a renderer for one output file.
func NewRenderer(cfg *config.Options, fp *plan.FilePlan, local map[protoreflect.FullName]string) *Renderer {
	return &Renderer{cfg: cfg, fp: fp, local: local}
}

// Type renders a field's type, adding [] for repeated fields.
//
// Parentheses around the element are only emitted when the element contains a
// union or an object literal, where `[]` would otherwise bind wrongly.
func (r *Renderer) Type(t *model.Type, repeated bool) (string, error) {
	base, err := r.Base(t)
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

// Base renders the TypeScript type for a proto type. An unresolved or
// unsupported type is an error: emitting `unknown` would silently widen the
// contract and compile.
func (r *Renderer) Base(t *model.Type) (string, error) {
	if t == nil {
		return "", fmt.Errorf("unresolved type")
	}
	// A well-known type is inlined before its Kind is considered: Timestamp is a
	// message on the wire but a string in the JSON form this SDK speaks, and
	// Struct/Value are messages that map to JsonValue.
	if t.WKT != model.WKTNone {
		return r.wkt(t.WKT)
	}
	switch t.Kind {
	case model.KindMap:
		// JSON object keys are always strings, whatever the proto key type is.
		value, err := r.Base(t.MapValue)
		if err != nil {
			return "", fmt.Errorf("map value: %w", err)
		}
		return fmt.Sprintf("Record<string, %s>", value), nil

	case model.KindAny:
		return `{ "@type": string; [key: string]: unknown }`, nil

	case model.KindEnum:
		return r.enum(t.Enum)

	case model.KindMessage:
		return r.message(t.Message)

	default:
		return r.scalar(t)
	}
}

// wkt renders a well-known type as the TypeScript type protojson produces.
func (r *Renderer) wkt(w model.WKT) (string, error) {
	switch w {
	case model.WKTTimestamp:
		return "string", nil // RFC3339
	case model.WKTDuration:
		return "string", nil // e.g. "3.5s"
	case model.WKTFieldMask:
		return "string", nil // comma-separated paths
	case model.WKTEmpty:
		return "Record<string, never>", nil
	case model.WKTStruct:
		return "Record<string, JsonValue>", nil
	case model.WKTValue:
		return "JsonValue", nil
	case model.WKTListValue:
		return "JsonValue[]", nil
	case model.WKTAny:
		return `{ "@type": string; [key: string]: unknown }`, nil
	case model.WKTDoubleValue, model.WKTFloatValue, model.WKTInt32Value, model.WKTUInt32Value:
		return "number | null", nil
	case model.WKTInt64Value, model.WKTUInt64Value:
		if r.cfg.LongType == config.LongTypeNumber {
			return "number | null", nil
		}
		return "string | null", nil
	case model.WKTBoolValue:
		return "boolean | null", nil
	case model.WKTStringValue, model.WKTBytesValue:
		return "string | null", nil
	case model.WKTHttpBody:
		return `{ contentType?: string; data?: string; extensions?: { "@type": string; [key: string]: unknown }[] }`, nil
	}
	return "", fmt.Errorf("unsupported well-known type %d", w)
}

func (r *Renderer) scalar(t *model.Type) (string, error) {
	switch t.Scalar {
	case protoreflect.DoubleKind, protoreflect.FloatKind,
		protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return "number", nil

	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		// Matches protojson, which writes 64-bit integers as strings to avoid
		// precision loss past Number.MAX_SAFE_INTEGER.
		if r.cfg.LongType == config.LongTypeNumber {
			return "number", nil
		}
		return "string", nil

	case protoreflect.BoolKind:
		return "boolean", nil

	case protoreflect.StringKind, protoreflect.BytesKind:
		// bytes is base64 in protojson.
		return "string", nil

	default:
		return "", fmt.Errorf("unsupported scalar kind %d", t.Scalar)
	}
}

// message renders a message reference using the alias assigned by the plan.
func (r *Renderer) message(m *model.Message) (string, error) {
	if m == nil {
		return "", fmt.Errorf("unresolved message")
	}
	if name, ok := r.local[m.FullName]; ok {
		return name, nil
	}
	if m.File == nil || r.fp == nil {
		return "", fmt.Errorf("message %s has no generated file", m.FullName)
	}
	alias, ok := r.fp.AliasFor(m.File.ProtoPath)
	if !ok {
		return "", fmt.Errorf("message %s has no import alias", m.FullName)
	}
	return alias + "." + m.TSName, nil
}

// enum renders an enum reference using the alias assigned by the plan.
func (r *Renderer) enum(e *model.Enum) (string, error) {
	if e == nil {
		return "", fmt.Errorf("unresolved enum")
	}
	if model.IsNullValue(e.FullName) {
		return "null", nil
	}
	if name, ok := r.local[e.FullName]; ok {
		return name, nil
	}
	if e.File == nil || r.fp == nil {
		return "", fmt.Errorf("enum %s has no generated file", e.FullName)
	}
	alias, ok := r.fp.AliasFor(e.File.ProtoPath)
	if !ok {
		return "", fmt.Errorf("enum %s has no import alias", e.FullName)
	}
	return alias + "." + e.TSName, nil
}
