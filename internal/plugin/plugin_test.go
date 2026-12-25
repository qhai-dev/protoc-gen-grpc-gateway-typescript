package plugin_test

import (
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/plugin"
)

func scalarField(name string, number int32, typ descriptorpb.FieldDescriptorProto_Type) *descriptorpb.FieldDescriptorProto {
	return &descriptorpb.FieldDescriptorProto{
		Name:     proto.String(name),
		Number:   proto.Int32(number),
		Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
		Type:     typ.Enum(),
		JsonName: proto.String(name),
	}
}

func repeatedField(name string, number int32, typ descriptorpb.FieldDescriptorProto_Type) *descriptorpb.FieldDescriptorProto {
	f := scalarField(name, number, typ)
	f.Label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum()
	return f
}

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

func getRule(path string) *annotations.HttpRule {
	return &annotations.HttpRule{Pattern: &annotations.HttpRule_Get{Get: path}}
}

func postRule(path, body string) *annotations.HttpRule {
	return &annotations.HttpRule{Pattern: &annotations.HttpRule_Post{Post: path}, Body: body}
}

func generate(t *testing.T, req *pluginpb.CodeGeneratorRequest) *pluginpb.CodeGeneratorResponse {
	t.Helper()
	resp, err := plugin.Generator(req)
	if err != nil {
		t.Fatalf("Generator returned Go error: %v", err)
	}
	if resp == nil {
		t.Fatal("Generator returned nil response")
	}
	return resp
}

func sampleRequest() *pluginpb.CodeGeneratorRequest {
	labelsEntry := &descriptorpb.DescriptorProto{
		Name: proto.String("LabelsEntry"),
		Field: []*descriptorpb.FieldDescriptorProto{
			scalarField("key", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			scalarField("value", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING),
		},
		Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
	}
	labels := repeatedField("labels", 4, descriptorpb.FieldDescriptorProto_TYPE_MESSAGE)
	labels.TypeName = proto.String(".test.v1.Req.LabelsEntry")

	reqMsg := &descriptorpb.DescriptorProto{
		Name: proto.String("Req"),
		Field: []*descriptorpb.FieldDescriptorProto{
			scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			scalarField("display_name", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			repeatedField("tags", 3, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			labels,
		},
		NestedType: []*descriptorpb.DescriptorProto{labelsEntry},
	}
	resMsg := &descriptorpb.DescriptorProto{
		Name: proto.String("Res"),
		Field: []*descriptorpb.FieldDescriptorProto{
			scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			scalarField("title", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING),
		},
	}
	unusedMsg := &descriptorpb.DescriptorProto{
		Name:  proto.String("Unused"),
		Field: []*descriptorpb.FieldDescriptorProto{scalarField("note", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)},
	}
	upload := methodWithRule("Upload", "test.v1.Req", "test.v1.Res", postRule("/v1/uploads", ""))
	upload.ClientStreaming = proto.Bool(true)

	file := &descriptorpb.FileDescriptorProto{
		Name:        proto.String("test/v1/test.proto"),
		Package:     proto.String("test.v1"),
		Syntax:      proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{reqMsg, resMsg, unusedMsg},
		Service: []*descriptorpb.ServiceDescriptorProto{{
			Name: proto.String("ReqService"),
			Method: []*descriptorpb.MethodDescriptorProto{
				methodWithRule("GetReq", "test.v1.Req", "test.v1.Res", getRule("/v1/reqs/{id}")),
				methodWithRule("CreateReq", "test.v1.Req", "test.v1.Res", postRule("/v1/reqs", "*")),
				upload,
			},
		}},
	}
	return &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"test/v1/test.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}
}

func TestGeneratorRendersTypesAndClient(t *testing.T) {
	resp := generate(t, sampleRequest())
	if resp.GetError() != "" {
		t.Fatalf("generation failed: %s", resp.GetError())
	}
	if len(resp.GetFile()) != 1 {
		t.Fatalf("generated %d files, want 1", len(resp.GetFile()))
	}
	out := resp.GetFile()[0]
	if out.GetName() != "test/v1/test.pb.gw.ts" {
		t.Errorf("output name = %q", out.GetName())
	}
	got := out.GetContent()

	for _, want := range []string{
		"export type Req = {",
		"id: string;",
		"displayName?: string;",
		"tags?: string[];",
		"labels?: Record<string, string>;",
		"export type Res = {",
		"export class ReqService {",
		"GetReq(request: Req, options?: HttpCallOptions): Promise<Res>",
		"url: `/v1/reqs/${request.id}`.concat(",
		"CreateReq(request: Req, options?: HttpCallOptions): Promise<Res>",
		"body: request,",
		"// Upload not generated:",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\n%s", want, got)
		}
	}
	if strings.Contains(got, "export type Unused") {
		t.Errorf("unreachable message must be pruned\n%s", got)
	}
}

func TestGeneratorRejectsUnknownParameter(t *testing.T) {
	req := sampleRequest()
	req.Parameter = proto.String("client_style=class")
	resp := generate(t, req)
	if !strings.Contains(resp.GetError(), `unknown parameter "client_style"`) {
		t.Fatalf("Error = %q, want unknown parameter", resp.GetError())
	}
	if len(resp.GetFile()) != 0 {
		t.Errorf("failed generation must not emit files")
	}
}

func TestGeneratorReportsBadPathVariableInResponse(t *testing.T) {
	req := sampleRequest()
	req.ProtoFile[0].Service[0].Method[0] = methodWithRule(
		"GetReq", "test.v1.Req", "test.v1.Res", getRule("/v1/reqs/{missing}"))
	resp := generate(t, req)
	if resp.GetError() == "" {
		t.Fatal("expected a user error in response.error")
	}
}

func TestGeneratorDeclaresProto3MinimumEdition(t *testing.T) {
	resp := generate(t, sampleRequest())
	if got := resp.GetMinimumEdition(); got != int32(descriptorpb.Edition_EDITION_PROTO3) {
		t.Errorf("MinimumEdition = %d, want EDITION_PROTO3", got)
	}
	if got := resp.GetMaximumEdition(); got != int32(descriptorpb.Edition_EDITION_2024) {
		t.Errorf("MaximumEdition = %d, want EDITION_2024", got)
	}
}
