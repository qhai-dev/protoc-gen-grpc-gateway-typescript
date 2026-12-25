package generator_test

import (
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

func repeatedMessageField(name string, number int32, typeName string) *descriptorpb.FieldDescriptorProto {
	f := messageField(name, number, typeName)
	f.Label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum()
	return f
}

// TestClassMethodNamesAreScopedPerService checks that two services in one file
// can both expose Get without one becoming Get2.
func TestClassMethodNamesAreScopedPerService(t *testing.T) {
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Res", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{
		{
			Name: proto.String("AService"),
			Method: []*descriptorpb.MethodDescriptorProto{
				methodWithRule("Get", "api.v1.Req", "api.v1.Res", getRule("/v1/a")),
			},
		},
		{
			Name: proto.String("BService"),
			Method: []*descriptorpb.MethodDescriptorProto{
				methodWithRule("Get", "api.v1.Req", "api.v1.Res", getRule("/v1/b")),
			},
		},
	}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/thing.pb.gw.ts"]
	if strings.Contains(client, "Get2") {
		t.Errorf("class methods are scoped per service and must keep their names:\n%s", client)
	}
	if got := strings.Count(client, "Get(request: Req, options?: HttpCallOptions)"); got != 2 {
		t.Errorf("expected Get once in each of two classes, got %d occurrences:\n%s", got, client)
	}
}

// TestSkippedMethodDoesNotReserveName checks that a method skipped for lack of
// a google.api.http annotation does not push a later generated method to Get2.
func TestSkippedMethodDoesNotReserveName(t *testing.T) {
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Res", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{
		{
			Name: proto.String("AService"),
			Method: []*descriptorpb.MethodDescriptorProto{{
				Name:       proto.String("Get"),
				InputType:  proto.String(".api.v1.Req"),
				OutputType: proto.String(".api.v1.Res"),
			}},
		},
		{
			Name: proto.String("BService"),
			Method: []*descriptorpb.MethodDescriptorProto{
				methodWithRule("Get", "api.v1.Req", "api.v1.Res", getRule("/v1/b")),
			},
		},
	}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/thing.pb.gw.ts"]
	if !strings.Contains(client, "// Get not generated: no google.api.http annotation") {
		t.Errorf("skip comment is missing:\n%s", client)
	}
	if !strings.Contains(client, "Get(request: Req, options?: HttpCallOptions)") {
		t.Errorf("the generated Get must keep its name:\n%s", client)
	}
	if strings.Contains(client, "Get2") {
		t.Errorf("a skipped method must not reserve the name:\n%s", client)
	}
}

// TestSkippedQueryFieldIsReported checks that a request leaf the gateway cannot
// parse from the query string is surfaced as a comment instead of disappearing.
func TestSkippedQueryFieldIsReported(t *testing.T) {
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req",
			scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			repeatedMessageField("items", 2, ".api.v1.Item"),
		),
		message("Item", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Res", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/things/{id}")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/thing.pb.gw.ts"]
	want := `// GetThing: query field "items" is not encoded: repeated message type api.v1.Item cannot be parsed by grpc-gateway from a query parameter`
	if !strings.Contains(client, want) {
		t.Errorf("missing skipped query field comment %q:\n%s", want, client)
	}
	if strings.Contains(client, `query.append("items"`) {
		t.Errorf("an unparseable query field must not be emitted:\n%s", client)
	}
}

// TestHttpBodyIsInlined checks that google.api.HttpBody no longer fails as an
// unimportable google/api file; it is rendered inline like a well-known type.
func TestHttpBodyIsInlined(t *testing.T) {
	httpbody := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("google/api/httpbody.proto"),
		Package: proto.String("google.api"),
		Syntax:  proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			message("HttpBody",
				scalarField("content_type", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
				scalarField("data", 2, descriptorpb.FieldDescriptorProto_TYPE_BYTES),
			),
		},
	}
	file := proto3File("api/v1/raw.proto", "api.v1")
	file.Dependency = []string{"google/api/httpbody.proto"}
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("RawService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetRaw", "api.v1.Req", "google.api.HttpBody", getRule("/v1/raw")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/raw.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{httpbody, file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/raw.pb.gw.ts"]
	for _, want := range []string{
		"GetRaw(request: Req, options?: HttpCallOptions): Promise<{ contentType?: string; data?: string; extensions?:",
	} {
		if !strings.Contains(client, want) {
			t.Errorf("HttpBody response was not inlined; missing %q:\n%s", want, client)
		}
	}
	if strings.Contains(client, "httpbody.pb.gw") {
		t.Errorf("HttpBody must not import google/api/httpbody:\n%s", client)
	}
}

// TestImportAliasAvoidsLocalDeclaration checks that an imported file whose base
// name matches a local type gets a suffixed namespace alias.
func TestImportAliasAvoidsLocalDeclaration(t *testing.T) {
	dep := proto3File("common/user.proto", "common.v1")
	dep.MessageType = []*descriptorpb.DescriptorProto{
		message("User", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.Dependency = []string{"common/user.proto"}
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("user", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Req",
			messageField("remote", 1, ".common.v1.User"),
			messageField("local", 2, ".api.v1.user"),
		),
		message("Res", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/things")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"common/user.proto", "api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{dep, file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/thing.pb.gw.ts"]
	for _, want := range []string{
		`import type * as user_2 from "../../common/user.pb.gw.ts";`,
		"remote?: user_2.User;",
		"export type user = {",
	} {
		if !strings.Contains(client, want) {
			t.Errorf("client is missing %q:\n%s", want, client)
		}
	}
}

// TestNestedPathThroughWKTIsRejected checks that a path, body or response_body
// cannot walk into an inlined well-known type. Timestamp is emitted as string,
// so request.at?.seconds would not type-check.
func TestNestedPathThroughWKTIsRejected(t *testing.T) {
	timestamp := proto3File("google/protobuf/timestamp.proto", "google.protobuf")
	timestamp.MessageType = []*descriptorpb.DescriptorProto{
		message("Timestamp",
			scalarField("seconds", 1, descriptorpb.FieldDescriptorProto_TYPE_INT64),
			scalarField("nanos", 2, descriptorpb.FieldDescriptorProto_TYPE_INT32),
		),
	}
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.Dependency = []string{"google/protobuf/timestamp.proto"}
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req", messageField("at", 1, ".google.protobuf.Timestamp")),
		message("Res", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/at/{at.seconds}")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{timestamp, file},
	}

	resp := runRequest(t, req, "")
	got := resp.GetError()
	if !strings.Contains(got, "inlined well-known type") {
		t.Fatalf("expected a WKT traversal error, got %q", got)
	}
	if strings.Count(got, "api.v1.ThingService.GetThing") != 1 {
		t.Errorf("method name must appear once in the error, got %q", got)
	}
}

// TestServiceClassNameCollidesWithHelper checks that a service class name cannot
// reuse a fixed generated helper name.
func TestServiceClassNameCollidesWithHelper(t *testing.T) {
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Res", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("HttpRequest"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/things")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	resp := runRequest(t, req, "")
	if got := resp.GetError(); !strings.Contains(got, "collides with a generated helper") {
		t.Fatalf("expected a helper-name collision error, got %q", got)
	}
}

// TestAdditionalBindingsAreNotValidated checks that additional bindings are
// ignored without parsing or field resolution, since they are never emitted.
func TestAdditionalBindingsAreNotValidated(t *testing.T) {
	rule := getRule("/v1/things/{id}")
	rule.AdditionalBindings = []*annotations.HttpRule{getRule("/v1/other/{missing}")}

	out := generateFromRequest(t, serviceRequest(
		methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", rule),
	), "")
	client := out["api/v1/thing.pb.gw.ts"]
	if !strings.Contains(client, "GetThing(request: Req, options?: HttpCallOptions)") {
		t.Errorf("primary binding was not generated:\n%s", client)
	}
	if strings.Contains(client, "Binding2") {
		t.Errorf("ignored additional binding must not be emitted:\n%s", client)
	}
}

// TestInvalidLiteralPathIsRejected checks that a literal path segment with a
// character outside RFC 3986 pchars (here a backslash) is rejected at parse
// time instead of reaching the generated template literal.
func TestInvalidLiteralPathIsRejected(t *testing.T) {
	resp := runRequest(t, serviceRequest(
		methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule(`/v1/a\b`)),
	), "")
	if got := resp.GetError(); !strings.Contains(got, "invalid character in path segment") {
		t.Fatalf("expected the invalid template to be rejected, got %q", got)
	}
}

// TestImportAliasAvoidsGeneratedHelper checks that an imported file named like
// a generated helper gets a suffixed namespace alias.
func TestImportAliasAvoidsGeneratedHelper(t *testing.T) {
	dep := proto3File("common/HttpRequest.proto", "common.v1")
	dep.MessageType = []*descriptorpb.DescriptorProto{
		message("Payload", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.Dependency = []string{"common/HttpRequest.proto"}
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req", messageField("payload", 1, ".common.v1.Payload")),
		message("Res", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/things")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"common/HttpRequest.proto", "api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{dep, file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/thing.pb.gw.ts"]
	for _, want := range []string{
		`import type * as HttpRequest_2 from "../../common/HttpRequest.pb.gw.ts";`,
		"payload?: HttpRequest_2.Payload;",
		"export type HttpRequest = <T>",
	} {
		if !strings.Contains(client, want) {
			t.Errorf("client is missing %q:\n%s", want, client)
		}
	}
}
