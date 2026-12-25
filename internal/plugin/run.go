// Package plugin turns a CodeGeneratorRequest into a CodeGeneratorResponse.
// Reading stdin and writing stdout belong to main.
package plugin

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/generator"
)

// supportedFeatures are the protocol features this generator implements:
// proto3 optional fields and Protobuf Editions. Without the editions bit protoc
// and Buf refuse every file written with `edition = "..."`.
func supportedFeatures() uint64 {
	return uint64(
		pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL |
			pluginpb.CodeGeneratorResponse_FEATURE_SUPPORTS_EDITIONS,
	)
}

// Supported edition range. The generator reads descriptors through
// protoreflect, which already resolves edition features, so the whole range is
// declared explicitly rather than letting Buf fail per file.
const (
	minEdition = descriptorpb.Edition_EDITION_PROTO2
	maxEdition = descriptorpb.Edition_EDITION_2024
)

// newResponse seeds a response with the supported-feature declaration. It is
// used both for successful runs and for user-input errors, so a failing run
// cannot be misreported as "plugin does not support editions".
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
// User errors — bad parameters, invalid descriptors, generation failures — go
// into CodeGeneratorResponse.Error with a nil Go error and a non-nil response,
// so main writes a valid response and exits 0. That lets protoc and Buf format
// the failure as a generation error instead of reporting a plugin crash (an
// exit 1 without a response also drops the editions declaration above).
func Generator(request *pluginpb.CodeGeneratorRequest) (*pluginpb.CodeGeneratorResponse, error) {
	// The plugin is zero-config. Reject non-empty parameter strings instead of
	// silently ignoring them, so a stray `opt:` in buf.gen.yaml is reported.
	if param := strings.Trim(request.GetParameter(), ","); param != "" {
		name, _, _ := strings.Cut(strings.Split(param, ",")[0], "=")
		return errorResponse(fmt.Errorf("unknown parameter %q", name)), nil
	}
	files, err := generator.GenerateAll(request)
	if err != nil {
		return errorResponse(err), nil
	}
	resp := newResponse()
	resp.File = files
	return resp, nil
}
