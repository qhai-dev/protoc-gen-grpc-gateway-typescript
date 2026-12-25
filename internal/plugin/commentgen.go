package plugin

import (
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// leadingComment returns the proto source comment attached to desc.
func leadingComment(desc protoreflect.Descriptor) string {
	return desc.ParentFile().SourceLocations().ByDescriptor(desc).LeadingComments
}

// jsdoc renders proto leading comments as a JSDoc block, one source line per
// output line. depth is the indentation level in two-space units.
func jsdoc(raw string, depth int) string {
	raw = strings.TrimRight(raw, "\n")
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	indent := strings.Repeat("  ", depth)
	var b strings.Builder
	b.WriteString(indent)
	b.WriteString("/**\n")
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, " \t")
		// A literal */ inside a comment would terminate the block early.
		line = strings.ReplaceAll(line, "*/", "*\\/")
		if line == "" {
			b.WriteString(indent)
			b.WriteString(" *\n")
			continue
		}
		b.WriteString(indent)
		b.WriteString(" * ")
		b.WriteString(strings.TrimPrefix(line, " "))
		b.WriteString("\n")
	}
	b.WriteString(indent)
	b.WriteString(" */")
	return b.String()
}
