package naming

import (
	"testing"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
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

func TestImportExtensionReplacesSourceExtension(t *testing.T) {
	// NodeNext resolves the emitted specifier against the runtime file, so
	// `address.pb.gw.ts` must become `address.pb.gw.js`, not
	// `address.pb.gw.codegen.js`.
	o := config.Default()
	o.ImportExtension = ".js"

	spec, _, ok := ImportPath(o, "user/v1/user.proto", "common/v1/address.proto")
	if !ok {
		t.Fatal("expected an import path")
	}
	if spec != "../../common/v1/address.pb.gw.js" {
		t.Errorf("spec = %q", spec)
	}
}

func TestImportWithoutExtension(t *testing.T) {
	o := config.Default()
	spec, _, _ := ImportPath(o, "user/v1/user.proto", "common/v1/address.proto")
	if spec != "../../common/v1/address.pb.gw" {
		t.Errorf("spec = %q", spec)
	}
}

func TestImportSameDirectory(t *testing.T) {
	o := config.Default()
	o.ImportExtension = ".js"
	spec, _, _ := ImportPath(o, "user/v1/user.proto", "user/v1/order.proto")
	if spec != "./order.pb.gw.js" {
		t.Errorf("spec = %q", spec)
	}
}

func TestModuleMapBeatsRelativePath(t *testing.T) {
	o := config.Default()
	o.ImportExtension = ".js"
	o.ModuleMap["google/type/money.proto"] = "@acme/grpc-types/google/type/money"

	spec, _, _ := ImportPath(o, "user/v1/user.proto", "google/type/money.proto")
	// A package specifier never gets the relative import extension.
	if spec != "@acme/grpc-types/google/type/money" {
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

func TestModuleMapOverridesSkipProto(t *testing.T) {
	o := config.Default()
	o.ModuleMap["google/api/httpbody.proto"] = "@acme/httpbody"
	spec, _, ok := ImportPath(o, "api/v1/raw.proto", "google/api/httpbody.proto")
	if !ok || spec != "@acme/httpbody" {
		t.Errorf("ImportPath = %q, %v; want @acme/httpbody, true", spec, ok)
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

func TestOptionsRejectBigint(t *testing.T) {
	// JSON has no bigint representation, so 64-bit integers are string or number.
	o := config.Default()
	o.LongType = "bigint"
	if err := o.Validate(); err == nil {
		t.Error("expected an error for long_type=bigint")
	}
}

func TestNestedNameSeparator(t *testing.T) {
	o := config.Default()
	if got := TypeName(o, []string{"Outer", "Inner"}); got != "Outer_Inner" {
		t.Errorf("TypeName = %q", got)
	}
	o.NestedNameSeparator = "$"
	if got := TypeName(o, []string{"Outer", "Inner"}); got != "Outer$Inner" {
		t.Errorf("TypeName with custom separator = %q", got)
	}
}
