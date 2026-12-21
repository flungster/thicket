package space

import "testing"

func TestDeriveSlug(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, want string }{
		{"Homelab", "homelab"},
		{"My Cool Space!!", "my-cool-space"},
		{"  leading and trailing  ", "leading-and-trailing"},
		{"a -- b   c", "a-b-c"},
		{"Rack 42: VLAN plan", "rack-42-vlan-plan"},
		{"1234 numeric", "1234-numeric"},
		{"!!", "space"},
		{"", "space"},
		{"Café Notes", "caf-notes"},
		{"a", "a"},
	}
	for _, tt := range tests {
		if got := DeriveSlug(tt.name); got != tt.want {
			t.Errorf("DeriveSlug(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}

	long := DeriveSlug(string(make([]byte, 0)) + repeat("x", 100))
	if len(long) != 63 {
		t.Errorf("DeriveSlug truncates to 63 chars, got %d", len(long))
	}
}

func repeat(s string, n int) string {
	out := ""
	for range n {
		out += s
	}
	return out
}

func TestValidateSlug(t *testing.T) {
	t.Parallel()

	valid := []string{"a", "abc-123", "0", "a-b"}
	for _, slug := range valid {
		if err := validateSlug(slug); err != nil {
			t.Errorf("validateSlug(%q) = %v, want nil", slug, err)
		}
	}
	invalid := []string{"", "-lead", "Upper", "has space", "under_score", string(make([]byte, 64))}
	for _, slug := range invalid {
		if err := validateSlug(slug); err == nil {
			t.Errorf("validateSlug(%q) = nil, want error", slug)
		}
	}
}
