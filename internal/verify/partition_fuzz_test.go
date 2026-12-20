// Package verify holds the formal verification harness for the HTTP binding
// partition property. It is a test-only package: it builds synthetic protos
// and drives the real plugin and model pipeline.
//
// Property (P): for every generated HTTP binding, no request field emitted as a
// query parameter is the same field as, or a descendant/ancestor of, a field
// bound to the URL path or sent as the request body.
//
// Field identity is the resolved TypeScript access chain the client renderer
// emits (model.Access.Hops), so the check is invariant under
// use_proto_names=true and under proto-vs-JSON spelling of the annotation.
package verify_test

import (
	"fmt"
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/model"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/plugin"
)

func scalar(name, jsonName string, number int32, typ descriptorpb.FieldDescriptorProto_Type) *descriptorpb.FieldDescriptorProto {
	return &descriptorpb.FieldDescriptorProto{
		Name:     proto.String(name),
		JsonName: proto.String(jsonName),
		Number:   proto.Int32(number),
		Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
		Type:     typ.Enum(),
	}
}

func messageField(name, jsonName string, number int32, typeName string) *descriptorpb.FieldDescriptorProto {
	f := scalar(name, jsonName, number, descriptorpb.FieldDescriptorProto_TYPE_MESSAGE)
	f.TypeName = proto.String(typeName)
	return f
}

func repeatedScalar(name, jsonName string, number int32, typ descriptorpb.FieldDescriptorProto_Type) *descriptorpb.FieldDescriptorProto {
	f := scalar(name, jsonName, number, typ)
	f.Label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum()
	return f
}

func mapEntry(name string) *descriptorpb.DescriptorProto {
	return &descriptorpb.DescriptorProto{
		Name:    proto.String(name),
		Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
		Field: []*descriptorpb.FieldDescriptorProto{
			scalar("key", "key", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			scalar("value", "value", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING),
		},
	}
}

// partitionFile is a fixed request message rich enough for the fuzzer to aim
// path and body annotations at every shape: top-level and nested messages,
// snake_case proto names with camelCase JSON names, repeated, map, enum and a
// well-known type.
func partitionFile(path, body string) *descriptorpb.FileDescriptorProto {
	req := &descriptorpb.DescriptorProto{
		Name:       proto.String("Req"),
		NestedType: []*descriptorpb.DescriptorProto{mapEntry("LabelsEntry")},
		Field: []*descriptorpb.FieldDescriptorProto{
			scalar("id", "id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			scalar("book_id", "bookId", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			messageField("user", "user", 3, ".verify.v1.User"),
			messageField("book", "book", 4, ".verify.v1.Book"),
			messageField("filter", "filter", 5, ".verify.v1.Filter"),
			repeatedScalar("tags", "tags", 6, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			func() *descriptorpb.FieldDescriptorProto {
				f := messageField("labels", "labels", 7, ".verify.v1.Req.LabelsEntry")
				f.Label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum()
				return f
			}(),
			messageField("created_at", "createdAt", 8, ".google.protobuf.Timestamp"),
			scalar("status", "status", 9, descriptorpb.FieldDescriptorProto_TYPE_ENUM),
		},
	}
	req.Field[8].TypeName = proto.String(".verify.v1.Status")

	user := &descriptorpb.DescriptorProto{
		Name: proto.String("User"),
		Field: []*descriptorpb.FieldDescriptorProto{
			scalar("id", "id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			scalar("display_name", "displayName", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING),
		},
	}
	book := &descriptorpb.DescriptorProto{
		Name: proto.String("Book"),
		Field: []*descriptorpb.FieldDescriptorProto{
			scalar("title", "title", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			messageField("author", "author", 2, ".verify.v1.User"),
			scalar("isbn", "isbn", 3, descriptorpb.FieldDescriptorProto_TYPE_STRING),
		},
	}
	filter := &descriptorpb.DescriptorProto{
		Name: proto.String("Filter"),
		Field: []*descriptorpb.FieldDescriptorProto{
			scalar("status", "status", 1, descriptorpb.FieldDescriptorProto_TYPE_ENUM),
			messageField("user", "user", 2, ".verify.v1.User"),
			scalar("min_price", "minPrice", 3, descriptorpb.FieldDescriptorProto_TYPE_DOUBLE),
		},
	}
	filter.Field[0].TypeName = proto.String(".verify.v1.Status")
	res := &descriptorpb.DescriptorProto{
		Name: proto.String("Res"),
		Field: []*descriptorpb.FieldDescriptorProto{
			messageField("book", "book", 1, ".verify.v1.Book"),
			messageField("user", "user", 2, ".verify.v1.User"),
		},
	}
	status := &descriptorpb.EnumDescriptorProto{
		Name: proto.String("Status"),
		Value: []*descriptorpb.EnumValueDescriptorProto{
			{Name: proto.String("STATUS_UNSPECIFIED"), Number: proto.Int32(0)},
			{Name: proto.String("STATUS_ACTIVE"), Number: proto.Int32(1)},
		},
	}

	method := &descriptorpb.MethodDescriptorProto{
		Name:       proto.String("GetThing"),
		InputType:  proto.String(".verify.v1.Req"),
		OutputType: proto.String(".verify.v1.Res"),
		Options:    &descriptorpb.MethodOptions{},
	}
	rule := &annotations.HttpRule{
		Pattern: &annotations.HttpRule_Get{Get: path},
		Body:    body,
	}
	proto.SetExtension(method.Options, annotations.E_Http, rule)

	service := &descriptorpb.ServiceDescriptorProto{
		Name:   proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{method},
	}

	return &descriptorpb.FileDescriptorProto{
		Name:        proto.String("verify/v1/thing.proto"),
		Package:     proto.String("verify.v1"),
		Syntax:      proto.String("proto3"),
		Dependency:  []string{"google/protobuf/timestamp.proto"},
		MessageType: []*descriptorpb.DescriptorProto{req, user, book, filter, res},
		EnumType:    []*descriptorpb.EnumDescriptorProto{status},
		Service:     []*descriptorpb.ServiceDescriptorProto{service},
	}
}

// runPartitionCheck drives the real protocol entry point (plugin.Handle), then
// runs the same model.Builder.Build call generator.GenerateAll makes and
// inspects the resolved bindings the client renderer consumes. Invalid rules
// are rejected by the real validator and count as a pass: only a resolved
// binding that violates (P) is a finding.
func runPartitionCheck(path, body string, useProtoNames bool) []string {
	parameter := ""
	if useProtoNames {
		parameter = "use_proto_names=true"
	}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"verify/v1/thing.proto"},
		ProtoFile: []*descriptorpb.FileDescriptorProto{
			protodesc.ToFileDescriptorProto(timestamppb.File_google_protobuf_timestamp_proto),
			partitionFile(path, body),
		},
		Parameter: proto.String(parameter),
	}

	cfg := config.Default()
	var violations []string
	plugin.Handle(req, cfg, func(p *protogen.Plugin) error {
		if err := cfg.Validate(); err != nil {
			return err
		}
		resolved, err := model.NewBuilder(cfg).Build(p)
		if err != nil {
			return err
		}
		violations = checkPartition(resolved)
		return nil
	})
	return violations
}

// checkPartition reports every query field that shares a field with, or is a
// descendant/ancestor of, a path variable or a non-root body.
func checkPartition(m *model.Model) []string {
	var out []string
	for _, f := range m.Files {
		for _, svc := range f.Services {
			for _, method := range svc.Methods {
				for bi, b := range method.Bindings {
					for _, q := range b.QueryFields {
						if q.Access == nil || len(q.Access.Hops) == 0 {
							out = append(out, fmt.Sprintf(
								"%s binding %d (%s): query field %q has no resolved access chain",
								method.Name, bi+1, b.HTTPMethod, q.Key))
							continue
						}
						for _, pv := range b.PathVariables {
							if pv.Access == nil {
								continue
							}
							if overlap(pv.Access.Hops, q.Access.Hops) {
								out = append(out, fmt.Sprintf(
									"%s binding %d (%s %s): path variable %q (%s) is also query field %q (%s)",
									method.Name, bi+1, b.HTTPMethod, b.Template.Raw,
									pv.FieldPath.String(), accessString(pv.Access.Hops),
									q.Key, accessString(q.Access.Hops)))
							}
						}
						if b.BodyAccess != nil && overlap(b.BodyAccess.Hops, q.Access.Hops) {
							out = append(out, fmt.Sprintf(
								"%s binding %d (%s %s): body %q (%s) is also query field %q (%s)",
								method.Name, bi+1, b.HTTPMethod, b.Template.Raw,
								b.Body.String(), accessString(b.BodyAccess.Hops),
								q.Key, accessString(q.Access.Hops)))
						}
					}
				}
			}
		}
	}
	return out
}

func accessString(hops []string) string { return strings.Join(hops, ".") }

func prefixOf(a, b []string) bool {
	if len(a) > len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func overlap(a, b []string) bool { return prefixOf(a, b) || prefixOf(b, a) }

// FuzzQueryExcludesPathAndBody generates path templates and body annotations
// and checks (P) on the resolved bindings.
func FuzzQueryExcludesPathAndBody(f *testing.F) {
	seeds := []struct {
		path, body string
		protoNames bool
	}{
		// Clean baselines: proto names, nested, multi-segment, maps, WKT, body.
		{"/v1/things/{id}", "", false},
		{"/v1/things/{book_id}", "", false},
		{"/v1/things/{book_id}", "", true},
		{"/v1/users/{user.id}", "", false},
		{"/v1/{user=users/*}/books", "", false},
		{"/v1/things/{id}", "book", false},
		{"/v1/things/{id}", "book.title", false},
		{"/v1/things/{id}", "*", false},
		{"/v1/things/{id}:activate", "", false},
	}
	for _, s := range seeds {
		f.Add(s.path, s.body, s.protoNames)
	}

	f.Fuzz(func(t *testing.T, path, body string, useProtoNames bool) {
		violations := runPartitionCheck(path, body, useProtoNames)
		if len(violations) > 0 {
			t.Fatalf("path=%q body=%q use_proto_names=%v: %s",
				path, body, useProtoNames, strings.Join(violations, "; "))
		}
	})
}

// TestJSONNameSpellingFindings is the deterministic regression guard for
// google.api.http annotations that use JSON field names in path and body.
// The model canonicalizes both spellings before httprule.QueryLeaves compares
// paths, so the same field is not emitted as a query parameter too.
func TestJSONNameSpellingFindings(t *testing.T) {
	cases := []struct {
		name, path, body string
	}{
		{"top-level path variable", "/v1/things/{bookId}", ""},
		{"nested path variable", "/v1/users/{user.displayName}", ""},
		{"body field", "/v1/things/{id}", "bookId"},
	}
	for _, c := range cases {
		if v := runPartitionCheck(c.path, c.body, false); len(v) > 0 {
			t.Errorf("%s: path=%q body=%q: %s", c.name, c.path, c.body, strings.Join(v, "; "))
		}
	}
}
