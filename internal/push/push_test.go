package push

import "testing"

func TestContactFor(t *testing.T) {
	cases := []struct{ name, from, baseURL, want string }{
		{"bare address", "ops@example.com", "https://gse.example.com", "ops@example.com"},
		{"display name stripped", "GSE <ops@example.com>", "", "ops@example.com"},
		{"no mail configured", "", "https://gse.example.com", "https://gse.example.com"},
		{"plain http is not a valid contact", "", "http://localhost:8080", ""},
	}
	for _, c := range cases {
		if got := ContactFor(c.from, c.baseURL); got != c.want {
			t.Errorf("%s: ContactFor(%q, %q) = %q, want %q", c.name, c.from, c.baseURL, got, c.want)
		}
	}
}
