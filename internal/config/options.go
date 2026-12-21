// Package config owns every generator parameter. One Options value is parsed,
// validated and consumed by the plugin, naming, model and generator; no other
// package keeps a second copy of a parameter.
package config

import (
	"fmt"
	"strings"
)

// Options are all protoc plugin parameters.
type Options struct {
	// Contract parameters: names and import specifiers of generated files.
	ImportExtension string
	UseProtoNames   bool

	seen map[string]bool
}

// Default returns the documented defaults.
func Default() *Options {
	return &Options{
		seen: map[string]bool{},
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
		if err := o.Set(name, value); err != nil {
			return err
		}
	}
	return nil
}

// Set applies one parameter and rejects unknown names and repeated
// non-repeatable parameters.
func (o *Options) Set(name, value string) error {
	if o.seen == nil {
		o.seen = map[string]bool{}
	}
	if o.seen[name] {
		// protoc and buf concatenate flags from buf.gen.yaml, so a repeated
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
	default:
		return fmt.Errorf("unknown parameter %q", name)
	}
	o.seen[name] = true
	return nil
}

// Validate rejects unsupported values.
func (o *Options) Validate() error {
	if o.ImportExtension != "" && !strings.HasPrefix(o.ImportExtension, ".") {
		return fmt.Errorf("import_extension %q must start with %q", o.ImportExtension, ".")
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
