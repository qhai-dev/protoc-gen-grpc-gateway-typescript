package naming

import "testing"

func TestFieldName(t *testing.T) {
	cases := []struct{ proto, want string }{
		{"page_size", "pageSize"},
		{"user_id", "userId"},
		{"created_at", "createdAt"},
		{"title", "title"},
	}
	for _, c := range cases {
		if got := FieldName(c.proto); got != c.want {
			t.Errorf("FieldName(%q) = %q, want %q", c.proto, got, c.want)
		}
	}
}
