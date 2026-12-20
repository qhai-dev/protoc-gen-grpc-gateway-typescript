package generator_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

func enumField(name string, number int32, typeName string) *descriptorpb.FieldDescriptorProto {
	f := scalarField(name, number, descriptorpb.FieldDescriptorProto_TYPE_ENUM)
	f.TypeName = proto.String(typeName)
	return f
}

func enumDecl(name string, values ...string) *descriptorpb.EnumDescriptorProto {
	e := &descriptorpb.EnumDescriptorProto{Name: proto.String(name)}
	for i, v := range values {
		e.Value = append(e.Value, &descriptorpb.EnumValueDescriptorProto{
			Name:   proto.String(v),
			Number: proto.Int32(int32(i)),
		})
	}
	return e
}

// pruningRequest declares one HTTP method plus an unannotated RPC, a streaming
// RPC, unused top-level and nested declarations, and types reachable only through
// the HTTP method's request/response graph.
func pruningRequest(t *testing.T) *pluginpb.CodeGeneratorRequest {
	t.Helper()

	file := proto3File("api/v1/thing.proto", "api.v1")
	file.EnumType = []*descriptorpb.EnumDescriptorProto{
		enumDecl("SharedEnum", "SHARED_ENUM_UNSPECIFIED", "SHARED_ENUM_ACTIVE"),
		enumDecl("UnusedEnum", "UNUSED_ENUM_UNSPECIFIED"),
	}
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req",
			scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			messageField("shared", 2, ".api.v1.Shared"),
			messageField("nested", 3, ".api.v1.Holder.UsedNested"),
		),
		message("Res",
			scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			enumField("kind", 2, ".api.v1.SharedEnum"),
		),
		message("Shared", scalarField("value", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Unused", scalarField("x", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("PingReq", scalarField("x", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("PingRes", scalarField("x", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("WatchReq", scalarField("x", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("WatchRes", scalarField("x", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		{
			Name: proto.String("Holder"),
			NestedType: []*descriptorpb.DescriptorProto{
				message("UsedNested", enumField("kind", 1, ".api.v1.Holder.InnerEnum")),
				message("DeadNested", scalarField("x", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
			},
			EnumType: []*descriptorpb.EnumDescriptorProto{
				enumDecl("InnerEnum", "INNER_ENUM_UNSPECIFIED", "INNER_ENUM_SET"),
			},
		},
	}

	watch := methodWithRule("Watch", "api.v1.WatchReq", "api.v1.WatchRes", getRule("/v1/watch"))
	watch.ServerStreaming = proto.Bool(true)
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "api.v1.Req", "api.v1.Res", getRule("/v1/things/{id}")),
			{
				Name:       proto.String("Ping"),
				InputType:  proto.String(".api.v1.PingReq"),
				OutputType: proto.String(".api.v1.PingRes"),
			},
			watch,
		},
	}}

	return &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}
}

// TestUnusedDeclarationsAndSkippedRPCsArePruned keeps only types reachable from
// generated HTTP methods, including nested types whose parent is not retained.
func TestUnusedDeclarationsAndSkippedRPCsArePruned(t *testing.T) {
	out := generateFromRequest(t, pruningRequest(t), "streaming=skip")
	client := out["api/v1/thing.pb.gw.ts"]

	for _, want := range []string{
		"export type Req = {",
		"export type Res = {",
		"export type Shared = {",
		"export type SharedEnum =",
		"export namespace Holder {",
		"  export type UsedNested = {",
		"  export type InnerEnum =",
		"shared?: Shared;",
		"nested?: Holder.UsedNested;",
		"kind?: Holder.InnerEnum;",
		"kind?: SharedEnum;",
		"// Ping not generated: no google.api.http annotation",
		"// Watch not generated: streaming RPC skipped (streaming=skip)",
	} {
		if !strings.Contains(client, want) {
			t.Errorf("output is missing %q\n%s", want, client)
		}
	}
	for _, unwanted := range []string{
		"export type Unused =",
		"export type UnusedEnum =",
		"export type PingReq =",
		"export type PingRes =",
		"export type WatchReq =",
		"export type WatchRes =",
		"export type Holder =",
		"export type Holder_DeadNested =",
		"export type Holder_UsedNested =",
		"export type Holder_InnerEnum =",
	} {
		if strings.Contains(client, unwanted) {
			t.Errorf("unused declaration must be pruned: %q\n%s", unwanted, client)
		}
	}
}

// TestResponseBodyRetainsOnlyTheUnwrappedType drops the response wrapper and its
// unrelated fields when response_body selects a single field.
func TestResponseBodyRetainsOnlyTheUnwrappedType(t *testing.T) {
	rule := getRule("/v1/payload/{id}")
	rule.ResponseBody = "payload"

	file := proto3File("api/v1/payload.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Req", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Res",
			messageField("payload", 1, ".api.v1.Payload"),
			messageField("other", 2, ".api.v1.Other"),
		),
		message("Payload", scalarField("text", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Other", scalarField("text", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Unused", scalarField("text", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("PayloadService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetPayload", "api.v1.Req", "api.v1.Res", rule),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/payload.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/payload.pb.gw.ts"]
	for _, want := range []string{
		"export type Req = {",
		"export type Payload = {",
		"GetPayload(request: Req, options?: HttpCallOptions): Promise<Payload> {",
	} {
		if !strings.Contains(client, want) {
			t.Errorf("output is missing %q\n%s", want, client)
		}
	}
	for _, unwanted := range []string{
		"export type Res =",
		"export type Other =",
		"export type Unused =",
	} {
		if strings.Contains(client, unwanted) {
			t.Errorf("unwrapped or unused declaration must be pruned: %q\n%s", unwanted, client)
		}
	}
}

// TestReachabilityCrossesGeneratedFiles keeps a type in a generated proto that
// an HTTP method in another proto references, while pruning its unused sibling.
func TestReachabilityCrossesGeneratedFiles(t *testing.T) {
	a := proto3File("common/v1/common.proto", "common.v1")
	a.MessageType = []*descriptorpb.DescriptorProto{
		message("Used", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Unused", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("AOwn", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	a.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("AService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetA", "common.v1.AOwn", "common.v1.AOwn", getRule("/v1/a")),
		},
	}}

	b := proto3File("api/v1/b.proto", "api.v1")
	b.Dependency = []string{"common/v1/common.proto"}
	b.MessageType = []*descriptorpb.DescriptorProto{
		message("B", messageField("used", 1, ".common.v1.Used")),
		message("BUnused", messageField("unused", 1, ".common.v1.Unused")),
	}
	b.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("BService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetB", "api.v1.B", "api.v1.B", getRule("/v1/b")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"common/v1/common.proto", "api/v1/b.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{a, b},
	}

	out := generateFromRequest(t, req, "import_extension=.js")
	common := out["common/v1/common.pb.gw.ts"]
	if !strings.Contains(common, "export type Used = {") {
		t.Errorf("referenced sibling type must stay in the imported file\n%s", common)
	}
	if strings.Contains(common, "export type Unused =") {
		t.Errorf("unreferenced sibling type must be pruned\n%s", common)
	}
	if !strings.Contains(common, "export type AOwn = {") {
		t.Errorf("the file's own HTTP method type must stay\n%s", common)
	}

	client := out["api/v1/b.pb.gw.ts"]
	if !strings.Contains(client, `import type * as common from "../../common/v1/common.pb.gw.js";`) {
		t.Errorf("cross-file reference must still import the sibling\n%s", client)
	}
	if strings.Contains(client, "export type BUnused =") {
		t.Errorf("unused message in the client file must be pruned\n%s", client)
	}
}

// TestPrunedMessageDoesNotCollideWithHelperName lets an unused message named like
// a fixed helper pass, because it is never emitted into the file.
func TestPrunedMessageDoesNotCollideWithHelperName(t *testing.T) {
	file := proto3File("api/v1/helper.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("HttpRequest", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Req", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		message("Res", scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("HelperService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetHelper", "api.v1.Req", "api.v1.Res", getRule("/v1/helpers/{id}")),
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/helper.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	out := generateFromRequest(t, req, "")
	client := out["api/v1/helper.pb.gw.ts"]
	if strings.Contains(client, "export type HttpRequest = {") {
		t.Errorf("the unused proto message must not be emitted\n%s", client)
	}
	if !strings.Contains(client, "export type HttpRequest = <T>") {
		t.Errorf("the transport helper must still be emitted\n%s", client)
	}
}
