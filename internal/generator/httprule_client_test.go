package generator_test

import (
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

// methodWithRule builds one RPC with a google.api.http rule.
func methodWithRule(name, in, out string, rule *annotations.HttpRule) *descriptorpb.MethodDescriptorProto {
	m := &descriptorpb.MethodDescriptorProto{
		Name:       proto.String(name),
		InputType:  proto.String("." + in),
		OutputType: proto.String("." + out),
		Options:    &descriptorpb.MethodOptions{},
	}
	proto.SetExtension(m.Options, annotations.E_Http, rule)
	return m
}

// serviceRequest builds a one-service proto. The messages are named Req and Res
// so every test can focus on the service.
func serviceRequest(methods ...*descriptorpb.MethodDescriptorProto) *pluginpb.CodeGeneratorRequest {
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Res", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name:   proto.String("ThingService"),
		Method: methods,
	}}
	return &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}
}

func getRule(path string) *annotations.HttpRule {
	return &annotations.HttpRule{Pattern: &annotations.HttpRule_Get{Get: path}}
}

// TestAdditionalBindingsAreIgnored checks that one RPC maps to one generated
// method: only the primary google.api.http binding is used.
func TestAdditionalBindingsAreIgnored(t *testing.T) {
	rule := getRule("/v1/things/{id}")
	rule.AdditionalBindings = []*annotations.HttpRule{getRule("/v1/things/by-name/{id}")}

	out := generateFromRequest(t, serviceRequest(methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", rule)), "")
	client := out["api/v1/thing.pb.gw.ts"]

	if !strings.Contains(client, "GetThing(request: Req, options?: HttpCallOptions)") {
		t.Errorf("client is missing the primary method\n%s", client)
	}
	for _, unwanted := range []string{
		"GetThingBinding2",
		"/v1/things/by-name/",
	} {
		if strings.Contains(client, unwanted) {
			t.Errorf("additional binding must not be generated: %q\n%s", unwanted, client)
		}
	}
}

// TestRootTemplate covers "/": it has no segments and must not render as an
// empty URL.
func TestRootTemplate(t *testing.T) {
	out := generateFromRequest(t, serviceRequest(methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/"))), "")
	client := out["api/v1/thing.pb.gw.ts"]
	if !strings.Contains(client, "url: `/`.concat(") {
		t.Errorf("the root template must render as \"/\"\n%s", client)
	}
}

// TestMultiSegmentPathVariable checks that a multi-segment variable is
// interpolated directly without a generated helper.
func TestMultiSegmentPathVariable(t *testing.T) {
	out := generateFromRequest(t, serviceRequest(methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/{id=shippers/*}"))), "")
	client := out["api/v1/thing.pb.gw.ts"]

	if !strings.Contains(client, "url: `/v1/${request.id}`,") {
		t.Errorf("multi-segment path variable must be interpolated directly\n%s", client)
	}
	for _, unwanted := range []string{
		"encodePathSegments",
		"encodeURIComponent",
	} {
		if strings.Contains(client, unwanted) {
			t.Errorf("generated client must not encode path variables: %q\n%s", unwanted, client)
		}
	}
}

// TestPathVariablesAreNotValidatedAtRuntime checks that business validation
// stays outside the generated client: path variables are required by the type
// and interpolated directly.
func TestPathVariablesAreNotValidatedAtRuntime(t *testing.T) {
	out := generateFromRequest(t, serviceRequest(methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/things/{id}"))), "")
	client := out["api/v1/thing.pb.gw.ts"]

	for _, unwanted := range []string{
		"missing required path parameter",
		"throw new Error",
		"encodeURIComponent",
		"encodePathSegments",
	} {
		if strings.Contains(client, unwanted) {
			t.Errorf("generated client must not add path parameter validation or encoding: %q\n%s", unwanted, client)
		}
	}
	if !strings.Contains(client, "url: `/v1/things/${request.id}`,") {
		t.Errorf("path variable must be interpolated directly\n%s", client)
	}
	if !strings.Contains(client, "export type Req = {\n  id: string;\n};") {
		t.Errorf("path variable field must be required in the request type\n%s", client)
	}
}

// TestFixedSubTemplate checks {id=shippers}: the URL segment is fixed, so the
// request value is not sent and not required.
func TestFixedSubTemplate(t *testing.T) {
	out := generateFromRequest(t, serviceRequest(methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/{id=shippers}/things"))), "")
	client := out["api/v1/thing.pb.gw.ts"]

	if !strings.Contains(client, "url: `/v1/shippers/things`,") {
		t.Errorf("a fixed sub-template must be emitted literally\n%s", client)
	}
	if strings.Contains(client, "request.id") {
		t.Errorf("a fixed sub-template must not use the request value\n%s", client)
	}
	if !strings.Contains(client, "export type Req = {\n  id?: string;\n};") {
		t.Errorf("a fixed sub-template must leave the field optional\n%s", client)
	}
}

// TestNestedPathVariableFieldsAreRequired checks that every field along a
// nested path chain is required and interpolated with direct access.
func TestNestedPathVariableFieldsAreRequired(t *testing.T) {
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Item",
			scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			scalarField("name", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING),
		),
		message("Req", messageField("item", 1, ".api.v1.Item")),
		message("Res", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/things/{item.id}")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/thing.pb.gw.ts"]
	for _, want := range []string{
		"export type Item = {\n  id: string;\n  name?: string;\n};",
		"export type Req = {\n  item: Item;\n};",
		"url: `/v1/things/${request.item.id}`",
	} {
		if !strings.Contains(client, want) {
			t.Errorf("client is missing %q\n%s", want, client)
		}
	}
	if strings.Contains(client, "request.item?.id") || strings.Contains(client, "encodeURIComponent") {
		t.Errorf("nested path variable must use direct access without encoding\n%s", client)
	}
}

// TestNestedMultiSegmentPathVariableUsesDirectAccess checks that a required
// multi-segment path chain has no optional chaining or encoding helper.
func TestNestedMultiSegmentPathVariableUsesDirectAccess(t *testing.T) {
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Item", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Req", messageField("item", 1, ".api.v1.Item")),
		message("Res", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/{item.name=shippers/*}")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/thing.pb.gw.ts"]
	if !strings.Contains(client, "url: `/v1/${request.item.name}`,") {
		t.Errorf("nested multi-segment path variable must use direct access\n%s", client)
	}
	if strings.Contains(client, "encodePathSegments") || strings.Contains(client, "encodeURIComponent") {
		t.Errorf("generated client must not encode path variables\n%s", client)
	}
}

// TestVerbSuffix checks that ":activate" stays outside the variable and is not
// URL-encoded.
func TestVerbSuffix(t *testing.T) {
	out := generateFromRequest(t, serviceRequest(methodWithRule("ActivateThing", "api.v1.Req", "api.v1.Res", getRule("/v1/things/{id}:activate"))), "")
	client := out["api/v1/thing.pb.gw.ts"]
	if !strings.Contains(client, ":activate`") {
		t.Errorf("the verb must be appended to the path\n%s", client)
	}
}

// TestNoGeneratedMethodsEmitsNoTransportTypes keeps a comment-only client from
// declaring a transport it never uses.
func TestNoGeneratedMethodsEmitsNoTransportTypes(t *testing.T) {
	out := generateFromRequest(t, serviceRequest(&descriptorpb.MethodDescriptorProto{
		Name:       proto.String("Ping"),
		InputType:  proto.String(".api.v1.Req"),
		OutputType: proto.String(".api.v1.Res"),
	}), "")

	client := out["api/v1/thing.pb.gw.ts"]
	if !strings.Contains(client, "// Ping not generated: no google.api.http annotation") {
		t.Errorf("the skip reason must stay visible\n%s", client)
	}
	if strings.Contains(client, "export type HttpRequest") {
		t.Errorf("a client with no methods must not declare the transport\n%s", client)
	}
}

// TestUnusedRequestIsReferenced keeps a request-less route compiling under
// noUnusedParameters without renaming the public parameter.
func TestUnusedRequestIsReferenced(t *testing.T) {
	file := proto3File("api/v1/health.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{message("Empty"), message("Res")}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("HealthService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetHealth", "api.v1.Empty", "api.v1.Res", getRule("/health")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/health.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/health.pb.gw.ts"]
	if !strings.Contains(client, "void request;") {
		t.Errorf("an unused request parameter must be referenced\n%s", client)
	}
}

// TestReservedNameCollisionFails turns the sharp edge of one file per proto into
// a generation error: a message named like a fixed transport helper would be a
// duplicate declaration in the same file.
func TestReservedNameCollisionFails(t *testing.T) {
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("HttpRequest", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Res", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "api.v1.HttpRequest", "api.v1.Res", getRule("/v1/things/{id}")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	resp := runRequest(t, req, "")
	if got := resp.GetError(); !strings.Contains(got, "HttpRequest") {
		t.Fatalf("expected a reserved-name error, got %q", got)
	}
}

// TestMultiSegmentVariableDoesNotRepeatPatternPrefix covers the AIP-127
// resource name form: request.name carries the whole name ("shippers/123"), so
// the literal "shippers" in the pattern is not emitted a second time.
func TestMultiSegmentVariableDoesNotRepeatPatternPrefix(t *testing.T) {
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Res", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/{name=shippers/*}")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/thing.pb.gw.ts"]
	if !strings.Contains(client, "url: `/v1/${request.name}`,") {
		t.Errorf("a multi-segment variable must interpolate the whole value\n%s", client)
	}
	if strings.Contains(client, "/shippers/") {
		t.Errorf("the pattern prefix must not be emitted separately\n%s", client)
	}
}

// TestFixedMultiSegmentSubTemplate checks that a fixed multi-segment pattern
// such as {name=shippers/things} renders as one literal path.
func TestFixedMultiSegmentSubTemplate(t *testing.T) {
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Res", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/{name=shippers/things}")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/thing.pb.gw.ts"]
	if !strings.Contains(client, "url: `/v1/shippers/things`,") {
		t.Errorf("a fixed multi-segment pattern must be emitted literally\n%s", client)
	}
	if strings.Contains(client, "request.name") {
		t.Errorf("a fixed pattern must not use the request value\n%s", client)
	}
	if !strings.Contains(client, "export type Req = {\n  name?: string;\n};") {
		t.Errorf("a fixed pattern must leave the field optional\n%s", client)
	}
}

// TestLiteralColonAndVerb checks verb tokenization: a colon inside a literal
// segment stays part of the literal, and only the trailing ":publish" is the
// verb.
func TestLiteralColonAndVerb(t *testing.T) {
	out := generateFromRequest(t, serviceRequest(
		methodWithRule("PublishBook", "api.v1.Req", "api.v1.Res", getRule("/v1/a:b/books/{id}:publish")),
	), "")
	client := out["api/v1/thing.pb.gw.ts"]
	if !strings.Contains(client, "url: `/v1/a:b/books/${request.id}:publish`,") {
		t.Errorf("literal colon and verb were not split at the last colon\n%s", client)
	}
}

// TestVerbWithColonsAfterVariable checks that everything after the colon that
// follows a variable is the verb, including further colons.
func TestVerbWithColonsAfterVariable(t *testing.T) {
	out := generateFromRequest(t, serviceRequest(
		methodWithRule("BatchGetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/{id}:batch:get")),
	), "")
	client := out["api/v1/thing.pb.gw.ts"]
	if !strings.Contains(client, "url: `/v1/${request.id}:batch:get`,") {
		t.Errorf("a verb after a variable must keep its colons\n%s", client)
	}
}

// TestUnboundWildcardIsRejected checks that a top-level "*" or "**" fails
// generation: the gateway would route it, but no request field can supply the
// matched value.
func TestUnboundWildcardIsRejected(t *testing.T) {
	for _, path := range []string{"/v1/*", "/v1/*/**"} {
		resp := runRequest(t, serviceRequest(
			methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule(path)),
		), "")
		if got := resp.GetError(); !strings.Contains(got, "unbound wildcard") {
			t.Errorf("path %q: expected an unbound wildcard error, got %q", path, got)
		}
	}
}

// TestMalformedTemplateIsRejected checks that templates the gateway rejects
// fail generation instead of producing a client with a broken URL.
func TestMalformedTemplateIsRejected(t *testing.T) {
	for _, path := range []string{
		"/v1/{a=shippers/{b}}",
		"/v1/{1abc}",
		"/v1/{id}:",
	} {
		resp := runRequest(t, serviceRequest(
			methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule(path)),
		), "")
		if resp.GetError() == "" {
			t.Errorf("path %q: expected a generation error", path)
		}
	}
}
