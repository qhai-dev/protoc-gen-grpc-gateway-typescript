package generator

import (
	"testing"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/model"
	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/plan"
)

// TestUnknownEnumIsAnError is the §4.1 regression guard: a failed lookup used to
// render as `null`, then as `unknown`; both are valid but wrong types.
func TestUnknownEnumIsAnError(t *testing.T) {
	r := NewRenderer(config.Default(), &plan.FilePlan{}, nil)
	if got, err := r.enum(nil); err == nil {
		t.Fatalf("enum(nil) = %q, want an error", got)
	}
}

// TestUnresolvedTypeIsAnError keeps the renderer from widening a broken model to
// `unknown`.
func TestUnresolvedTypeIsAnError(t *testing.T) {
	r := NewRenderer(config.Default(), &plan.FilePlan{}, nil)
	if got, err := r.Base(nil); err == nil {
		t.Fatalf("Base(nil) = %q, want an error", got)
	}
	if got, err := r.Base(&model.Type{}); err == nil {
		t.Fatalf("Base(zero type) = %q, want an error", got)
	}
}

// TestNullValueEnumRendersAsNull keeps the documented NullValue mapping while
// the lookup-failure case above stops sharing it.
func TestNullValueEnumRendersAsNull(t *testing.T) {
	r := NewRenderer(config.Default(), &plan.FilePlan{}, nil)
	e := &model.Enum{FullName: "google.protobuf.NullValue", TSName: "NullValue"}
	got, err := r.enum(e)
	if err != nil {
		t.Fatalf("enum(NullValue): %v", err)
	}
	if got != "null" {
		t.Errorf("enum(NullValue) = %q, want null", got)
	}
}
