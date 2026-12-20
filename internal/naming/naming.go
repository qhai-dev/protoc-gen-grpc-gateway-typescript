package naming

import (
	"strings"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
)

// FieldName returns the property name emitted for a proto field.
//
// protojson accepts both names on input, but the response side depends on the
// gateway marshaler, so use_proto_names must match the gateway's configuration.
func FieldName(o *config.Options, jsonName, protoName string) string {
	if o.UseProtoNames {
		return protoName
	}
	return jsonName
}

// TypeName builds the TypeScript name for a message or enum, folding nesting
// into the name protoc-gen-go style: Outer_Inner.
func TypeName(o *config.Options, parts []string) string {
	return strings.Join(parts, o.NestedNameSeparator)
}
