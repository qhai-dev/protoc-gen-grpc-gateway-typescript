// Package httprule parses google.api.http templates and decides which request
// fields go into the URL path, which into the query string and which into the
// body. The semantics follow grpc-gateway's runtime, most importantly
// runtime.PopulateQueryParameters.
package httprule

import (
	"fmt"
	"slices"
	"strings"
)

// Template is a parsed HTTP path template such as /v1/users/{id} or
// /v1/{name=shippers/*}:activate.
type Template struct {
	// Segments are the path segments in order. The root template "/" has none.
	Segments []Segment
	// Verb is the trailing ":verb" suffix, without the colon.
	Verb string
	// Raw is the original template text.
	Raw string
}

// SegmentKind is the kind of a path template segment.
type SegmentKind uint8

const (
	// LiteralSeg is a fixed path segment such as "users".
	LiteralSeg SegmentKind = iota
	// WildcardSeg is "*", matching exactly one URL segment.
	WildcardSeg
	// DeepWildcardSeg is "**", matching any number of URL segments.
	DeepWildcardSeg
	// VariableSeg binds a request field; Variable is set.
	VariableSeg
)

// Segment is one element of a path template. Only LiteralSeg sets Literal and
// only VariableSeg sets Variable.
type Segment struct {
	Kind     SegmentKind
	Literal  string
	Variable *Variable
}

// Variable is a field binding inside a path template. Pattern is the
// sub-template after "=", e.g. shippers/* for {name=shippers/*}; a bare {id}
// has the canonical pattern "*".
type Variable struct {
	FieldPath FieldPath
	Pattern   []Segment
}

// IsSingleSegment reports whether the variable's pattern occupies exactly one
// URL segment: a single "*" or literal. It is false for "**" and for any
// multi-segment pattern.
func (v *Variable) IsSingleSegment() bool {
	return len(v.Pattern) == 1 && v.Pattern[0].Kind != DeepWildcardSeg
}

// FieldPath is a dotted proto field path, using proto field names.
type FieldPath []string

// String renders the path in dotted form.
func (p FieldPath) String() string { return strings.Join(p, ".") }

// Empty reports whether the path has no segments.
func (p FieldPath) Empty() bool { return len(p) == 0 }

// IsRoot reports whether the path is the whole request, i.e. body: "*".
func (p FieldPath) IsRoot() bool { return len(p) == 1 && p[0] == "*" }

// HasPrefix reports whether p starts with prefix, i.e. p is prefix or a
// descendant of it.
func (p FieldPath) HasPrefix(prefix FieldPath) bool {
	if len(prefix) > len(p) {
		return false
	}
	for i, s := range prefix {
		if p[i] != s {
			return false
		}
	}
	return true
}

// ParseFieldPath parses "user.profile" into its segments.
func ParseFieldPath(s string) (FieldPath, error) {
	if s == "" {
		return nil, nil
	}
	if s == "*" {
		return FieldPath{"*"}, nil
	}
	parts := strings.Split(s, ".")
	if slices.Contains(parts, "") {
		return nil, fmt.Errorf("invalid field path %q: empty segment", s)
	}
	return FieldPath(parts), nil
}

// Validate rejects templates the gateway itself would reject, including after
// field paths have been canonicalized to proto names.
func (t *Template) Validate() error { return t.validate() }

// validate rejects templates the gateway itself would reject.
func (t *Template) validate() error {
	vars := t.Variables()
	for i, a := range vars {
		for j, b := range vars {
			if i == j {
				continue
			}
			if a.FieldPath.HasPrefix(b.FieldPath) || b.FieldPath.HasPrefix(a.FieldPath) {
				return fmt.Errorf(
					"path template %q binds %q and %q: neither may be a prefix of the other",
					t.Raw, a.FieldPath, b.FieldPath,
				)
			}
		}
	}
	return nil
}

// Variables returns every variable in the template, in path order.
func (t *Template) Variables() []*Variable {
	var out []*Variable
	for _, s := range t.Segments {
		if s.Kind == VariableSeg && s.Variable != nil {
			out = append(out, s.Variable)
		}
	}
	return out
}
