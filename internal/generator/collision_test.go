package generator_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

// TestNestedAndFlattenedNamesCoexist is the regression guard for namespace
// scoping: Outer.Inner lives inside the Outer namespace and no longer collides
// with a top-level message whose proto name happens to be Outer_Inner.
func TestNestedAndFlattenedNamesCoexist(t *testing.T) {
	file := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("t/v1/c.proto"),
		Package: proto.String("t.v1"),
		Syntax:  proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name:       proto.String("Outer"),
				NestedType: []*descriptorpb.DescriptorProto{{Name: proto.String("Inner")}},
			},
			{Name: proto.String("Outer_Inner")},
		},
	}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"t/v1/c.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	out := generateFromRequest(t, req, "")
	got := out["t/v1/c.pb.gw.ts"]
	for _, want := range []string{
		"export type Outer = Record<string, never>;",
		"export namespace Outer {",
		"  export type Inner = Record<string, never>;",
		"export type Outer_Inner = Record<string, never>;",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output is missing %q\n%s", want, got)
		}
	}
}

// TestNestedDeclarationShadowingTopLevelNameFails rejects a nested type whose
// simple name matches a top-level declaration: inside the namespace, references
// to the top-level type would resolve to the nested one instead.
func TestNestedDeclarationShadowingTopLevelNameFails(t *testing.T) {
	file := proto3File("t/v1/shadow.proto", "t.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{
		message("Inner"),
		{
			Name:       proto.String("Outer"),
			NestedType: []*descriptorpb.DescriptorProto{message("Inner")},
		},
	}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"t/v1/shadow.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	resp := runRequest(t, req, "", nil)
	got := resp.GetError()
	if !strings.Contains(got, `nested declaration "Inner" shadows a top-level declaration`) {
		t.Fatalf("expected a namespace shadowing error, got %q", got)
	}
}
