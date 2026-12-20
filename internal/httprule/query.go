package httprule

import (
	"fmt"
	"slices"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/wkt"
)

// Leaf is one query-encodable leaf field reached from the request root.
type Leaf struct {
	// Path is the proto field path from the request root, in proto names.
	Path FieldPath
	// Field is the descriptor of the leaf field.
	Field protoreflect.FieldDescriptor
	// ParentPath is the chain of singular message fields leading to the leaf's
	// parent, so templates can emit request.a?.b.
	ParentPath FieldPath
	// SkipReason is non-empty when the field cannot be expressed as a query
	// parameter at all; the client must not emit it.
	SkipReason string
}

// QueryLeaves collects the leaf fields of msg that the gateway can populate from
// query parameters, excluding everything bound by boundPaths (the path
// template's variables) and covered by body.
//
// boundPaths and body must already be in canonical proto field names; the model
// canonicalizes every annotation path before calling QueryLeaves.
//
// The traversal mirrors runtime.PopulateQueryParameters:
//
//   - singular message fields are recursed into and become dotted names,
//   - repeated scalars and enums become same-name repeated parameters,
//   - maps become name[key]=value and are never expanded further,
//   - well-known types are single values parsed from one string, so they are
//     leaves even though they are messages,
//   - repeated non-WKT messages cannot be expressed (the gateway's parser
//     rejects them), so they are returned with SkipReason set.
//
// Exclusions are prefix-based, so binding "user" also excludes "user.name".
// Cycle protection is per recursion path rather than a global visited set, so a
// message type reached through two different fields expands in both places.
func QueryLeaves(
	msg protoreflect.MessageDescriptor,
	boundPaths []FieldPath,
	body FieldPath,
	bodyAll bool,
) ([]Leaf, error) {
	if bodyAll {
		return nil, nil
	}

	skip := make([]FieldPath, 0, len(boundPaths)+1)
	skip = append(skip, boundPaths...)
	if !body.Empty() && !body.IsRoot() {
		skip = append(skip, body)
	}

	var leaves []Leaf
	visited := make([]protoreflect.FullName, 0, 8)
	if err := collect(msg, nil, skip, &visited, &leaves); err != nil {
		return nil, err
	}
	return leaves, nil
}

func collect(
	msg protoreflect.MessageDescriptor,
	fieldPrefix FieldPath,
	skip []FieldPath,
	visited *[]protoreflect.FullName,
	leaves *[]Leaf,
) error {
	if slices.Contains(*visited, msg.FullName()) {
		return nil
	}
	*visited = append(*visited, msg.FullName())
	defer func() { *visited = (*visited)[:len(*visited)-1] }()

	fields := msg.Fields()
	for i := range fields.Len() {
		f := fields.Get(i)

		fp := make(FieldPath, len(fieldPrefix)+1)
		copy(fp, fieldPrefix)
		fp[len(fieldPrefix)] = string(f.Name())

		if excluded(fp, skip) {
			continue
		}

		switch {
		case f.IsMap():
			leaf := Leaf{Path: fp, Field: f, ParentPath: fieldPrefix}
			if f.MapValue().Kind() == protoreflect.MessageKind && !wkt.IsQueryLeaf(f.MapValue().Message()) {
				leaf.SkipReason = fmt.Sprintf(
					"map value type %s cannot be parsed by grpc-gateway from a query parameter",
					f.MapValue().Message().FullName(),
				)
			}
			*leaves = append(*leaves, leaf)

		case f.IsList():
			leaf := Leaf{Path: fp, Field: f, ParentPath: fieldPrefix}
			if f.Message() != nil && !wkt.IsQueryLeaf(f.Message()) {
				leaf.SkipReason = fmt.Sprintf(
					"repeated message type %s cannot be parsed by grpc-gateway from a query parameter",
					f.Message().FullName(),
				)
			}
			*leaves = append(*leaves, leaf)

		case f.Message() != nil:
			if wkt.Classify(f.Message()) != wkt.None {
				leaf := Leaf{Path: fp, Field: f, ParentPath: fieldPrefix}
				if !wkt.IsQueryLeaf(f.Message()) {
					leaf.SkipReason = fmt.Sprintf(
						"well-known type %s cannot be parsed by grpc-gateway from a query parameter",
						f.Message().FullName(),
					)
				}
				*leaves = append(*leaves, leaf)
				continue
			}
			if slices.Contains(*visited, f.Message().FullName()) {
				*leaves = append(*leaves, Leaf{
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
			if err := collect(f.Message(), fp, skip, visited, leaves); err != nil {
				return err
			}

		default:
			*leaves = append(*leaves, Leaf{Path: fp, Field: f, ParentPath: fieldPrefix})
		}
	}
	return nil
}

func excluded(fp FieldPath, skip []FieldPath) bool {
	return slices.ContainsFunc(skip, fp.HasPrefix)
}
