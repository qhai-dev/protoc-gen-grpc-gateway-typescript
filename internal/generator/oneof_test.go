package generator_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

func oneofField(name string, number, oneofIndex int32) *descriptorpb.FieldDescriptorProto {
	f := scalarField(name, number, descriptorpb.FieldDescriptorProto_TYPE_STRING)
	f.OneofIndex = proto.Int32(oneofIndex)
	return f
}

// TestMultipleOneofsRenderIntersection pins the template output for a message
// with more than one oneof: each group is an independent union, intersected
// with the plain fields.
func TestMultipleOneofsRenderIntersection(t *testing.T) {
	file := proto3File("api/v1/thing.proto", "api.v1")
	file.MessageType = []*descriptorpb.DescriptorProto{{
		Name: proto.String("Thing"),
		Field: []*descriptorpb.FieldDescriptorProto{
			scalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			oneofField("a", 2, 0),
			oneofField("b", 3, 0),
			oneofField("c", 4, 1),
			oneofField("d", 5, 1),
		},
		OneofDecl: []*descriptorpb.OneofDescriptorProto{
			{Name: proto.String("first")},
			{Name: proto.String("second")},
		},
	}}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"api/v1/thing.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	out := generateFromRequest(t, req, "")
	got := out["api/v1/thing.pb.gw.ts"]
	want := `export type Thing = {
  id?: string;
} & (
  | {
    a: string;
    b?: never;
  }
  | {
    b: string;
    a?: never;
  }
  | {
    a?: never;
    b?: never;
  }
) & (
  | {
    c: string;
    d?: never;
  }
  | {
    d: string;
    c?: never;
  }
  | {
    c?: never;
    d?: never;
  }
);
`
	if !strings.Contains(got, want) {
		t.Errorf("multi-oneof output differs:\nwant:\n%s\ngot:\n%s", want, got)
	}
}
