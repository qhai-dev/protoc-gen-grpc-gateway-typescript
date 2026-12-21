package generator_test

import (
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/generator"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/plugin"
)

// runRequest feeds a request through the real entry point: parameter parsing,
// model construction, rendering and response assembly. No step of the
// production path is simulated.
func runRequest(t *testing.T, req *pluginpb.CodeGeneratorRequest, parameter string, mutate func(*config.Options)) *pluginpb.CodeGeneratorResponse {
	t.Helper()

	req.Parameter = proto.String(parameter)
	cfg := config.Default()
	if mutate != nil {
		mutate(cfg)
	}
	return plugin.Handle(req, cfg, generator.GenerateAll)
}
