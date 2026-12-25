package httprule

import (
	"errors"
	"fmt"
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
// URL segment: a single "*" or literal.
func (v *Variable) IsSingleSegment() bool {
	return len(v.Pattern) == 1 && v.Pattern[0].Kind != DeepWildcardSeg
}

// Validate rejects templates the gateway itself would reject.
func (t *Template) Validate() error {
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

// BoundPaths returns the field paths bound by the template's variables, in path
// order. These fields are excluded from query parameters, together with all
// their descendants.
func (t *Template) BoundPaths() []FieldPath {
	vars := t.Variables()
	out := make([]FieldPath, 0, len(vars))
	for _, v := range vars {
		out = append(out, v.FieldPath)
	}
	return out
}

// ParseTemplate parses an HTTP path template.
//
// Grammar (google/api/http.proto):
//
//	Template = "/" Segments [ Verb ] ;
//	Segments = Segment { "/" Segment } ;
//	Segment  = "*" | "**" | LITERAL | Variable ;
//	Variable = "{" FieldPath [ "=" Segments ] "}" ;
//	FieldPath = IDENT { "." IDENT } ;
//	Verb     = ":" LITERAL ;
//
// Tokenizing and parsing mirror grpc-gateway's internal/httprule.Parse, so the
// client accepts the templates the gateway registers and rejects the same
// malformed ones.
func ParseTemplate(tmpl string) (*Template, error) {
	if tmpl == "" {
		return nil, fmt.Errorf("empty path template")
	}
	if !strings.HasPrefix(tmpl, "/") {
		return nil, fmt.Errorf("path template %q must start with %q", tmpl, "/")
	}
	tokens, verb := tokenize(tmpl[1:])
	// grpc-gateway silently drops a trailing colon with an empty verb; reject it
	// so a typo such as "/v1/{id}:" is not emitted as "/v1/{id}".
	if verb == "" && strings.HasSuffix(tmpl, ":") {
		return nil, fmt.Errorf("path template %q has an empty verb", tmpl)
	}
	p := parser{tokens: tokens}
	segs, err := p.topLevelSegments()
	if err != nil {
		return nil, fmt.Errorf("path template %q: %w", tmpl, err)
	}
	if err := expectPChars(verb); err != nil {
		return nil, fmt.Errorf("path template %q: invalid verb %q: %w", tmpl, verb, err)
	}
	t := &Template{Segments: segs, Verb: verb, Raw: tmpl}
	if err := t.Validate(); err != nil {
		return nil, err
	}
	return t, nil
}

// tokenize splits the template body (without the leading "/") into tokens and
// extracts the trailing verb. The state machine tracks whether the cursor is
// between segments, inside a variable field path, or inside a variable's
// sub-template, so "/" inside braces does not start a new token.
func tokenize(path string) (tokens []string, verb string) {
	if path == "" {
		return []string{eof}, ""
	}

	const (
		init = iota
		field
		nested
	)
	st := init
	for path != "" {
		var idx int
		switch st {
		case init:
			idx = strings.IndexAny(path, "/{")
		case field:
			idx = strings.IndexAny(path, ".=}")
		case nested:
			idx = strings.IndexAny(path, "/}")
		}
		if idx < 0 {
			tokens = append(tokens, path)
			break
		}
		switch r := path[idx]; r {
		case '/', '.':
		case '{':
			st = field
		case '=':
			st = nested
		case '}':
			st = init
		}
		if idx == 0 {
			tokens = append(tokens, path[idx:idx+1])
		} else {
			tokens = append(tokens, path[:idx], path[idx:idx+1])
		}
		path = path[idx+1:]
	}

	// If the final segment is a variable followed by a colon, everything after
	// that colon is the verb, even when it contains colons. Otherwise the verb
	// starts at the last colon, so "/v1/a:b:verb" keeps "a:b" as a literal.
	l := len(tokens)
	penultimateIsEndVar := l >= 2 && tokens[l-2] == "}"
	t := tokens[l-1]
	var idx int
	if penultimateIsEndVar {
		idx = strings.Index(t, ":")
	} else {
		idx = strings.LastIndex(t, ":")
	}
	if idx == 0 {
		tokens, verb = tokens[:l-1], t[1:]
	} else if idx > 0 {
		tokens[l-1], verb = t[:idx], t[idx+1:]
	}
	tokens = append(tokens, eof)
	return tokens, verb
}

// A termType is a type of terminal symbols. Punctuation tokens ("/", "*", "**",
// ".", "=", "{", "}") are used directly as their own term type.
type termType string

const (
	typeIdent   = termType("ident")
	typeLiteral = termType("literal")
	typeEOF     = termType("$")
)

// eof is the terminal symbol which always appears at the end of the token
// sequence.
const eof = "\u0000"

// parser is a recursive-descent parser for the template grammar.
type parser struct {
	tokens   []string
	accepted []string
}

// topLevelSegments parses the whole token sequence. The root template "/" has
// no segments.
func (p *parser) topLevelSegments() ([]Segment, error) {
	if _, err := p.accept(typeEOF); err == nil {
		return nil, nil
	}
	segs, err := p.segments()
	if err != nil {
		return nil, err
	}
	if _, err := p.accept(typeEOF); err != nil {
		return nil, fmt.Errorf("unexpected token %q after segments %q", p.tokens[0], strings.Join(p.accepted, ""))
	}
	return segs, nil
}

func (p *parser) segments() ([]Segment, error) {
	s, err := p.segment()
	if err != nil {
		return nil, err
	}
	segs := []Segment{s}
	for {
		if _, err := p.accept("/"); err != nil {
			return segs, nil
		}
		s, err := p.segment()
		if err != nil {
			return segs, err
		}
		segs = append(segs, s)
	}
}

func (p *parser) segment() (Segment, error) {
	if _, err := p.accept("*"); err == nil {
		return Segment{Kind: WildcardSeg}, nil
	}
	if _, err := p.accept("**"); err == nil {
		return Segment{Kind: DeepWildcardSeg}, nil
	}
	lit, litErr := p.accept(typeLiteral)
	if litErr == nil {
		return Segment{Kind: LiteralSeg, Literal: lit}, nil
	}
	v, varErr := p.variable()
	if varErr == nil {
		return Segment{Kind: VariableSeg, Variable: v}, nil
	}
	// A token that cannot start a variable is a malformed literal; report the
	// literal error because it names the offending character, e.g. the
	// backslash in "/v1/a\b".
	if p.tokens[0] != "{" {
		return Segment{}, fmt.Errorf("invalid path segment %q: %w", p.tokens[0], litErr)
	}
	return Segment{}, fmt.Errorf("invalid variable: %w", varErr)
}

func (p *parser) variable() (*Variable, error) {
	if _, err := p.accept("{"); err != nil {
		return nil, err
	}
	path, err := p.fieldPath()
	if err != nil {
		return nil, err
	}
	var pattern []Segment
	if _, err := p.accept("="); err == nil {
		pattern, err = p.segments()
		if err != nil {
			return nil, fmt.Errorf("invalid segment in variable %q: %w", path, err)
		}
	} else {
		pattern = []Segment{{Kind: WildcardSeg}}
	}
	if _, err := p.accept("}"); err != nil {
		return nil, fmt.Errorf("unterminated variable %q", path)
	}
	return &Variable{FieldPath: FieldPath(strings.Split(path, ".")), Pattern: pattern}, nil
}

func (p *parser) fieldPath() (string, error) {
	c, err := p.accept(typeIdent)
	if err != nil {
		return "", err
	}
	components := []string{c}
	for {
		if _, err := p.accept("."); err != nil {
			return strings.Join(components, "."), nil
		}
		c, err := p.accept(typeIdent)
		if err != nil {
			return "", fmt.Errorf("invalid field path component: %w", err)
		}
		components = append(components, c)
	}
}

// accept consumes the next token if it matches term and returns it. On a
// mismatch no token is consumed.
func (p *parser) accept(term termType) (string, error) {
	t := p.tokens[0]
	switch term {
	case "/", "*", "**", ".", "=", "{", "}":
		if t != string(term) {
			return "", fmt.Errorf("expected %q but got %q", term, t)
		}
	case typeEOF:
		if t != eof {
			return "", fmt.Errorf("expected end of template but got %q", t)
		}
	case typeIdent:
		if err := expectIdent(t); err != nil {
			return "", err
		}
	case typeLiteral:
		if err := expectPChars(t); err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("unknown term type %q", term)
	}
	p.tokens = p.tokens[1:]
	p.accepted = append(p.accepted, t)
	return t, nil
}

// expectPChars reports whether t consists only of RFC 3986 pchar characters:
//
//	pchar       = unreserved / pct-encoded / sub-delims / ":" / "@"
//	unreserved  = ALPHA / DIGIT / "-" / "." / "_" / "~"
//	sub-delims  = "!" / "$" / "&" / "'" / "(" / ")" / "*" / "+" / "," / ";" / "="
//	pct-encoded = "%" HEXDIG HEXDIG
func expectPChars(t string) error {
	const (
		init = iota
		pct1
		pct2
	)
	st := init
	for _, r := range t {
		if st != init {
			if !isHexDigit(r) {
				return fmt.Errorf("invalid hex digit %c(%U)", r, r)
			}
			if st == pct1 {
				st = pct2
			} else {
				st = init
			}
			continue
		}
		switch {
		case 'A' <= r && r <= 'Z':
			continue
		case 'a' <= r && r <= 'z':
			continue
		case '0' <= r && r <= '9':
			continue
		}
		switch r {
		case '-', '.', '_', '~': // unreserved
		case '!', '$', '&', '\'', '(', ')', '*', '+', ',', ';', '=': // sub-delims
		case ':', '@': // rest of pchar
		case '%':
			st = pct1
		default:
			return fmt.Errorf("invalid character in path segment: %q(%U)", r, r)
		}
	}
	if st != init {
		return fmt.Errorf("incomplete percent-encoding in %q", t)
	}
	return nil
}

// expectIdent reports whether ident is a valid proto identifier:
// [[:alpha:]_][[:alnum:]_]*.
func expectIdent(ident string) error {
	if ident == "" {
		return errors.New("empty identifier")
	}
	for pos, r := range ident {
		switch {
		case '0' <= r && r <= '9':
			if pos == 0 {
				return fmt.Errorf("identifier starting with digit: %s", ident)
			}
		case 'A' <= r && r <= 'Z':
		case 'a' <= r && r <= 'z':
		case r == '_':
		default:
			return fmt.Errorf("invalid character %q(%U) in identifier: %s", r, r, ident)
		}
	}
	return nil
}

func isHexDigit(r rune) bool {
	switch {
	case '0' <= r && r <= '9':
		return true
	case 'A' <= r && r <= 'F':
		return true
	case 'a' <= r && r <= 'f':
		return true
	}
	return false
}
