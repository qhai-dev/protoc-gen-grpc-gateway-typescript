package httprule

import (
	"slices"
	"testing"
)

func TestParseTemplateSimple(t *testing.T) {
	tmpl, err := ParseTemplate("/v1/users/{id}")
	if err != nil {
		t.Fatalf("ParseTemplate: %v", err)
	}
	if len(tmpl.Segments) != 3 {
		t.Fatalf("segments = %d, want 3", len(tmpl.Segments))
	}
	if tmpl.Segments[0].Kind != LiteralSeg || tmpl.Segments[0].Literal != "v1" ||
		tmpl.Segments[1].Kind != LiteralSeg || tmpl.Segments[1].Literal != "users" {
		t.Errorf("first two segments = %+v", tmpl.Segments[:2])
	}
	v := tmpl.Segments[2].Variable
	if tmpl.Segments[2].Kind != VariableSeg || v == nil {
		t.Fatalf("last segment should be a variable, got %+v", tmpl.Segments[2])
	}
	if got := v.FieldPath.String(); got != "id" {
		t.Errorf("field path = %q", got)
	}
	// "{id}" is canonicalized to the pattern "*".
	if len(v.Pattern) != 1 || v.Pattern[0].Kind != WildcardSeg || !v.IsSingleSegment() {
		t.Errorf("bare {id} pattern = %+v, want single wildcard", v.Pattern)
	}
}

func TestParseTemplateSubTemplates(t *testing.T) {
	tmpl, err := ParseTemplate("/v1/{name=shippers/*}/{path=**}:activate")
	if err != nil {
		t.Fatalf("ParseTemplate: %v", err)
	}
	vars := tmpl.Variables()
	if len(vars) != 2 {
		t.Fatalf("variables = %d, want 2", len(vars))
	}
	want0 := []Segment{{Kind: LiteralSeg, Literal: "shippers"}, {Kind: WildcardSeg}}
	if !slices.Equal(vars[0].Pattern, want0) {
		t.Errorf("vars[0].Pattern = %+v, want %+v", vars[0].Pattern, want0)
	}
	if vars[0].IsSingleSegment() {
		t.Error("shippers/* spans multiple segments")
	}
	want1 := []Segment{{Kind: DeepWildcardSeg}}
	if !slices.Equal(vars[1].Pattern, want1) {
		t.Errorf("vars[1].Pattern = %+v, want %+v", vars[1].Pattern, want1)
	}
	if vars[1].IsSingleSegment() {
		t.Error("** must not be single-segment")
	}
}

// TestParseTemplateOfficialCompatibility mirrors grpc-gateway's SplitTemplate
// acceptance cases (internal/httprule/parse_test.go) so client URLs agree with
// the routes the gateway actually registers.
func TestParseTemplateOfficialCompatibility(t *testing.T) {
	cases := []struct {
		in     string
		lits   []string // literal text per segment, empty for variables/wildcards
		fields []string // field path per variable, "" otherwise
		verb   string
	}{
		{
			in: "/",
		},
		{
			in:   "/:verb",
			verb: "verb",
		},
		{
			in:   "/v1/a:b:verb",
			lits: []string{"v1", "a:b"},
			verb: "verb",
		},
		{
			// Verbs may themselves contain colons.
			in:     "/v1/{name}:b:c",
			lits:   []string{"v1", ""},
			fields: []string{"", "name"},
			verb:   "b:c",
		},
		{
			in:     "/v1/{name}:bla:baa",
			lits:   []string{"v1", ""},
			fields: []string{"", "name"},
			verb:   "bla:baa",
		},
		{
			in:   "/v1/*/**",
			lits: []string{"v1", "", ""},
		},
		{
			in:     "/v1/{name}/{parent.name=projects/*/topics/**}:verb:with:colons",
			lits:   []string{"v1", "", ""},
			fields: []string{"", "name", "parent.name"},
			verb:   "verb:with:colons",
		},
	}

	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			tmpl, err := ParseTemplate(tc.in)
			if err != nil {
				t.Fatalf("ParseTemplate(%q) error: %v", tc.in, err)
			}
			if tmpl.Verb != tc.verb {
				t.Errorf("verb = %q, want %q", tmpl.Verb, tc.verb)
			}
			if len(tmpl.Segments) != len(tc.lits) {
				t.Fatalf("segments = %d, want %d (%+v)", len(tmpl.Segments), len(tc.lits), tmpl.Segments)
			}
			for i, seg := range tmpl.Segments {
				field := ""
				if i < len(tc.fields) {
					field = tc.fields[i]
				}
				if field != "" {
					if seg.Kind != VariableSeg || seg.Variable == nil || seg.Variable.FieldPath.String() != field {
						t.Errorf("segment %d = %+v, want variable %q", i, seg, field)
					}
					continue
				}
				if seg.Kind == VariableSeg || seg.Variable != nil {
					t.Errorf("segment %d = %+v, want non-variable", i, seg)
				}
				if seg.Literal != tc.lits[i] {
					t.Errorf("segment %d literal = %q, want %q", i, seg.Literal, tc.lits[i])
				}
			}
		})
	}
}

func TestParseTemplateErrors(t *testing.T) {
	for _, in := range []string{
		"",          // empty
		"v1/users",  // no leading slash
		"/v1/",      // trailing slash after literal
		"/v1/:verb", // empty path before verb
		"/v1/{id",   // unbalanced brace
		"/v1/id}",   // unbalanced brace
		"/v1/{}",    // empty field path
		"/v1/{id}:", // empty verb
		"/v1/{a=}x", // empty sub-template
		"/v1/{a=}",  // empty sub-template at end

		// Identifiers must follow proto syntax.
		"/v1/{1abc}",
		"/v1/{a.b-c}",
		"/v1/{a..b}",

		// Variables must not nest inside variables.
		"/v1/{a=shippers/{b}}",
		"/v1/{a={b}}",

		// Literals and verbs must consist of RFC 3986 pchar characters.
		"/v1/a b",
		"/v1/中文",
		"/v1/%ZZ",
		"/v1/%A",
		`/v1/a\b`,
		"/v1/`id`",
		"/v1/{id}:ver b",
	} {
		if _, err := ParseTemplate(in); err == nil {
			t.Errorf("ParseTemplate(%q) succeeded, want an error", in)
		}
	}
}

func TestParseTemplateRejectsPrefixVariables(t *testing.T) {
	// grpc-gateway rejects templates where one bound field is a prefix of
	// another: /v1/{a}/{a.b} would be ambiguous.
	if _, err := ParseTemplate("/v1/{user}/{user.id}"); err == nil {
		t.Error("expected an error for overlapping path variables")
	}
}

func TestParseFieldPath(t *testing.T) {
	p, err := ParseFieldPath("user.profile.name")
	if err != nil {
		t.Fatalf("ParseFieldPath: %v", err)
	}
	if p.String() != "user.profile.name" {
		t.Errorf("path = %q", p)
	}

	for _, in := range []string{"user..name", ".name", "name."} {
		if _, err := ParseFieldPath(in); err == nil {
			t.Errorf("ParseFieldPath(%q) succeeded, want an error", in)
		}
	}

	root, err := ParseFieldPath("*")
	if err != nil {
		t.Fatalf("ParseFieldPath(*): %v", err)
	}
	if !root.IsRoot() {
		t.Error("* must be the root path")
	}
}

func TestFieldPathHasPrefix(t *testing.T) {
	cases := []struct {
		path, prefix string
		want         bool
	}{
		{"user", "user", true},
		{"user.name", "user", true},
		{"user.profile.name", "user", true},
		{"user", "user.name", false},
		{"username", "user", false},
		{"a.b", "a.c", false},
	}
	for _, c := range cases {
		p, _ := ParseFieldPath(c.path)
		prefix, _ := ParseFieldPath(c.prefix)
		if got := p.HasPrefix(prefix); got != c.want {
			t.Errorf("(%q).HasPrefix(%q) = %v, want %v", c.path, c.prefix, got, c.want)
		}
	}
}
