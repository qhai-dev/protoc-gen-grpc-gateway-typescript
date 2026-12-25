package naming

import (
	"testing"
)

func TestFileBase(t *testing.T) {
	cases := []struct{ in, want string }{
		{"user/v1/user.proto", "user/v1/user"},
		{"address.proto", "address"},
		{"a/b.proto", "a/b"},
	}
	for _, c := range cases {
		if got := FileBase(c.in); got != c.want {
			t.Errorf("FileBase(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestOutputFile(t *testing.T) {
	if got := OutputFile("user/v1/user.proto"); got != "user/v1/user.pb.gw.ts" {
		t.Errorf("OutputFile = %q", got)
	}
}

func TestImportPathUsesExplicitTsExtension(t *testing.T) {
	spec, _, ok := ImportPath("user/v1/user.proto", "common/v1/address.proto")
	if !ok {
		t.Fatal("expected an import path")
	}
	if spec != "../../common/v1/address.pb.gw.ts" {
		t.Errorf("spec = %q", spec)
	}
}

func TestImportSameDirectory(t *testing.T) {
	spec, _, _ := ImportPath("user/v1/user.proto", "user/v1/order.proto")
	if spec != "./order.pb.gw.ts" {
		t.Errorf("spec = %q", spec)
	}
}

func TestSkipProto(t *testing.T) {
	for _, p := range []string{
		"google/protobuf/timestamp.proto",
		"google/protobuf/wrappers.proto",
		"google/api/annotations.proto",
		"google/api/http.proto",
		"google/api/httpbody.proto",
	} {
		if !SkipProto(p) {
			t.Errorf("SkipProto(%q) = false, want true", p)
		}
	}
	for _, p := range []string{"user/v1/user.proto", "google/type/date.proto", "google/api/field_behavior.proto"} {
		if SkipProto(p) {
			t.Errorf("SkipProto(%q) = true, want false", p)
		}
	}
}

func TestImportAlias(t *testing.T) {
	cases := []struct{ in, want string }{
		{"user/v1/address.proto", "address"},
		{"user-service.proto", "user_service"},
		{"123.proto", "_123"},
		{"class.proto", "class_"},
		{"readonly.proto", "readonly_"},
		{"keyof.proto", "keyof_"},
		{"infer.proto", "infer_"},
		{"unique.proto", "unique_"},
	}
	for _, c := range cases {
		if got := ImportAlias(c.in); got != c.want {
			t.Errorf("ImportAlias(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
