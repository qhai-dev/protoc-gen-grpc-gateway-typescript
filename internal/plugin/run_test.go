package plugin_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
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

func noopGenerate(*pluginpb.CodeGeneratorRequest, *config.Options) ([]*pluginpb.CodeGeneratorResponse_File, error) {
	return nil, nil
}

// TestHandleUserErrorsGoIntoTheResponse is the §3.4 regression guard: a bad
// parameter value must be reported through CodeGeneratorResponse.error, not by
// exiting non-zero. Handle returning normally is the assertion.
func TestHandleUserErrorsGoIntoTheResponse(t *testing.T) {
	resp := plugin.Handle(minimalRequest("use_proto_names=maybe"), config.Default(), noopGenerate)

	if !strings.Contains(resp.GetError(), "use_proto_names") {
		t.Fatalf("expected a use_proto_names error in the response, got %q", resp.GetError())
	}
	if resp.GetSupportedFeatures() == 0 {
		t.Error("error responses must still declare supported features")
	}
}

func TestHandleUnknownParameterIsAUserError(t *testing.T) {
	resp := plugin.Handle(minimalRequest("no_such_param=1"), config.Default(), noopGenerate)

	if !strings.Contains(resp.GetError(), "unknown parameter") {
		t.Fatalf("expected an unknown-parameter error in the response, got %q", resp.GetError())
	}
}

// TestHandleRejectsModuleMappingParameter checks that protoc-gen-go's M
// parameter is no longer accepted: the plugin reads descriptors directly and
// has no module mapping concept.
func TestHandleRejectsModuleMappingParameter(t *testing.T) {
	resp := plugin.Handle(minimalRequest("Ma.proto=@acme/a;apkg"), config.Default(), noopGenerate)

	if !strings.Contains(resp.GetError(), "unknown parameter") {
		t.Fatalf("expected an unknown-parameter error in the response, got %q", resp.GetError())
	}
}

func TestHandleDeclaresEditionsOnSuccess(t *testing.T) {
	c := config.Default()
	resp := plugin.Handle(minimalRequest(""), c, noopGenerate)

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

func TestHandleDoesNotMutateRequest(t *testing.T) {
	req := minimalRequest("use_proto_names=true")
	original := req.GetParameter()

	first := config.Default()
	if resp := plugin.Handle(req, first, noopGenerate); resp.GetError() != "" {
		t.Fatalf("first Handle: %s", resp.GetError())
	}
	if req.GetParameter() != original {
		t.Errorf("Handle mutated request parameter to %q", req.GetParameter())
	}

	// Reusing the same request must parse the same parameter again.
	second := config.Default()
	if resp := plugin.Handle(req, second, noopGenerate); resp.GetError() != "" {
		t.Fatalf("second Handle: %s", resp.GetError())
	}
	if !second.UseProtoNames {
		t.Error("UseProtoNames = false, want true")
	}
}

func TestHandleReusedOptionsResetsDefaults(t *testing.T) {
	c := config.Default()
	if resp := plugin.Handle(minimalRequest("use_proto_names=true"), c, noopGenerate); resp.GetError() != "" {
		t.Fatalf("first Handle: %s", resp.GetError())
	}
	if resp := plugin.Handle(minimalRequest(""), c, noopGenerate); resp.GetError() != "" {
		t.Fatalf("second Handle: %s", resp.GetError())
	}
	if c.UseProtoNames {
		t.Error("UseProtoNames = true, want default false after reuse")
	}
}
