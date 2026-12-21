package config

import (
	"strings"
	"testing"
)

func TestParseAppliesParametersAndMappings(t *testing.T) {
	o := Default()
	err := o.Parse("enum_style=const,Mfoo.proto=@acme/foo;x,streaming=skip")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if o.EnumStyle != EnumStyleConst {
		t.Errorf("EnumStyle = %q", o.EnumStyle)
	}
	if o.Streaming != StreamingSkip {
		t.Errorf("Streaming = %q", o.Streaming)
	}
	if got := o.ModuleMap["foo.proto"]; got != "@acme/foo" {
		t.Errorf("ModuleMap[foo.proto] = %q, want @acme/foo", got)
	}
	if err := o.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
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

func TestParseRejectsRepeatedParameter(t *testing.T) {
	err := Default().Parse("streaming=skip,streaming=error")
	if err == nil || !strings.Contains(err.Error(), "given more than once") {
		t.Fatalf("expected a duplicate-parameter error, got %v", err)
	}
}

func TestParseAllowsRepeatedModuleMapping(t *testing.T) {
	o := Default()
	if err := o.Parse("Mfoo.proto=@acme/a,Mfoo.proto=@acme/b"); err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := o.ModuleMap["foo.proto"]; got != "@acme/b" {
		t.Errorf("last M mapping must win, got %q", got)
	}
}

func TestParseResetsSeenBetweenCalls(t *testing.T) {
	o := Default()
	if err := o.Parse("enum_style=const,Mfoo.proto=@acme/a"); err != nil {
		t.Fatalf("first Parse: %v", err)
	}
	if err := o.Parse("enum_style=const"); err != nil {
		t.Fatalf("second Parse must not report the previous call's parameter: %v", err)
	}
	if _, ok := o.ModuleMap["foo.proto"]; ok {
		t.Errorf("second Parse must not keep the previous call's mapping: %v", o.ModuleMap)
	}
}

func TestParseResetsAllFieldsToDefaults(t *testing.T) {
	o := Default()
	if err := o.Parse("enum_style=enum,oneof_style=flat,Mfoo.proto=@acme/a"); err != nil {
		t.Fatalf("first Parse: %v", err)
	}
	if err := o.Parse("streaming=skip"); err != nil {
		t.Fatalf("second Parse: %v", err)
	}
	if o.EnumStyle != EnumStyleUnion {
		t.Errorf("EnumStyle = %q, want default union", o.EnumStyle)
	}
	if o.OneofStyle != OneofStyleUnion {
		t.Errorf("OneofStyle = %q, want default union", o.OneofStyle)
	}
	if o.Streaming != StreamingSkip {
		t.Errorf("Streaming = %q, want skip", o.Streaming)
	}
	if len(o.ModuleMap) != 0 {
		t.Errorf("ModuleMap = %v, want empty", o.ModuleMap)
	}
}

func TestParseFailureLeavesPreviousState(t *testing.T) {
	o := Default()
	if err := o.Parse("enum_style=enum,Mfoo.proto=@acme/a"); err != nil {
		t.Fatalf("first Parse: %v", err)
	}
	if err := o.Parse("streaming=skip,strict_http=maybe"); err == nil {
		t.Fatal("expected a parse error")
	}
	if o.EnumStyle != EnumStyleEnum {
		t.Errorf("EnumStyle = %q, want the previous enum value", o.EnumStyle)
	}
	if o.Streaming != StreamingGenerate {
		t.Errorf("Streaming = %q, failed Parse must not apply earlier parameters", o.Streaming)
	}
	if got := o.ModuleMap["foo.proto"]; got != "@acme/a" {
		t.Errorf("ModuleMap[foo.proto] = %q, want the previous mapping", got)
	}
}

func TestParseRejectsNestedNameSeparatorParameter(t *testing.T) {
	err := Default().Parse("nested_name_separator=$")
	if err == nil || !strings.Contains(err.Error(), "unknown parameter") {
		t.Fatalf("expected nested_name_separator to be an unknown parameter, got %v", err)
	}
}
