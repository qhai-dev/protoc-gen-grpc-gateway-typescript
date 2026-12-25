package httprule

import (
	"fmt"
	"slices"
	"strings"
)

// FieldPath is a dotted proto field path using proto field names.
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
