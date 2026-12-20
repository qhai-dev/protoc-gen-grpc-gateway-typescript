package model

import (
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/naming"
)

// Access is a chain of property names leading from the request root to a field.
type Access struct {
	// Hops are the TypeScript property names, in order.
	Hops []string
	// Type is the resolved type of the final hop.
	Type *Type
	// Repeated and Map mirror the final field's cardinality.
	Repeated bool
	Map      bool
}

// ResolveAccess walks a proto field path from msg, using the contract's field
// naming for every hop, and returns the resolved chain.
func (b *Builder) ResolveAccess(msg protoreflect.MessageDescriptor, path []string) (*Access, error) {
	if len(path) == 0 {
		return &Access{}, nil
	}
	fds, err := resolveFields(msg, path)
	if err != nil {
		return nil, err
	}
	acc := &Access{}
	for _, fd := range fds {
		acc.Hops = append(acc.Hops, naming.FieldName(b.cfg, fd.JSONName(), string(fd.Name())))
	}
	last := fds[len(fds)-1]
	acc.Type = b.resolveType(last)
	acc.Repeated = last.IsList()
	acc.Map = last.IsMap()
	return acc, nil
}
