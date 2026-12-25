package plugin_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/plugin"
)

func minimalRequest(parameter string) *pluginpb.CodeGeneratorRequest {
	fd := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("a.proto"),
		Package: proto.String("a"),
		Syntax:  proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{Name: proto.String("A")},
		},
	}
	return &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"a.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{fd},
		Parameter:      proto.String(parameter),
	}
}

func generate(t *testing.T, req *pluginpb.CodeGeneratorRequest) *pluginpb.CodeGeneratorResponse {
	t.Helper()
	resp, err := plugin.Generator(req)
	if err != nil {
		t.Fatalf("Generator returned unexpected Go error: %v", err)
	}
	return resp
}

// TestGeneratorUserErrorsGoIntoTheResponse is the §3.4 regression guard: a bad
// parameter value must be reported through CodeGeneratorResponse.error, not by
// returning a Go error that makes main exit non-zero. Generator returning a
// non-nil response and nil error is the assertion.
func TestGeneratorUserErrorsGoIntoTheResponse(t *testing.T) {
	resp := generate(t, minimalRequest("use_proto_names=true"))

	if !strings.Contains(resp.GetError(), "use_proto_names") {
		t.Fatalf("expected a use_proto_names error in the response, got %q", resp.GetError())
	}
	if resp.GetSupportedFeatures() == 0 {
		t.Error("error responses must still declare supported features")
	}
}

func TestGeneratorUnknownParameterIsAUserError(t *testing.T) {
	resp := generate(t, minimalRequest("no_such_param=1"))

	if !strings.Contains(resp.GetError(), "unknown parameter") {
		t.Fatalf("expected an unknown-parameter error in the response, got %q", resp.GetError())
	}
}

// TestGeneratorRejectsModuleMappingParameter checks that protoc-gen-go's M
// parameter is no longer accepted: the plugin reads descriptors directly and
// has no module mapping concept.
func TestGeneratorRejectsModuleMappingParameter(t *testing.T) {
	resp := generate(t, minimalRequest("Ma.proto=@acme/a;apkg"))

	if !strings.Contains(resp.GetError(), "unknown parameter") {
		t.Fatalf("expected an unknown-parameter error in the response, got %q", resp.GetError())
	}
}

func TestGeneratorDeclaresEditionsOnSuccess(t *testing.T) {
	resp := generate(t, minimalRequest(""))

	features := resp.GetSupportedFeatures()
	if features&uint64(pluginpb.CodeGeneratorResponse_FEATURE_SUPPORTS_EDITIONS) == 0 {
		t.Error("FEATURE_SUPPORTS_EDITIONS is not declared")
	}
	if resp.GetMinimumEdition() != int32(descriptorpb.Edition_EDITION_PROTO2) {
		t.Errorf("minimum edition = %d, want EDITION_PROTO2", resp.GetMinimumEdition())
	}
	if resp.GetMaximumEdition() != int32(descriptorpb.Edition_EDITION_2024) {
		t.Errorf("maximum edition = %d, want EDITION_2024", resp.GetMaximumEdition())
	}
}

func TestGeneratorDoesNotMutateRequest(t *testing.T) {
	req := minimalRequest("")
	original := req.GetParameter()

	if resp := generate(t, req); resp.GetError() != "" {
		t.Fatalf("first Generator: %s", resp.GetError())
	}
	if req.GetParameter() != original {
		t.Errorf("Generator mutated request parameter to %q", req.GetParameter())
	}
	if resp := generate(t, req); resp.GetError() != "" {
		t.Fatalf("second Generator: %s", resp.GetError())
	}
}
