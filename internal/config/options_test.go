package config

import (
	"strings"
	"testing"
)

func TestParseAppliesParametersAndMappings(t *testing.T) {
	o := Default()
	err := o.Parse("long_type=number,Mfoo.proto=@acme/foo;x,streaming=skip")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if o.LongType != LongTypeNumber {
		t.Errorf("LongType = %q", o.LongType)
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

func TestParseRejectsRepeatedParameter(t *testing.T) {
	err := Default().Parse("long_type=string,long_type=number")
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
	if err := o.Parse("long_type=number,Mfoo.proto=@acme/a"); err != nil {
		t.Fatalf("first Parse: %v", err)
	}
	if err := o.Parse("long_type=number"); err != nil {
		t.Fatalf("second Parse must not report the previous call's parameter: %v", err)
	}
	if _, ok := o.ModuleMap["foo.proto"]; ok {
		t.Errorf("second Parse must not keep the previous call's mapping: %v", o.ModuleMap)
	}
}

func TestParseResetsAllFieldsToDefaults(t *testing.T) {
	o := Default()
	if err := o.Parse("long_type=number,enum_style=enum,Mfoo.proto=@acme/a"); err != nil {
		t.Fatalf("first Parse: %v", err)
	}
	if err := o.Parse("streaming=skip"); err != nil {
		t.Fatalf("second Parse: %v", err)
	}
	if o.LongType != LongTypeString {
		t.Errorf("LongType = %q, want default string", o.LongType)
	}
	if o.EnumStyle != EnumStyleUnion {
		t.Errorf("EnumStyle = %q, want default union", o.EnumStyle)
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
	if err := o.Parse("long_type=number,Mfoo.proto=@acme/a"); err != nil {
		t.Fatalf("first Parse: %v", err)
	}
	if err := o.Parse("streaming=skip,strict_http=maybe"); err == nil {
		t.Fatal("expected a parse error")
	}
	if o.LongType != LongTypeNumber {
		t.Errorf("LongType = %q, want the previous number value", o.LongType)
	}
	if o.Streaming != StreamingGenerate {
		t.Errorf("Streaming = %q, failed Parse must not apply earlier parameters", o.Streaming)
	}
	if got := o.ModuleMap["foo.proto"]; got != "@acme/a" {
		t.Errorf("ModuleMap[foo.proto] = %q, want the previous mapping", got)
	}
}

func TestValidateRejectsNonIdentifierNestedSeparator(t *testing.T) {
	o := Default()
	o.NestedNameSeparator = "-"
	err := o.Validate()
	if err == nil || !strings.Contains(err.Error(), "identifier") {
		t.Fatalf("expected an identifier-character error, got %v", err)
	}
}
