package model

import "google.golang.org/protobuf/reflect/protoreflect"

// retainReachable marks the declarations reachable from generated HTTP methods
// and drops everything else from the output. Roots are the input message of each
// generated method and its response type (the response_body leaf when one is set,
// otherwise the output message). Unannotated, skipped and client-only streaming
// methods have no bindings and therefore contribute no roots; their messages
// disappear unless something reachable still references them.
//
// Traversal is global across the request so a message in another generated proto
// that an HTTP method imports stays available in that file too.
func (b *Builder) retainReachable() {
	// A proto with no services is a shared type module: other generated files
	// may import its declarations, so it keeps every type. Files that declare
	// services are pruned to the graph reachable from generated HTTP methods.
	for _, f := range b.model.Files {
		if len(f.Services) == 0 {
			continue
		}
		f.retainedMessages = map[protoreflect.FullName]bool{}
		f.retainedEnums = map[protoreflect.FullName]bool{}
	}

	r := &retainer{
		b:        b,
		messages: map[protoreflect.FullName]bool{},
		enums:    map[protoreflect.FullName]bool{},
	}
	// Every declaration in an unpruned file is emitted, so its references must
	// keep their targets in service files alive too. Seed those declarations
	// before walking HTTP roots; traversal visits fields once per declaration.
	for _, f := range b.model.Files {
		if len(f.Services) == 0 {
			r.retainAllFile(f)
		}
	}
	for _, f := range b.model.Files {
		for _, svc := range f.Services {
			for _, m := range svc.Methods {
				if len(m.Bindings) == 0 {
					continue
				}
				r.message(m.Input)
				for _, binding := range m.Bindings {
					if binding.ResponseBodyAccess != nil {
						r.typ(binding.ResponseBodyAccess.Type)
						continue
					}
					r.message(m.Output)
				}
			}
		}
	}
}

// retainAllFile marks every declaration in an unpruned file reachable, including
// nested declarations that no field references, and walks their fields so
// cross-file references from those declarations are retained in their targets.
func (r *retainer) retainAllFile(f *File) {
	for _, e := range f.Enums {
		r.enum(e)
	}
	var walk func([]*Message)
	walk = func(msgs []*Message) {
		for _, m := range msgs {
			r.message(m)
			for _, e := range m.Enums {
				r.enum(e)
			}
			walk(m.Messages)
		}
	}
	walk(f.Messages)
}

type retainer struct {
	b        *Builder
	messages map[protoreflect.FullName]bool
	enums    map[protoreflect.FullName]bool
}

func (r *retainer) message(m *Message) {
	if m == nil || m.WKT != WKTNone || m.FullName == "" {
		return
	}
	if r.messages[m.FullName] {
		return
	}
	r.messages[m.FullName] = true
	if m.File != nil && r.b.generated[m.File] && m.File.retainedMessages != nil {
		m.File.retainedMessages[m.FullName] = true
	}
	for _, f := range m.Fields {
		r.typ(f.Type)
	}
}

func (r *retainer) enum(e *Enum) {
	if e == nil || IsNullValue(e.FullName) {
		return
	}
	if r.enums[e.FullName] {
		return
	}
	r.enums[e.FullName] = true
	if e.File != nil && r.b.generated[e.File] && e.File.retainedEnums != nil {
		e.File.retainedEnums[e.FullName] = true
	}
}

func (r *retainer) typ(t *Type) {
	if t == nil || t.WKT != WKTNone {
		return
	}
	switch t.Kind {
	case KindMap:
		r.typ(t.MapValue)
	case KindEnum:
		r.enum(t.Enum)
	case KindMessage:
		r.message(t.Message)
	}
}
