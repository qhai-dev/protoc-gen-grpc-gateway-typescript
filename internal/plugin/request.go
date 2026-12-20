package plugin

import (
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/pluginpb"
)

// prepareRequest returns a request protogen can read, adding synthetic M
// mappings for proto files that lack go_package.
//
// protogen was written for Go generators and insists on a Go import path for
// every proto file. A TypeScript generator has no Go packages, and requiring
// `option go_package` in every proto would make this toolchain unusable outside a
// Go codebase. This function synthesizes a stable mapping for files that lack
// one; mappings the user supplied always win.
//
// The user mappings come from the parsed config, so the raw parameter is not
// scanned a second time. The synthesized imports never reach the generated
// TypeScript: protogen's Go paths are internal bookkeeping only. The caller's
// request is not mutated, so the same request can be handled more than once
// without synthetic M entries leaking into a later parameter parse.
func prepareRequest(req *pluginpb.CodeGeneratorRequest, userMapped map[string]string) *pluginpb.CodeGeneratorRequest {
	var extra []string
	for _, fd := range req.GetProtoFile() {
		path := fd.GetName()
		if _, ok := userMapped[path]; ok {
			continue
		}
		if fd.GetOptions().GetGoPackage() != "" {
			continue
		}
		extra = append(extra, "M"+path+"="+syntheticGoPackage(path))
	}
	if len(extra) == 0 {
		return req
	}

	prepared := proto.Clone(req).(*pluginpb.CodeGeneratorRequest)
	parameter := prepared.GetParameter()
	if parameter != "" {
		parameter += ","
	}
	parameter += strings.Join(extra, ",")
	prepared.Parameter = proto.String(parameter)
	return prepared
}

// syntheticGoPackage derives a stable, valid Go import path from a proto path.
func syntheticGoPackage(protoPath string) string {
	base := strings.TrimSuffix(protoPath, ".proto")
	base = strings.ReplaceAll(base, "/", "_")
	base = strings.ReplaceAll(base, "-", "_")
	base = strings.ReplaceAll(base, ".", "_")
	return "grpcgateway.typescript/" + base
}
