package plugin_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/compiler/protogen"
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

func noopGenerate(*protogen.Plugin) error { return nil }

// TestHandleUserErrorsGoIntoTheResponse is the §3.4 regression guard: a bad
// parameter value must be reported through CodeGeneratorResponse.error, not by
// exiting non-zero. Handle returning normally is the assertion.
func TestHandleUserErrorsGoIntoTheResponse(t *testing.T) {
	resp := plugin.Handle(minimalRequest("enum_style=bad"), config.Default(), noopGenerate)

	if !strings.Contains(resp.GetError(), "enum_style") {
		t.Fatalf("expected an enum_style error in the response, got %q", resp.GetError())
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

// TestHandleRecordsModuleMappings checks the fix for protogen swallowing M
// parameters: the mapping must reach the contract, and the synthetic M entries
// added by prepareRequest must not.
func TestHandleRecordsModuleMappings(t *testing.T) {
	c := config.Default()
	plugin.Handle(minimalRequest("Ma.proto=@acme/a;apkg"), c, noopGenerate)

	if got := c.ModuleMap["a.proto"]; got != "@acme/a" {
		t.Errorf("ModuleMap[a.proto] = %q, want @acme/a (package suffix dropped)", got)
	}
	if len(c.ModuleMap) != 1 {
		t.Errorf("ModuleMap has %d entries, want only the user mapping: %v", len(c.ModuleMap), c.ModuleMap)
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
	// prepareRequest adds synthetic M entries for protos without go_package;
	// they must never be mistaken for user-supplied module mappings.
	if len(c.ModuleMap) != 0 {
		t.Errorf("synthetic M entries leaked into ModuleMap: %v", c.ModuleMap)
	}
}

func TestHandleDoesNotMutateRequest(t *testing.T) {
	req := minimalRequest("enum_style=const")
	original := req.GetParameter()

	first := config.Default()
	if resp := plugin.Handle(req, first, noopGenerate); resp.GetError() != "" {
		t.Fatalf("first Handle: %s", resp.GetError())
	}
	if req.GetParameter() != original {
		t.Errorf("Handle mutated request parameter to %q", req.GetParameter())
	}

	// Reusing the same request must parse only the user's parameter, never the
	// synthetic M entries added for protogen.
	second := config.Default()
	if resp := plugin.Handle(req, second, noopGenerate); resp.GetError() != "" {
		t.Fatalf("second Handle: %s", resp.GetError())
	}
	if second.EnumStyle != config.EnumStyleConst {
		t.Errorf("EnumStyle = %q, want const", second.EnumStyle)
	}
	if len(second.ModuleMap) != 0 {
		t.Errorf("synthetic M entries leaked into ModuleMap: %v", second.ModuleMap)
	}
}

func TestHandleReusedOptionsResetsDefaults(t *testing.T) {
	c := config.Default()
	if resp := plugin.Handle(minimalRequest("enum_style=const"), c, noopGenerate); resp.GetError() != "" {
		t.Fatalf("first Handle: %s", resp.GetError())
	}
	if resp := plugin.Handle(minimalRequest(""), c, noopGenerate); resp.GetError() != "" {
		t.Fatalf("second Handle: %s", resp.GetError())
	}
	if c.EnumStyle != config.EnumStyleUnion {
		t.Errorf("EnumStyle = %q, want default union after reuse", c.EnumStyle)
	}
}
