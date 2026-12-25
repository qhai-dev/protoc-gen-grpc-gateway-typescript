package httprule

import "testing"

func TestParseTemplate(t *testing.T) {
	tpl, err := ParseTemplate("/v1/users/{user.id}/labels/{name=projects/*}:batchGet")
	if err != nil {
		t.Fatalf("ParseTemplate: %v", err)
	}
	if tpl.Verb != "batchGet" {
		t.Errorf("Verb = %q, want batchGet", tpl.Verb)
	}
	vars := tpl.Variables()
	if got := len(vars); got != 2 {
		t.Fatalf("Variables = %d, want 2", got)
	}
	if got := vars[0].FieldPath.String(); got != "user.id" {
		t.Errorf("first variable = %q, want user.id", got)
	}
	if got := vars[1].FieldPath.String(); got != "name" {
		t.Errorf("second variable = %q, want name", got)
	}
	if vars[1].IsSingleSegment() {
		t.Errorf("pattern variable must be multi-segment")
	}
	if got := len(tpl.BoundPaths()); got != 2 {
		t.Errorf("BoundPaths = %d, want 2", got)
	}
}

func TestParseTemplateRejectsPrefixVariables(t *testing.T) {
	if _, err := ParseTemplate("/v1/{user}/{user.id}"); err == nil {
		t.Fatal("expected error when one bound path is a prefix of another")
	}
}

func TestParseFieldPath(t *testing.T) {
	p, err := ParseFieldPath("user.profile.name")
	if err != nil {
		t.Fatalf("ParseFieldPath: %v", err)
	}
	if p.String() != "user.profile.name" || p.Empty() || p.IsRoot() {
		t.Errorf("unexpected field path %q", p.String())
	}
	if !p.HasPrefix(FieldPath{"user", "profile"}) {
		t.Errorf("HasPrefix(user.profile) = false")
	}
	if p.HasPrefix(FieldPath{"user", "other"}) {
		t.Errorf("HasPrefix(user.other) = true")
	}
	root, err := ParseFieldPath("*")
	if err != nil || !root.IsRoot() {
		t.Errorf("ParseFieldPath(*) = %v, %v", root, err)
	}
	if _, err := ParseFieldPath("a..b"); err == nil {
		t.Error("expected error for empty path segment")
	}
}
