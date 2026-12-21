package generator_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

// TestFieldNamesFollowProtoNameConversion pins parity with
// protoc-gen-grpc-gateway-ts: the default name is lowerCamelCase derived from
// the proto field name, ignoring an explicit json_name, and use_proto_names
// keeps the proto spelling.
func TestFieldNamesFollowProtoNameConversion(t *testing.T) {
	file := proto3File("names/v1/names.proto", "names.v1")
	field := scalarField("page_size", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING)
	field.JsonName = proto.String("customName")
	file.MessageType = []*descriptorpb.DescriptorProto{message("Req", field)}
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"names/v1/names.proto"},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{file},
	}

	out := generateFromRequest(t, req, "")["names/v1/names.pb.gw.ts"]
	if !strings.Contains(out, "pageSize?: string;") {
		t.Errorf("default field name should be lowerCamelCase from the proto name:\n%s", out)
	}
	if strings.Contains(out, "customName") {
		t.Errorf("explicit json_name must be ignored:\n%s", out)
	}

	out = generateFromRequest(t, req, "use_proto_names=true")["names/v1/names.pb.gw.ts"]
	if !strings.Contains(out, "page_size?: string;") {
		t.Errorf("use_proto_names should keep the proto field name:\n%s", out)
	}
}
