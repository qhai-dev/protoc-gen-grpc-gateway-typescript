package plugin

import (
	"fmt"
	"slices"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/httprule"
)

// queryLeaf is one query-encodable leaf field reached from the request root.
type queryLeaf struct {
	Path       httprule.FieldPath
	Field      protoreflect.FieldDescriptor
	ParentPath httprule.FieldPath
	SkipReason string
}

// queryLeaves collects the leaf fields of msg that the gateway can populate
// from query parameters, excluding everything bound by boundPaths (the path
// template's variables) and covered by body.
//
// boundPaths and body must already be in canonical proto field names. The
// traversal mirrors grpc-gateway's runtime.PopulateQueryParameters.
func queryLeaves(
	msg protoreflect.MessageDescriptor,
	boundPaths []httprule.FieldPath,
	body httprule.FieldPath,
	bodyAll bool,
) ([]queryLeaf, error) {
	if bodyAll {
		return nil, nil
	}

	skip := make([]httprule.FieldPath, 0, len(boundPaths)+1)
	skip = append(skip, boundPaths...)
	if !body.Empty() && !body.IsRoot() {
		skip = append(skip, body)
	}

	var leaves []queryLeaf
	visited := make([]protoreflect.FullName, 0, 8)
	if err := collectQueryLeaves(msg, nil, skip, &visited, &leaves); err != nil {
		return nil, err
	}
	return leaves, nil
}

func collectQueryLeaves(
	msg protoreflect.MessageDescriptor,
	fieldPrefix httprule.FieldPath,
	skip []httprule.FieldPath,
	visited *[]protoreflect.FullName,
	leaves *[]queryLeaf,
) error {
	if slices.Contains(*visited, msg.FullName()) {
		return nil
	}
	*visited = append(*visited, msg.FullName())
	defer func() { *visited = (*visited)[:len(*visited)-1] }()

	fields := msg.Fields()
	for i := range fields.Len() {
		f := fields.Get(i)

		fp := make(httprule.FieldPath, len(fieldPrefix)+1)
		copy(fp, fieldPrefix)
		fp[len(fieldPrefix)] = string(f.Name())

		if excludedQueryPath(fp, skip) {
			continue
		}

		switch {
		case f.IsMap():
			leaf := queryLeaf{Path: fp, Field: f, ParentPath: fieldPrefix}
			if f.MapValue().Kind() == protoreflect.MessageKind && !isQueryLeaf(f.MapValue().Message()) {
				leaf.SkipReason = fmt.Sprintf(
					"map value type %s cannot be parsed by grpc-gateway from a query parameter",
					f.MapValue().Message().FullName(),
				)
			}
			*leaves = append(*leaves, leaf)

		case f.IsList():
			leaf := queryLeaf{Path: fp, Field: f, ParentPath: fieldPrefix}
			if f.Message() != nil && !isQueryLeaf(f.Message()) {
				leaf.SkipReason = fmt.Sprintf(
					"repeated message type %s cannot be parsed by grpc-gateway from a query parameter",
					f.Message().FullName(),
				)
			}
			*leaves = append(*leaves, leaf)

		case f.Message() != nil:
			if classifyMessage(f.Message()) != WKTNone {
				leaf := queryLeaf{Path: fp, Field: f, ParentPath: fieldPrefix}
				if !isQueryLeaf(f.Message()) {
					leaf.SkipReason = fmt.Sprintf(
						"well-known type %s cannot be parsed by grpc-gateway from a query parameter",
						f.Message().FullName(),
					)
				}
				*leaves = append(*leaves, leaf)
				continue
			}
			if slices.Contains(*visited, f.Message().FullName()) {
				*leaves = append(*leaves, queryLeaf{
					Path:       fp,
					Field:      f,
					ParentPath: fieldPrefix,
					SkipReason: fmt.Sprintf(
						"recursive message type %s cannot be expanded into query parameters",
						f.Message().FullName(),
					),
				})
				continue
			}
			if err := collectQueryLeaves(f.Message(), fp, skip, visited, leaves); err != nil {
				return err
			}

		default:
			*leaves = append(*leaves, queryLeaf{Path: fp, Field: f, ParentPath: fieldPrefix})
		}
	}
	return nil
}

func excludedQueryPath(fp httprule.FieldPath, skip []httprule.FieldPath) bool {
	return slices.ContainsFunc(skip, fp.HasPrefix)
}
