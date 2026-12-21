package config

import (
	"strings"
	"testing"
)

func TestParseAppliesParameters(t *testing.T) {
	o := Default()
	err := o.Parse("import_extension=.js,use_proto_names=true")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if o.ImportExtension != ".js" {
		t.Errorf("ImportExtension = %q, want .js", o.ImportExtension)
	}
	if !o.UseProtoNames {
		t.Error("UseProtoNames = false, want true")
	}
	if err := o.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
}

func TestParseRejectsModuleMappingParameter(t *testing.T) {
	err := Default().Parse("Mfoo.proto=@acme/foo")
	if err == nil || !strings.Contains(err.Error(), "unknown parameter") {
		t.Fatalf("expected M mapping to be an unknown parameter, got %v", err)
	}
}

func TestParseRejectsClientStyleParameter(t *testing.T) {
	err := Default().Parse("client_style=functions")
	if err == nil || !strings.Contains(err.Error(), "unknown parameter") {
		t.Fatalf("expected client_style to be an unknown parameter, got %v", err)
	}
}

func TestParseRejectsLongTypeParameter(t *testing.T) {
	err := Default().Parse("long_type=number")
	if err == nil || !strings.Contains(err.Error(), "unknown parameter") {
		t.Fatalf("expected long_type to be an unknown parameter, got %v", err)
	}
}

func TestParseRejectsStreamingParameter(t *testing.T) {
	err := Default().Parse("streaming=skip")
	if err == nil || !strings.Contains(err.Error(), "unknown parameter") {
		t.Fatalf("expected streaming to be an unknown parameter, got %v", err)
	}
}

func TestParseRejectsStrictHTTPParameter(t *testing.T) {
	err := Default().Parse("strict_http=true")
	if err == nil || !strings.Contains(err.Error(), "unknown parameter") {
		t.Fatalf("expected strict_http to be an unknown parameter, got %v", err)
	}
}

func TestParseRejectsEmitCommentsParameter(t *testing.T) {
	err := Default().Parse("emit_comments=false")
	if err == nil || !strings.Contains(err.Error(), "unknown parameter") {
		t.Fatalf("expected emit_comments to be an unknown parameter, got %v", err)
	}
}

func TestParseRejectsAdditionalBindingsParameter(t *testing.T) {
	err := Default().Parse("additional_bindings=ignore")
	if err == nil || !strings.Contains(err.Error(), "unknown parameter") {
		t.Fatalf("expected additional_bindings to be an unknown parameter, got %v", err)
	}
}

func TestParseRejectsEnumStyleParameter(t *testing.T) {
	err := Default().Parse("enum_style=const")
	if err == nil || !strings.Contains(err.Error(), "unknown parameter") {
		t.Fatalf("expected enum_style to be an unknown parameter, got %v", err)
	}
}

func TestParseRejectsEmptyFilesParameter(t *testing.T) {
	err := Default().Parse("empty_files=skip")
	if err == nil || !strings.Contains(err.Error(), "unknown parameter") {
		t.Fatalf("expected empty_files to be an unknown parameter, got %v", err)
	}
}

func TestParseRejectsOneofStyleParameter(t *testing.T) {
	err := Default().Parse("oneof_style=flat")
	if err == nil || !strings.Contains(err.Error(), "unknown parameter") {
		t.Fatalf("expected oneof_style to be an unknown parameter, got %v", err)
	}
}

func TestParseRejectsRepeatedParameter(t *testing.T) {
	err := Default().Parse("use_proto_names=true,use_proto_names=false")
	if err == nil || !strings.Contains(err.Error(), "given more than once") {
		t.Fatalf("expected a duplicate-parameter error, got %v", err)
	}
}

func TestParseResetsSeenBetweenCalls(t *testing.T) {
	o := Default()
	if err := o.Parse("use_proto_names=true"); err != nil {
		t.Fatalf("first Parse: %v", err)
	}
	if err := o.Parse("import_extension=.js"); err != nil {
		t.Fatalf("second Parse must not report the previous call's parameter: %v", err)
	}
	if o.UseProtoNames {
		t.Error("second Parse must reset UseProtoNames to the default")
	}
	if o.ImportExtension != ".js" {
		t.Errorf("ImportExtension = %q, want .js", o.ImportExtension)
	}
}

func TestParseResetsAllFieldsToDefaults(t *testing.T) {
	o := Default()
	if err := o.Parse("import_extension=.js,use_proto_names=true"); err != nil {
		t.Fatalf("first Parse: %v", err)
	}
	if err := o.Parse("import_extension=.mjs"); err != nil {
		t.Fatalf("second Parse: %v", err)
	}
	if o.UseProtoNames {
		t.Error("UseProtoNames = true, want default false from the second Parse")
	}
	if o.ImportExtension != ".mjs" {
		t.Errorf("ImportExtension = %q, want .mjs from the second Parse", o.ImportExtension)
	}
}

func TestParseFailureLeavesPreviousState(t *testing.T) {
	o := Default()
	if err := o.Parse("import_extension=.js,use_proto_names=true"); err != nil {
		t.Fatalf("first Parse: %v", err)
	}
	if err := o.Parse("use_proto_names=false,use_proto_names=maybe"); err == nil {
		t.Fatal("expected a parse error")
	}
	if o.ImportExtension != ".js" {
		t.Errorf("ImportExtension = %q, want the previous .js value", o.ImportExtension)
	}
	if !o.UseProtoNames {
		t.Error("UseProtoNames = false, failed Parse must not apply earlier parameters")
	}
}

func TestParseRejectsNestedNameSeparatorParameter(t *testing.T) {
	err := Default().Parse("nested_name_separator=$")
	if err == nil || !strings.Contains(err.Error(), "unknown parameter") {
		t.Fatalf("expected nested_name_separator to be an unknown parameter, got %v", err)
	}
}
