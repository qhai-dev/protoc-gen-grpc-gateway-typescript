package naming

import (
	"github.com/iancoleman/strcase"
)

// FieldName returns the property name emitted for a proto field: lowerCamelCase
// derived from the proto field name, not the descriptor's json_name. The
// gateway marshaler must be configured to match so response fields use the same
// spelling.
func FieldName(protoName string) string {
	return strcase.ToLowerCamel(protoName)
}
