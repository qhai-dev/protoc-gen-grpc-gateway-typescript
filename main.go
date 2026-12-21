package main

import (
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/generator"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/plugin"
)

func main() {
	plugin.Run(config.Default(), generator.GenerateAll)
}
