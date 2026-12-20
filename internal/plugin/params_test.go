package plugin_test

import (
	"testing"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
)

// TestParseRecordsModuleMappings covers the boundary pass: M entries are
// recorded, and protoc-gen-go's optional package-name suffix is dropped.
func TestParseRecordsModuleMappings(t *testing.T) {
	c := config.Default()

	err := c.Parse("import_extension=.js,Mfoo/v1/foo.proto=@acme/foo;foopkg,Mbar/v1/bar.proto=./bar")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := c.ModuleMap["foo/v1/foo.proto"]; got != "@acme/foo" {
		t.Errorf("ModuleMap[foo] = %q, want @acme/foo", got)
	}
	if got := c.ModuleMap["bar/v1/bar.proto"]; got != "./bar" {
		t.Errorf("ModuleMap[bar] = %q, want ./bar", got)
	}
	if len(c.ModuleMap) != 2 {
		t.Errorf("ModuleMap has %d entries, want 2: %v", len(c.ModuleMap), c.ModuleMap)
	}
	if c.ImportExtension != ".js" {
		t.Errorf("ImportExtension = %q, want .js", c.ImportExtension)
	}
}

func TestParseRejectsEmptyModule(t *testing.T) {
	if err := config.Default().Parse("Mfoo.proto="); err == nil {
		t.Error("expected an error for an empty module")
	}
}
