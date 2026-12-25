package model

import (
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/httprule"
)

// Service is one proto service.
type Service struct {
	Name    string
	Comment string
	Methods []*Method
}

// Method is one RPC.
type Method struct {
	Name    string
	Comment string
	Input   *Message
	Output  *Message

	Streaming       bool
	ClientStreaming bool
	ServerStreaming bool

	// Bindings holds every HTTP binding that will be generated. It is empty when
	// SkipReason is set.
	Bindings []*Binding

	// SkipReason is non-empty when the method is intentionally not generated.
	SkipReason string
}

// Binding is one HTTP binding of a method.
type Binding struct {
	HTTPMethod string
	Template   *httprule.Template
	// Body is the request field sent as the HTTP body. Empty means no body.
	Body httprule.FieldPath
	// BodyAll is true for body: "*".
	BodyAll bool
	// BodyAccess is the resolved access chain for a non-root body.
	BodyAccess *Access
	// ResponseBody is the response field the gateway writes as the body.
	ResponseBody httprule.FieldPath
	// ResponseBodyAccess is its resolved access chain from the response message.
	ResponseBodyAccess *Access
	// Segments is the parsed path template with every variable resolved to a
	// PathVariable. Rendering the URL walks this list; there is no lookup back
	// from template text to the resolved model.
	Segments []BindingSegment
	// PathVariables are the resolved template variables, in path order.
	PathVariables []*PathVariable
	QueryFields   []*QueryField
	// SkippedQueryFields are request leaves the gateway cannot read from the
	// query string. They stay in the model so rendering can surface them.
	SkippedQueryFields []*SkippedQueryField
}

// BindingSegment is one path segment: either a literal or a resolved variable.
type BindingSegment struct {
	// Literal is the fixed text of a literal segment; empty when Variable is set.
	Literal string
	// Variable is the resolved variable of this segment, or nil for a literal.
	Variable *PathVariable
}

// PathVariable is one path template variable with its access chain resolved.
type PathVariable struct {
	FieldPath httprule.FieldPath
	Access    *Access
	// Required reports whether every field in Access is emitted as a required
	// TypeScript property, so rendering can use direct property access.
	Required bool
	// Literal is the fixed text of a variable whose sub-template has no wildcard,
	// e.g. {name=shippers}. Empty for an ordinary variable, whose value comes from
	// the request.
	Literal string
}

// SkippedQueryField is one request leaf that cannot be sent as a query
// parameter, with the reason the gateway cannot parse it.
type SkippedQueryField struct {
	Path   string
	Reason string
}

// QueryField is one leaf field collected for query parameter encoding.
type QueryField struct {
	Access *Access
	// Key is the query parameter name, in the emitted field names.
	Key string
	// Leaf is the resolved type of the leaf field.
	Leaf       *Type
	IsRepeated bool
	IsMap      bool
}
