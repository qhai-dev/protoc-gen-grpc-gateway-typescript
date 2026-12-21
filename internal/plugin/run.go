// Package plugin runs a protoc plugin: it parses the parameter string, invokes
// the generator and assembles the response. Each plugin binary is a thin main
// over this.
package plugin

import (
	"fmt"
	"io"
	"os"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
)

// GenerateFunc turns a CodeGeneratorRequest into the files of the response.
type GenerateFunc func(*pluginpb.CodeGeneratorRequest, *config.Options) ([]*pluginpb.CodeGeneratorResponse_File, error)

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
// used both for successful runs and for early user-input errors, so a failing
// run cannot be misreported as "plugin does not support editions".
func newResponse() *pluginpb.CodeGeneratorResponse {
	return &pluginpb.CodeGeneratorResponse{
		SupportedFeatures: proto.Uint64(supportedFeatures()),
		MinimumEdition:    proto.Int32(int32(minEdition)),
		MaximumEdition:    proto.Int32(int32(maxEdition)),
	}
}

// Handle executes one CodeGeneratorRequest and returns the response to write.
//
// The protocol distinguishes two failure classes:
//
//   - The request cannot be read or decoded, and the response cannot be
//     written: fail() exits non-zero.
//   - Everything else — bad parameters, invalid descriptors, missing
//     annotations — is a user error and goes into CodeGeneratorResponse.error
//     with exit status 0, so Buf and protoc format it as a generation error
//     instead of a plugin crash.
func Handle(req *pluginpb.CodeGeneratorRequest, cfg *config.Options, generate GenerateFunc) *pluginpb.CodeGeneratorResponse {
	// Parse every parameter once at the boundary. After Parse and Validate,
	// consumers read the typed fields without re-interpreting strings.
	if err := cfg.Parse(req.GetParameter()); err != nil {
		return errorResponse(err)
	}
	if err := cfg.Validate(); err != nil {
		return errorResponse(err)
	}

	files, err := generate(req, cfg)
	if err != nil {
		return errorResponse(err)
	}
	resp := newResponse()
	resp.File = files
	return resp
}

func errorResponse(err error) *pluginpb.CodeGeneratorResponse {
	resp := newResponse()
	resp.Error = proto.String(err.Error())
	return resp
}

// Run executes a plugin end to end.
func Run(cfg *config.Options, generate GenerateFunc) {
	req, err := readRequest(os.Stdin)
	if err != nil {
		fail(err)
	}
	if err := writeResponse(os.Stdout, Handle(req, cfg, generate)); err != nil {
		fail(err)
	}
}

// readRequest reads a CodeGeneratorRequest from the plugin's stdin.
func readRequest(r io.Reader) (*pluginpb.CodeGeneratorRequest, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("reading CodeGeneratorRequest: %w", err)
	}
	req := &pluginpb.CodeGeneratorRequest{}
	if err := proto.Unmarshal(raw, req); err != nil {
		return nil, fmt.Errorf("decoding CodeGeneratorRequest: %w", err)
	}
	return req, nil
}

// writeResponse writes a CodeGeneratorResponse to the plugin's stdout.
func writeResponse(w io.Writer, resp *pluginpb.CodeGeneratorResponse) error {
	raw, err := proto.Marshal(resp)
	if err != nil {
		return fmt.Errorf("encoding CodeGeneratorResponse: %w", err)
	}
	if _, err := w.Write(raw); err != nil {
		return fmt.Errorf("writing CodeGeneratorResponse: %w", err)
	}
	return nil
}

// fail reports a fatal plugin error on stderr and exits non-zero. It is reserved
// for request/response plumbing failures; user errors are returned in the
// response instead.
func fail(err error) {
	fmt.Fprintf(os.Stderr, "%v\n", err)
	os.Exit(1)
}
