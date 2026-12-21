package naming

import (
	"github.com/iancoleman/strcase"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
)

// FieldName returns the property name emitted for a proto field.
//
// Like protoc-gen-grpc-gateway-ts, the default is lowerCamelCase derived from
// the proto field name, not the descriptor's json_name; use_proto_names keeps
// the proto field name as written. The gateway marshaler must be configured to
// match so response fields use the same spelling.
func FieldName(o *config.Options, protoName string) string {
	if o.UseProtoNames {
		return protoName
	}
	return strcase.ToLowerCamel(protoName)
}
