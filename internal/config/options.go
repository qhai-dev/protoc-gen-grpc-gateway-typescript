// Package config owns every generator parameter. One Options value is parsed,
// validated and consumed by the plugin, naming, model and generator; no other
// package keeps a second copy of a parameter.
package config

import (
	"fmt"
	"strings"
	"unicode"
)

// EmptyFilesMode decides whether an empty proto still produces a file.
type EmptyFilesMode string

const (
	EmptyFilesEmit EmptyFilesMode = "emit"
	EmptyFilesSkip EmptyFilesMode = "skip"
)

// LongTypeMode decides how 64-bit integers are typed.
type LongTypeMode string

const (
	LongTypeString LongTypeMode = "string"
	LongTypeNumber LongTypeMode = "number"
)

// EnumStyleMode decides how enums are rendered.
type EnumStyleMode string

const (
	EnumStyleUnion EnumStyleMode = "union"
	EnumStyleConst EnumStyleMode = "const"
	EnumStyleEnum  EnumStyleMode = "enum"
)

// OneofStyleMode decides how oneofs are rendered.
type OneofStyleMode string

const (
	OneofStyleUnion OneofStyleMode = "union"
	OneofStyleFlat  OneofStyleMode = "flat"
)

// AdditionalBindingsMode decides whether extra bindings become methods.
type AdditionalBindingsMode string

const (
	AdditionalBindingsMethods AdditionalBindingsMode = "methods"
	AdditionalBindingsIgnore  AdditionalBindingsMode = "ignore"
)

// StreamingMode decides how streaming RPCs are handled.
type StreamingMode string

const (
	StreamingGenerate StreamingMode = "generate"
	StreamingSkip     StreamingMode = "skip"
	StreamingError    StreamingMode = "error"
)

// Options are all protoc plugin parameters, contract and rendering together.
type Options struct {
	// Contract parameters: names and import specifiers of generated files.
	ImportExtension     string
	UseProtoNames       bool
	EmptyFiles          EmptyFilesMode
	LongType            LongTypeMode
	NestedNameSeparator string
	ModuleMap           map[string]string

	// Rendering parameters: shape of the emitted TypeScript.
	EnumStyle          EnumStyleMode
	OneofStyle         OneofStyleMode
	EmitComment        bool
	AdditionalBindings AdditionalBindingsMode
	StrictHTTP         bool
	Streaming          StreamingMode

	seen map[string]bool
}

// Default returns the documented defaults.
func Default() *Options {
	return &Options{
		EmptyFiles:          EmptyFilesEmit,
		LongType:            LongTypeString,
		NestedNameSeparator: "_",
		ModuleMap:           map[string]string{},
		EnumStyle:           EnumStyleUnion,
		OneofStyle:          OneofStyleUnion,
		EmitComment:         true,
		AdditionalBindings:  AdditionalBindingsMethods,
		Streaming:           StreamingGenerate,
		seen:                map[string]bool{},
	}
}

// Parse applies one raw protoc parameter string to o in a single pass. It is
// the plugin boundary: after Parse and Validate, every consumer reads the
// typed fields without re-interpreting strings. Parsing starts from the
// defaults and commits only on success, so a reused Options never keeps values
// from an earlier request or from a rejected parameter string.
func (o *Options) Parse(parameter string) error {
	next := Default()
	if err := next.apply(parameter); err != nil {
		return err
	}
	*o = *next
	return nil
}

func (o *Options) apply(parameter string) error {
	for _, item := range strings.Split(parameter, ",") {
		if item == "" {
			continue
		}
		name, value, _ := strings.Cut(item, "=")
		if len(name) > 1 && name[0] == 'M' {
			if err := o.setModule(name[1:], value); err != nil {
				return err
			}
			continue
		}
		if err := o.Set(name, value); err != nil {
			return err
		}
	}
	return nil
}

// Set applies one non-module parameter and rejects unknown names and repeated
// non-repeatable parameters.
func (o *Options) Set(name, value string) error {
	if o.seen == nil {
		o.seen = map[string]bool{}
	}
	if o.seen[name] {
		// protogen concatenates flags from buf.gen.yaml, so a repeated
		// non-repeatable parameter is a configuration mistake worth reporting.
		return fmt.Errorf("parameter %q given more than once", name)
	}

	switch name {
	case "import_extension":
		o.ImportExtension = value
	case "use_proto_names":
		b, err := parseBool(value)
		if err != nil {
			return fmt.Errorf("use_proto_names: %w", err)
		}
		o.UseProtoNames = b
	case "empty_files":
		o.EmptyFiles = EmptyFilesMode(value)
	case "long_type":
		o.LongType = LongTypeMode(value)
	case "nested_name_separator":
		o.NestedNameSeparator = value
	case "enum_style":
		o.EnumStyle = EnumStyleMode(value)
	case "oneof_style":
		o.OneofStyle = OneofStyleMode(value)
	case "emit_comments":
		b, err := parseBool(value)
		if err != nil {
			return fmt.Errorf("emit_comments: %w", err)
		}
		o.EmitComment = b
	case "additional_bindings":
		o.AdditionalBindings = AdditionalBindingsMode(value)
	case "strict_http":
		b, err := parseBool(value)
		if err != nil {
			return fmt.Errorf("strict_http: %w", err)
		}
		o.StrictHTTP = b
	case "streaming":
		o.Streaming = StreamingMode(value)
	default:
		return fmt.Errorf("unknown parameter %q", name)
	}
	o.seen[name] = true
	return nil
}

// setModule records one M<proto>=<module> mapping. M is repeatable, so the same
// proto may be mapped twice; the last value wins, matching protoc-gen-go.
func (o *Options) setModule(protoPath, value string) error {
	// protoc-gen-go allows "module;package-name"; a TypeScript module
	// specifier has no package-name part, so it is dropped.
	module, _, _ := strings.Cut(value, ";")
	if module == "" {
		return fmt.Errorf("M%s: module path must not be empty", protoPath)
	}
	if o.ModuleMap == nil {
		o.ModuleMap = map[string]string{}
	}
	o.ModuleMap[protoPath] = module
	return nil
}

// Validate rejects unsupported values and combinations.
func (o *Options) Validate() error {
	if o.ImportExtension != "" && !strings.HasPrefix(o.ImportExtension, ".") {
		return fmt.Errorf("import_extension %q must start with %q", o.ImportExtension, ".")
	}
	switch o.EmptyFiles {
	case EmptyFilesEmit, EmptyFilesSkip:
	default:
		return fmt.Errorf("empty_files must be emit or skip, got %q", string(o.EmptyFiles))
	}
	switch o.LongType {
	case LongTypeString, LongTypeNumber:
	default:
		return fmt.Errorf("long_type must be string or number, got %q", string(o.LongType))
	}
	if o.NestedNameSeparator == "" {
		return fmt.Errorf("nested_name_separator must not be empty")
	}
	for _, r := range o.NestedNameSeparator {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '$' {
			return fmt.Errorf(
				"nested_name_separator %q must contain only identifier characters",
				o.NestedNameSeparator,
			)
		}
	}

	switch o.EnumStyle {
	case EnumStyleUnion, EnumStyleConst, EnumStyleEnum:
	default:
		return fmt.Errorf("enum_style must be union, const or enum, got %q", string(o.EnumStyle))
	}
	switch o.OneofStyle {
	case OneofStyleUnion, OneofStyleFlat:
	default:
		return fmt.Errorf("oneof_style must be union or flat, got %q", string(o.OneofStyle))
	}
	switch o.AdditionalBindings {
	case AdditionalBindingsMethods, AdditionalBindingsIgnore:
	default:
		return fmt.Errorf("additional_bindings must be methods or ignore, got %q", string(o.AdditionalBindings))
	}
	switch o.Streaming {
	case StreamingGenerate, StreamingSkip, StreamingError:
	default:
		return fmt.Errorf("streaming must be generate, skip or error, got %q", string(o.Streaming))
	}
	return nil
}

func parseBool(value string) (bool, error) {
	switch strings.ToLower(value) {
	case "true", "1", "yes":
		return true, nil
	case "false", "0", "no":
		return false, nil
	}
	return false, fmt.Errorf("expected true or false, got %q", value)
}
