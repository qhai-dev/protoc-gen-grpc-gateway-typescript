package generator_test

import (
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

func bodyRule(body string) *annotations.HttpRule {
	rule := postRule("/v1/at")
	rule.Body = body
	return rule
}

func repeatedScalarField(name string, number int32, typ descriptorpb.FieldDescriptorProto_Type) *descriptorpb.FieldDescriptorProto {
	f := scalarField(name, number, typ)
	f.Label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum()
	return f
}

// addStringMapField adds a map<string, string> field with its synthetic entry
// descriptor nested inside msg.
func addStringMapField(msg *descriptorpb.DescriptorProto, name string, number int32) {
	entryName := strings.ToUpper(name[:1]) + name[1:] + "Entry"
	entry := &descriptorpb.DescriptorProto{
		Name:    proto.String(entryName),
		Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
		Field: []*descriptorpb.FieldDescriptorProto{
			scalarField("key", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			scalarField("value", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING),
		},
	}
	msg.NestedType = append(msg.NestedType, entry)
	f := scalarField(name, number, descriptorpb.FieldDescriptorProto_TYPE_MESSAGE)
	f.Label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum()
	f.TypeName = proto.String(".api.v1." + msg.GetName() + "." + entryName)
	msg.Field = append(msg.Field, f)
}

func wktDescriptor(path, pkg, name string, fields ...*descriptorpb.FieldDescriptorProto) *descriptorpb.FileDescriptorProto {
	f := proto3File(path, pkg)
	f.MessageType = []*descriptorpb.DescriptorProto{message(name, fields...)}
	return f
}

func timestampDescriptor() *descriptorpb.FileDescriptorProto {
	return wktDescriptor("google/protobuf/timestamp.proto", "google.protobuf", "Timestamp",
		scalarField("seconds", 1, descriptorpb.FieldDescriptorProto_TYPE_INT64),
		scalarField("nanos", 2, descriptorpb.FieldDescriptorProto_TYPE_INT32),
	)
}

func structDescriptor() *descriptorpb.FileDescriptorProto {
	f := proto3File("google/protobuf/struct.proto", "google.protobuf")
	f.MessageType = []*descriptorpb.DescriptorProto{
		message("Struct"),
		message("Value"),
		message("ListValue"),
	}
	f.EnumType = []*descriptorpb.EnumDescriptorProto{enumDecl("NullValue", "NULL_VALUE")}
	return f
}

// TestSharedModuleReferencesKeepServiceFileTypes checks that a no-service proto
// is a shared type module: its declarations stay and the types they reference in
// service files are retained too.
func TestSharedModuleReferencesKeepServiceFileTypes(t *testing.T) {
	service := proto3File("api/v1/service.proto", "api.v1")
	service.MessageType = []*descriptorpb.DescriptorProto{
		message("Req", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Res", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Target", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	service.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/things/{id}")),
		},
	}}

	types := proto3File("api/v1/types.proto", "api.v1")
	types.Dependency = []string{"api/v1/service.proto"}
	types.MessageType = []*descriptorpb.DescriptorProto{
		message("Wrapper", messageField("target", 1, ".api.v1.Target")),
	}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/service.proto", "api/v1/types.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{service, types},
	}

	out := generateFromRequest(t, req, "")
	serviceOut := out["api/v1/service.pb.gw.ts"]
	if !strings.Contains(serviceOut, "export type Target = {") {
		t.Errorf("type referenced from a shared module must be retained in its service file\n%s", serviceOut)
	}
	typesOut := out["api/v1/types.pb.gw.ts"]
	for _, want := range []string{
		`import type * as service from "./service.pb.gw";`,
		"target?: service.Target;",
	} {
		if !strings.Contains(typesOut, want) {
			t.Errorf("shared module output is missing %q\n%s", want, typesOut)
		}
	}
}

// TestWKTRequestRootRulesAreValidated checks that field-level bindings on an
// inlined well-known request type are rejected instead of rendering invalid TS.
func TestWKTRequestRootRulesAreValidated(t *testing.T) {
	timestamp := timestampDescriptor()
	file := proto3File("api/v1/at.proto", "api.v1")
	file.Dependency = []string{"google/protobuf/timestamp.proto"}
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Res", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}

	cases := []struct {
		name string
		rule *annotations.HttpRule
		want string
	}{
		{"path variable", getRule("/v1/at/{seconds}"), "cannot be bound by path variables"},
		{"query leaves", getRule("/v1/at"), "cannot be generated as query parameters"},
		{"body field", bodyRule("seconds"), "cannot bind a body field"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file.Service = []*descriptorpb.ServiceDescriptorProto{{
				Name: proto.String("AtService"),
				Method: []*descriptorpb.MethodDescriptorProto{
					methodWithRule("GetAt", "google.protobuf.Timestamp", "api.v1.Res", tc.rule),
				},
			}}
			req := &pluginpb.CodeGeneratorRequest{
				FileToGenerate: []string{"api/v1/at.proto"},
				ProtoFile:      []*descriptorpb.FileDescriptorProto{timestamp, file},
			}
			resp := runRequest(t, req, "", nil)
			if !strings.Contains(resp.GetError(), tc.want) {
				t.Fatalf("error %q does not contain %q", resp.GetError(), tc.want)
			}
		})
	}

	t.Run("body all", func(t *testing.T) {
		rule := postRule("/v1/at")
		rule.Body = "*"
		file.Service = []*descriptorpb.ServiceDescriptorProto{{
			Name: proto.String("AtService"),
			Method: []*descriptorpb.MethodDescriptorProto{
				methodWithRule("GetAt", "google.protobuf.Timestamp", "api.v1.Res", rule),
			},
		}}
		req := &pluginpb.CodeGeneratorRequest{
			FileToGenerate: []string{"api/v1/at.proto"},
			ProtoFile:      []*descriptorpb.FileDescriptorProto{timestamp, file},
		}
		out := generateFromRequest(t, req, "")
		client := out["api/v1/at.pb.gw.ts"]
		if !strings.Contains(client, "GetAt(request: string, options?: HttpCallOptions): Promise<Res>") {
			t.Errorf("body \"*\" on a WKT request must render the inlined type\n%s", client)
		}
	})
}

// TestUnsupportedWKTQueryFieldsAreSkipped checks that query fields the gateway
// cannot parse are surfaced as comments, while parseable WKTs are emitted.
func TestUnsupportedWKTQueryFieldsAreSkipped(t *testing.T) {
	anyProto := wktDescriptor("google/protobuf/any.proto", "google.protobuf", "Any")
	emptyProto := wktDescriptor("google/protobuf/empty.proto", "google.protobuf", "Empty")
	httpBody := wktDescriptor("google/api/httpbody.proto", "google.api", "HttpBody")
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.Dependency = []string{
		"google/protobuf/any.proto",
		"google/protobuf/struct.proto",
		"google/protobuf/empty.proto",
		"google/protobuf/timestamp.proto",
		"google/api/httpbody.proto",
	}
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req",
			messageField("a_any", 1, ".google.protobuf.Any"),
			messageField("list", 2, ".google.protobuf.ListValue"),
			messageField("empty", 3, ".google.protobuf.Empty"),
			messageField("body", 4, ".google.api.HttpBody"),
			messageField("config", 5, ".google.protobuf.Struct"),
			messageField("at", 6, ".google.protobuf.Timestamp"),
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
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile: []*descriptorpb.FileDescriptorProto{
			anyProto, structDescriptor(), emptyProto, timestampDescriptor(), httpBody, file,
		},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/thing.pb.gw.ts"]
	for _, want := range []string{
		`// GetThing: query field "a_any" is not encoded: well-known type google.protobuf.Any cannot be parsed by grpc-gateway from a query parameter`,
		`// GetThing: query field "list" is not encoded: well-known type google.protobuf.ListValue cannot be parsed by grpc-gateway from a query parameter`,
		`// GetThing: query field "empty" is not encoded: well-known type google.protobuf.Empty cannot be parsed by grpc-gateway from a query parameter`,
		`// GetThing: query field "body" is not encoded: well-known type google.api.HttpBody cannot be parsed by grpc-gateway from a query parameter`,
		`query.append("config", JSON.stringify(request.config));`,
		`query.append("at", String(request.at));`,
	} {
		if !strings.Contains(client, want) {
			t.Errorf("client is missing %q\n%s", want, client)
		}
	}
	for _, unwanted := range []string{
		`query.append("a_any"`,
		`query.append("list"`,
		`query.append("empty"`,
		`query.append("body"`,
	} {
		if strings.Contains(client, unwanted) {
			t.Errorf("unsupported WKT query field must not be emitted: %q\n%s", unwanted, client)
		}
	}
}

// TestRecursiveQueryFieldIsReported checks that a recursive message field is
// surfaced as a skipped query field instead of silently disappearing.
func TestRecursiveQueryFieldIsReported(t *testing.T) {
	file := proto3File("api/v1/node.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Node",
			scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			messageField("child", 2, ".api.v1.Node"),
		),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("NodeService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetNode", "api.v1.Node", "api.v1.Node", getRule("/v1/nodes")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/node.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/node.pb.gw.ts"]
	want := `// GetNode: query field "child" is not encoded: recursive message type api.v1.Node cannot be expanded into query parameters`
	if !strings.Contains(client, want) {
		t.Errorf("missing recursive query field comment %q\n%s", want, client)
	}
	if !strings.Contains(client, `query.append("name", String(request.name));`) {
		t.Errorf("non-recursive query field must still be emitted\n%s", client)
	}
	if strings.Contains(client, `query.append("child"`) {
		t.Errorf("recursive query field must not be emitted\n%s", client)
	}
}

// TestStrictHTTPChecksAnnotationBeforeSkipModes keeps strict_http from being
// bypassed by streaming=skip or the client-streaming skip.
func TestStrictHTTPChecksAnnotationBeforeSkipModes(t *testing.T) {
	noRule := &descriptorpb.MethodDescriptorProto{
		Name:       proto.String("Ping"),
		InputType:  proto.String(".api.v1.Req"),
		OutputType: proto.String(".api.v1.Res"),
	}
	clientStream := &descriptorpb.MethodDescriptorProto{
		Name:            proto.String("Upload"),
		InputType:       proto.String(".api.v1.Req"),
		OutputType:      proto.String(".api.v1.Res"),
		ClientStreaming: proto.Bool(true),
	}
	serverStream := &descriptorpb.MethodDescriptorProto{
		Name:            proto.String("Watch"),
		InputType:       proto.String(".api.v1.Req"),
		OutputType:      proto.String(".api.v1.Res"),
		ServerStreaming: proto.Bool(true),
	}
	for _, method := range []*descriptorpb.MethodDescriptorProto{noRule, clientStream, serverStream} {
		t.Run(method.GetName(), func(t *testing.T) {
			resp := runRequest(t, serviceRequest(method), "streaming=skip,strict_http=true", nil)
			if !strings.Contains(resp.GetError(), "missing google.api.http annotation") {
				t.Fatalf("expected a strict_http error, got %q", resp.GetError())
			}
		})
	}

	annotated := methodWithRule("Watch", "api.v1.Req", "api.v1.Res", getRule("/v1/watch/{id}"))
	annotated.ServerStreaming = proto.Bool(true)
	out := generateFromRequest(t, serviceRequest(annotated), "streaming=skip,strict_http=true")
	client := out["api/v1/thing.pb.gw.ts"]
	if !strings.Contains(client, "// Watch not generated: streaming RPC skipped (streaming=skip)") {
		t.Errorf("annotated streaming method must be skipped under streaming=skip\n%s", client)
	}
}

// TestPathVariableTypesAreValidated rejects path variables the client cannot
// encode as one path segment and allows the WKTs that can.
func TestPathVariableTypesAreValidated(t *testing.T) {
	reqMsg := message("Req",
		scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
		repeatedScalarField("tags", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING),
		messageField("item", 3, ".api.v1.Item"),
		messageField("config", 4, ".google.protobuf.Struct"),
		messageField("a_any", 5, ".google.protobuf.Any"),
		messageField("at", 6, ".google.protobuf.Timestamp"),
		enumField("null_value", 8, ".google.protobuf.NullValue"),
	)
	addStringMapField(reqMsg, "labels", 7)

	buildRequest := func(rule *annotations.HttpRule) *pluginpb.CodeGeneratorRequest {
		file := proto3File("api/v1/thing.proto", "api.v1")
		file.Dependency = []string{
			"google/protobuf/struct.proto",
			"google/protobuf/any.proto",
			"google/protobuf/timestamp.proto",
		}
		file.MessageType = []*descriptorpb.DescriptorProto{
			reqMsg,
			message("Item", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
			message("Res", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		}
		file.Service = []*descriptorpb.ServiceDescriptorProto{{
			Name: proto.String("ThingService"),
			Method: []*descriptorpb.MethodDescriptorProto{
				methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", rule),
			},
		}}
		return &pluginpb.CodeGeneratorRequest{
			FileToGenerate: []string{"api/v1/thing.proto"},
			ProtoFile: []*descriptorpb.FileDescriptorProto{
				structDescriptor(),
				wktDescriptor("google/protobuf/any.proto", "google.protobuf", "Any"),
				timestampDescriptor(),
				file,
			},
		}
	}

	cases := []struct {
		name string
		path string
		want string
	}{
		{"repeated scalar", "/v1/things/{tags}", "repeated or map"},
		{"map", "/v1/things/{labels}", "repeated or map"},
		{"message", "/v1/things/{item}", "message type api.v1.Item"},
		{"struct", "/v1/things/{config}", "well-known type kind"},
		{"any", "/v1/things/{a_any}", "google.protobuf.Any"},
		{"null value", "/v1/things/{null_value}", "google.protobuf.NullValue"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := runRequest(t, buildRequest(getRule(tc.path)), "", nil)
			if !strings.Contains(resp.GetError(), tc.want) {
				t.Fatalf("error %q does not contain %q", resp.GetError(), tc.want)
			}
		})
	}

	t.Run("timestamp allowed", func(t *testing.T) {
		out := generateFromRequest(t, buildRequest(getRule("/v1/things/{at}")), "")
		client := out["api/v1/thing.pb.gw.ts"]
		if !strings.Contains(client, "url: `/v1/things/${encodeURIComponent(String(request.at))}`") {
			t.Errorf("timestamp path variable was not encoded\n%s", client)
		}
	})
}

// TestTypeScriptDeclarationCollisionsAreRejected covers reserved words, type
// keywords, global type/value shadowing and contextual names that stay valid.
func TestTypeScriptDeclarationCollisionsAreRejected(t *testing.T) {
	t.Run("keyword", func(t *testing.T) {
		file := proto3File("api/v1/thing.proto", "api.v1")
		file.MessageType = []*descriptorpb.DescriptorProto{message("class")}
		req := &pluginpb.CodeGeneratorRequest{
			FileToGenerate: []string{"api/v1/thing.proto"},
			ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
		}
		resp := runRequest(t, req, "", nil)
		if !strings.Contains(resp.GetError(), `declaration "class" is a TypeScript reserved word`) {
			t.Fatalf("expected a reserved-word error, got %q", resp.GetError())
		}
	})

	t.Run("type keyword", func(t *testing.T) {
		file := proto3File("api/v1/thing.proto", "api.v1")
		file.MessageType = []*descriptorpb.DescriptorProto{message("string")}
		req := &pluginpb.CodeGeneratorRequest{
			FileToGenerate: []string{"api/v1/thing.proto"},
			ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
		}
		resp := runRequest(t, req, "", nil)
		if !strings.Contains(resp.GetError(), `declaration "string" is a TypeScript type keyword`) {
			t.Fatalf("expected a type-keyword error, got %q", resp.GetError())
		}
	})

	t.Run("Record shadow", func(t *testing.T) {
		file := proto3File("api/v1/thing.proto", "api.v1")
		file.MessageType = []*descriptorpb.DescriptorProto{message("Record")}
		req := &pluginpb.CodeGeneratorRequest{
			FileToGenerate: []string{"api/v1/thing.proto"},
			ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
		}
		resp := runRequest(t, req, "", nil)
		if !strings.Contains(resp.GetError(), `declaration "Record" shadows TypeScript type "Record"`) {
			t.Fatalf("expected a Record shadow error, got %q", resp.GetError())
		}
	})

	t.Run("Promise shadow only with client", func(t *testing.T) {
		file := proto3File("api/v1/thing.proto", "api.v1")
		file.MessageType = []*descriptorpb.DescriptorProto{
			message("Promise", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
			message("Res", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		}
		file.Service = []*descriptorpb.ServiceDescriptorProto{{
			Name: proto.String("ThingService"),
			Method: []*descriptorpb.MethodDescriptorProto{
				methodWithRule("GetThing", "api.v1.Promise", "api.v1.Res", getRule("/v1/things")),
			},
		}}
		req := &pluginpb.CodeGeneratorRequest{
			FileToGenerate: []string{"api/v1/thing.proto"},
			ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
		}
		resp := runRequest(t, req, "", nil)
		if !strings.Contains(resp.GetError(), `declaration "Promise" shadows TypeScript type "Promise"`) {
			t.Fatalf("expected a Promise shadow error, got %q", resp.GetError())
		}

		noService := proto3File("api/v1/plain.proto", "api.v1")
		noService.MessageType = []*descriptorpb.DescriptorProto{
			message("Promise", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		}
		plainReq := &pluginpb.CodeGeneratorRequest{
			FileToGenerate: []string{"api/v1/plain.proto"},
			ProtoFile:      []*descriptorpb.FileDescriptorProto{noService},
		}
		if plain := runRequest(t, plainReq, "", nil); plain.GetError() != "" {
			t.Errorf("a file with no client does not use Promise and must allow the name: %q", plain.GetError())
		}
	})

	t.Run("value global shadow", func(t *testing.T) {
		file := proto3File("api/v1/thing.proto", "api.v1")
		file.MessageType = []*descriptorpb.DescriptorProto{
			message("Req", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
			message("Res", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		}
		file.Service = []*descriptorpb.ServiceDescriptorProto{{
			Name: proto.String("String"),
			Method: []*descriptorpb.MethodDescriptorProto{
				methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/things/{id}")),
			},
		}}
		req := &pluginpb.CodeGeneratorRequest{
			FileToGenerate: []string{"api/v1/thing.proto"},
			ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
		}
		resp := runRequest(t, req, "", nil)
		if !strings.Contains(resp.GetError(), `declaration "String" shadows TypeScript global "String"`) {
			t.Fatalf("expected a String shadow error, got %q", resp.GetError())
		}
	})

	t.Run("contextual keyword allowed", func(t *testing.T) {
		file := proto3File("api/v1/thing.proto", "api.v1")
		file.MessageType = []*descriptorpb.DescriptorProto{
			message("Req", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
			message("Res", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		}
		file.Service = []*descriptorpb.ServiceDescriptorProto{{
			Name: proto.String("ThingService"),
			Method: []*descriptorpb.MethodDescriptorProto{
				methodWithRule("get", "api.v1.Req", "api.v1.Res", getRule("/v1/things")),
			},
		}}
		req := &pluginpb.CodeGeneratorRequest{
			FileToGenerate: []string{"api/v1/thing.proto"},
			ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
		}
		out := generateFromRequest(t, req, "")
		client := out["api/v1/thing.pb.gw.ts"]
		if !strings.Contains(client, "async get(request: Req, options?: HttpCallOptions)") {
			t.Errorf("contextual keyword get must remain a valid method name\n%s", client)
		}
	})
}

// TestUngeneratedImportIsRejectedUnlessMapped checks that a cross-file
// reference needs either a generated target or an explicit M mapping.
func TestUngeneratedImportIsRejectedUnlessMapped(t *testing.T) {
	dep := proto3File("common/user.proto", "common.v1")
	dep.MessageType = []*descriptorpb.DescriptorProto{
		message("User", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.Dependency = []string{"common/user.proto"}
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req", messageField("user", 1, ".common.v1.User")),
		message("Res", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/things")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{dep, file},
	}

	resp := runRequest(t, req, "", nil)
	for _, want := range []string{"not generated by this request", "Mcommon/user.proto=<module>"} {
		if !strings.Contains(resp.GetError(), want) {
			t.Fatalf("error %q does not contain %q", resp.GetError(), want)
		}
	}

	out := generateFromRequest(t, req, "Mcommon/user.proto=@acme/common")
	client := out["api/v1/thing.pb.gw.ts"]
	for _, want := range []string{
		`import type * as user from "@acme/common";`,
		"user?: user.User;",
	} {
		if !strings.Contains(client, want) {
			t.Errorf("mapped import output is missing %q\n%s", want, client)
		}
	}
}

// TestImportAliasAvoidsUsedTypeScriptGlobal checks that an imported file named
// Record cannot shadow the Record type used by an empty message.
func TestImportAliasAvoidsUsedTypeScriptGlobal(t *testing.T) {
	dep := proto3File("common/Record.proto", "common.v1")
	dep.MessageType = []*descriptorpb.DescriptorProto{
		message("Payload", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.Dependency = []string{"common/Record.proto"}
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req", messageField("payload", 1, ".common.v1.Payload")),
		message("EmptyRes"),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "api.v1.Req", "api.v1.EmptyRes", getRule("/v1/things")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"common/Record.proto", "api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{dep, file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/thing.pb.gw.ts"]
	for _, want := range []string{
		`import type * as Record_2 from "../../common/Record.pb.gw";`,
		"payload?: Record_2.Payload;",
		"export type EmptyRes = Record<string, never>;",
	} {
		if !strings.Contains(client, want) {
			t.Errorf("client is missing %q\n%s", want, client)
		}
	}
}
