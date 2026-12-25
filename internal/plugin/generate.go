// Package plugin turns a CodeGeneratorRequest into a CodeGeneratorResponse.
// It analyses the request descriptors into rendering data and renders one
// TypeScript file per generated proto.
package plugin

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

// supportedFeatures declares proto3 optional fields and Protobuf Editions.
func supportedFeatures() uint64 {
	return uint64(
		pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL |
			pluginpb.CodeGeneratorResponse_FEATURE_SUPPORTS_EDITIONS,
	)
}

const (
	minEdition = descriptorpb.Edition_EDITION_PROTO2
	maxEdition = descriptorpb.Edition_EDITION_2024
)

func newResponse() *pluginpb.CodeGeneratorResponse {
	return &pluginpb.CodeGeneratorResponse{
		SupportedFeatures: proto.Uint64(supportedFeatures()),
		MinimumEdition:    proto.Int32(int32(minEdition)),
		MaximumEdition:    proto.Int32(int32(maxEdition)),
	}
}

func errorResponse(err error) *pluginpb.CodeGeneratorResponse {
	resp := newResponse()
	resp.Error = proto.String(err.Error())
	return resp
}

// Generator executes one CodeGeneratorRequest.
//
// User errors go into CodeGeneratorResponse.Error with a nil Go error and a
// non-nil response, so main writes a valid response and exits 0.
func Generator(request *pluginpb.CodeGeneratorRequest) (*pluginpb.CodeGeneratorResponse, error) {
	// The plugin is zero-config. Reject non-empty parameter strings instead of
	// silently ignoring them, so a stray `opt:` in buf.gen.yaml is reported.
	if param := strings.Trim(request.GetParameter(), ","); param != "" {
		name, _, _ := strings.Cut(strings.Split(param, ",")[0], "=")
		return errorResponse(fmt.Errorf("unknown parameter %q", name)), nil
	}
	files, err := generate(request)
	if err != nil {
		return errorResponse(err), nil
	}
	resp := newResponse()
	resp.File = files
	return resp, nil
}

func generate(req *pluginpb.CodeGeneratorRequest) ([]*pluginpb.CodeGeneratorResponse_File, error) {
	files, err := analyse(req)
	if err != nil {
		return nil, err
	}

	emitted := map[string]bool{}
	var out []*pluginpb.CodeGeneratorResponse_File
	for _, file := range files {
		content, err := renderFile(file)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file.ProtoPath, err)
		}
		if emitted[file.OutputFile] {
			return nil, fmt.Errorf("output file %q would be written twice", file.OutputFile)
		}
		emitted[file.OutputFile] = true
		out = append(out, &pluginpb.CodeGeneratorResponse_File{
			Name:    proto.String(file.OutputFile),
			Content: proto.String(content),
		})
	}
	return out, nil
}
