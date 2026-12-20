package plan_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/codegen"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/httprule"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/model"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/plan"
)

func TestBuildCollectsImportsHelpersAndReservedNames(t *testing.T) {
	remote := &model.File{ProtoPath: "b/v1/b.proto"}
	remoteMsg := &model.Message{TSName: "B", FullName: "b.v1.B", File: remote}
	a := &model.File{ProtoPath: "a/v1/a.proto"}
	req := &model.Message{
		TSName:   "Req",
		FullName: "a.v1.Req",
		File:     a,
		Fields: []*model.Field{
			{Name: "payload", ProtoName: "payload", Type: &model.Type{Kind: model.KindMessage, WKT: model.WKTStruct}},
			{Name: "remote", ProtoName: "remote", Type: &model.Type{Kind: model.KindMessage, Message: remoteMsg}},
		},
	}
	resp := &model.Message{TSName: "Resp", FullName: "a.v1.Resp", File: a}
	pathVar := &model.PathVariable{
		FieldPath: httprule.FieldPath{"name"},
		Access:    &model.Access{Hops: []string{"name"}},
		MultiSeg:  true,
	}
	a.Messages = []*model.Message{req, resp}
	a.Services = []*model.Service{{
		Name: "AService",
		Methods: []*model.Method{{
			Name:   "Get",
			Input:  req,
			Output: resp,
			Bindings: []*model.Binding{{
				HTTPMethod:    "GET",
				Template:      &httprule.Template{Verb: "", Raw: "/v1/{name=**}"},
				Segments:      []model.BindingSegment{{Variable: pathVar}},
				PathVariables: []*model.PathVariable{pathVar},
				QueryFields: []*model.QueryField{{
					Key:    "filter",
					Access: &model.Access{Hops: []string{"filter"}},
					Leaf:   &model.Type{Kind: model.KindAny},
				}},
			}},
		}},
	}}

	got, err := plan.Build(&model.Model{Files: []*model.File{a, remote}}, config.Default())
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(got.Files) != 2 {
		t.Fatalf("got %d files, want 2", len(got.Files))
	}
	var fp *plan.FilePlan
	for _, candidate := range got.Files {
		if candidate.ProtoPath == "a/v1/a.proto" {
			fp = candidate
		}
	}
	if fp == nil {
		t.Fatal("plan for a/v1/a.proto not found")
	}
	if fp.OutputFile != "a/v1/a.pb.gw.ts" {
		t.Errorf("OutputFile = %q", fp.OutputFile)
	}
	if len(fp.Imports) != 1 {
		t.Fatalf("Imports = %+v, want one remote import", fp.Imports)
	}
	imp := fp.Imports[0]
	if imp.Module != "../../b/v1/b.pb.gw" || imp.Alias != "b" {
		t.Errorf("import = %+v, want module ../../b/v1/b.pb.gw alias b", imp)
	}
	if alias, ok := fp.AliasFor("b/v1/b.proto"); !ok || alias != "b" {
		t.Errorf("AliasFor(remote) = %q, %v", alias, ok)
	}
	if _, ok := fp.AliasFor("a/v1/a.proto"); ok {
		t.Error("local proto must not be imported")
	}

	wantHelpers := []codegen.HelperKind{
		codegen.HelperJSONValue,
		codegen.HelperTransportContract,
		codegen.HelperEncodePathSegments,
	}
	if len(fp.Helpers) != len(wantHelpers) {
		t.Fatalf("Helpers = %v, want %v", fp.Helpers, wantHelpers)
	}
	for i, want := range wantHelpers {
		if fp.Helpers[i] != want {
			t.Errorf("Helpers[%d] = %v, want %v", i, fp.Helpers[i], want)
		}
	}
	if len(fp.Services) != 1 || len(fp.Services[0].Methods) != 1 || len(fp.Services[0].Methods[0].Bindings) != 1 {
		t.Fatalf("unexpected services plan: %+v", fp.Services)
	}
	b := fp.Services[0].Methods[0].Bindings[0]
	if len(b.Segments) != 1 || b.Segments[0].Variable != pathVar {
		t.Errorf("binding segments did not carry the resolved variable: %+v", b.Segments)
	}
	if len(b.QueryFields) != 1 || b.QueryFields[0].Encode != codegen.QueryEncodeJSON {
		t.Errorf("query field encode = %+v, want JSON", b.QueryFields)
	}
}

func TestBuildRejectsUnresolvedTypes(t *testing.T) {
	cases := []struct {
		name string
		typ  *model.Type
		want string
	}{
		{"nil type", nil, "has an unresolved type"},
		{"missing message", &model.Type{Kind: model.KindMessage}, "unresolved message"},
		{"missing enum", &model.Type{Kind: model.KindEnum}, "unresolved enum"},
		{"bad scalar", &model.Type{Kind: model.KindScalar, Scalar: protoreflect.MessageKind}, "unsupported scalar kind"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &model.Model{Files: []*model.File{{
				ProtoPath: "a/v1/a.proto",
				Messages: []*model.Message{{
					TSName:   "A",
					FullName: "a.v1.A",
					Fields:   []*model.Field{{Name: "x", ProtoName: "x", Type: tc.typ}},
				}},
			}}}
			_, err := plan.Build(m, config.Default())
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}
