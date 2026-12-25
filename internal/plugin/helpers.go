package plugin

import "strings"

// isIdentifier reports whether s can be used as a bare TypeScript property or
// variable name without quoting.
func isIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_', r == '$':
		case i > 0 && r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}

// property declares a property name, quoting it when it is not a valid
// identifier.
func property(name string) string {
	if isIdentifier(name) {
		return name
	}
	return quote(name)
}

// quote renders a double-quoted TypeScript string literal.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// access renders the property accessor for name: `.name` when it is a valid
// identifier, `["name"]` otherwise.
func access(name string) string {
	if isIdentifier(name) {
		return "." + name
	}
	return "[" + quote(name) + "]"
}

// accessChain renders a property chain rooted at root. The first hop uses
// access and later hops use optional chaining, because every singular field in
// the generated types is optional unless bound to a path variable.
func accessChain(root string, hops []string) string {
	var b strings.Builder
	b.WriteString(root)
	for i, hop := range hops {
		if i == 0 {
			b.WriteString(access(hop))
			continue
		}
		b.WriteString("?.")
		if isIdentifier(hop) {
			b.WriteString(hop)
		} else {
			b.WriteByte('[')
			b.WriteString(quote(hop))
			b.WriteByte(']')
		}
	}
	return b.String()
}

// requiredAccessChain renders a property chain rooted at root using direct
// property access at every hop.
func requiredAccessChain(root string, hops []string) string {
	var b strings.Builder
	b.WriteString(root)
	for _, hop := range hops {
		b.WriteString(access(hop))
	}
	return b.String()
}

// escapeTemplate escapes backslashes, backticks and interpolation markers, so a
// literal path segment or map key cannot break out of a template string.
func escapeTemplate(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "`", "\\`")
	return strings.ReplaceAll(s, "${", "\\${")
}
