package naming

import (
	"testing"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
)

func TestFieldName(t *testing.T) {
	cases := []struct{ proto, want string }{
		{"page_size", "pageSize"},
		{"user_id", "userId"},
		{"created_at", "createdAt"},
		{"title", "title"},
	}
	for _, c := range cases {
		if got := FieldName(config.Default(), c.proto); got != c.want {
			t.Errorf("FieldName(%q) = %q, want %q", c.proto, got, c.want)
		}
	}
}

func TestFieldNameUseProtoNames(t *testing.T) {
	o := config.Default()
	o.UseProtoNames = true

	if got := FieldName(o, "page_size"); got != "page_size" {
		t.Errorf("FieldName(page_size) = %q, want page_size", got)
	}
}
