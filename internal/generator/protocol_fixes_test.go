package generator_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

// emptyAndFullRequest has one proto that declares nothing and one that declares
// a message, so empty_files can be observed per file.
func emptyAndFullRequest(t *testing.T) *pluginpb.CodeGeneratorRequest {
	t.Helper()

	empty := proto3File("empty/v1/empty.proto", "empty.v1")

	full := proto3File("full/v1/full.proto", "full.v1")
	full.MessageType = []*descriptorpb.DescriptorProto{
		message("Thing", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
	}

	return &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"empty/v1/empty.proto", "full/v1/full.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{empty, full},
	}
}

// TestEmptyFilesEmitByDefault pins the default: every requested proto produces a
// file, even when it has no declarations, because Bazel declares outputs before
// running the action.
func TestEmptyFilesEmitByDefault(t *testing.T) {
	out := generateFromRequest(t, emptyAndFullRequest(t), "")

	empty, ok := out["empty/v1/empty.pb.gw.ts"]
	if !ok {
		t.Fatalf("empty proto must be emitted by default, got %v", keys(out))
	}
	if !strings.Contains(empty, "// source: empty/v1/empty.proto") {
		t.Errorf("empty file must still carry the header:\n%s", empty)
	}
	if strings.Contains(empty, "export ") {
		t.Errorf("empty file must not declare types:\n%s", empty)
	}
	if _, ok := out["full/v1/full.pb.gw.ts"]; !ok {
		t.Errorf("non-empty file is missing, got %v", keys(out))
	}
}

// TestEmptyFilesSkip covers empty_files=skip, which used to be accepted and
// silently ignored.
func TestEmptyFilesSkip(t *testing.T) {
	out := generateFromRequest(t, emptyAndFullRequest(t), "empty_files=skip")

	if _, ok := out["empty/v1/empty.pb.gw.ts"]; ok {
		t.Errorf("empty_files=skip must not emit a file for an empty proto, got %v", keys(out))
	}
	if _, ok := out["full/v1/full.pb.gw.ts"]; !ok {
		t.Errorf("empty_files=skip must keep non-empty files, got %v", keys(out))
	}
}

// editionFile is a minimal proto written with Protobuf Editions instead of
// proto2/proto3 syntax.
func editionFile() *descriptorpb.FileDescriptorProto {
	file := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("edition/v1/thing.proto"),
		Package: proto.String("edition.v1"),
		Syntax:  proto.String("editions"),
		Edition: descriptorpb.Edition_EDITION_2023.Enum(),
		MessageType: []*descriptorpb.DescriptorProto{
			message("Thing", scalarField("name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)),
		},
	}
	file.Service = []*descriptorpb.ServiceDescriptorProto{{
		Name: proto.String("ThingService"),
		Method: []*descriptorpb.MethodDescriptorProto{
			methodWithRule("GetThing", "edition.v1.Thing", "edition.v1.Thing", getRule("/v1/thing")),
		},
	}}
	return file
}

// TestEditionsAreSupported checks both halves of the editions contract: the
// response advertises the feature with an edition range, and an edition file is
// actually generated.
func TestEditionsAreSupported(t *testing.T) {
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"edition/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{editionFile()},
	}
	resp := runRequest(t, req, "", nil)
	if got := resp.GetError(); got != "" {
		t.Fatalf("edition file generation failed: %s", got)
	}

	features := resp.GetSupportedFeatures()
	if features&uint64(pluginpb.CodeGeneratorResponse_FEATURE_SUPPORTS_EDITIONS) == 0 {
		t.Error("FEATURE_SUPPORTS_EDITIONS is not declared")
	}
	if features&uint64(pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL) == 0 {
		t.Error("FEATURE_PROTO3_OPTIONAL is not declared")
	}
	if got := resp.GetMinimumEdition(); got != int32(descriptorpb.Edition_EDITION_PROTO2) {
		t.Errorf("minimum edition = %d, want EDITION_PROTO2", got)
	}
	if got := resp.GetMaximumEdition(); got != int32(descriptorpb.Edition_EDITION_2024) {
		t.Errorf("maximum edition = %d, want EDITION_2024", got)
	}

	var thing string
	for _, f := range resp.GetFile() {
		if f.GetName() == "edition/v1/thing.pb.gw.ts" {
			thing = f.GetContent()
		}
	}
	if !strings.Contains(thing, "export type Thing = {") {
		t.Errorf("edition message was not generated:\n%s", thing)
	}
}
