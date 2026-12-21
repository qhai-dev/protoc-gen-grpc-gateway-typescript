// Package generator renders one TypeScript file per proto: its messages and
// enums, then its HTTP client declarations.
package generator

import (
	"fmt"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/codegen"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/model"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/plan"
)

const pluginName = "protoc-gen-grpc-gateway-typescript"

// GenerateAll renders one file per requested proto. The file holds the messages
// and enums, and the HTTP client class for every service in that proto. The
// fixed HttpRequest contract is declared in each file, so there is no shared
// runtime module to generate or import.
//
// A method without a google.api.http rule is skipped with a comment.
// Server-streaming and bidirectional methods are generated like unary methods;
// client-only streaming is always skipped because grpc-gateway exposes no HTTP
// route for it. A requested proto with no declarations still produces a
// header-only file so build systems can declare outputs ahead of time.
func GenerateAll(req *pluginpb.CodeGeneratorRequest, cfg *config.Options) ([]*pluginpb.CodeGeneratorResponse_File, error) {
	resolved, err := model.NewBuilder(cfg).Build(req)
	if err != nil {
		return nil, err
	}
	plans, err := plan.Build(resolved, cfg)
	if err != nil {
		return nil, err
	}

	types := NewTypesGenerator()
	client := NewClient(cfg)

	emitted := map[string]bool{}
	var out []*pluginpb.CodeGeneratorResponse_File
	emit := func(name, content string) error {
		if emitted[name] {
			return fmt.Errorf("output file %q would be written twice", name)
		}
		emitted[name] = true
		out = append(out, &pluginpb.CodeGeneratorResponse_File{
			Name:    proto.String(name),
			Content: proto.String(content),
		})
		return nil
	}

	for _, fp := range plans.Files {
		file, render, err := types.Generate(fp)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", fp.ProtoPath, err)
		}

		body := ""
		body, err = client.Generate(fp, render)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", fp.ProtoPath, err)
		}

		writeSections(file, fp, body)
		if err := emit(fp.OutputFile, file.WriteString()); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// writeSections assembles the final file from the plan: type declarations, the
// JsonValue alias they may reference, the transport and path helpers in their
// fixed order, then the client body. Blank lines separate sections only when
// the preceding section is non-empty.
func writeSections(file *codegen.File, fp *plan.FilePlan, body string) {
	if fp.HasHelper(codegen.HelperJSONValue) {
		if !file.Empty() {
			file.P("")
		}
		codegen.WriteHelper(file, codegen.HelperJSONValue)
	}
	if body == "" {
		return
	}
	if !file.Empty() {
		file.P("")
	}
	for _, kind := range fp.Helpers {
		if kind == codegen.HelperJSONValue {
			continue
		}
		codegen.WriteHelper(file, kind)
		file.P("")
	}
	file.PVerbatim(body)
}
