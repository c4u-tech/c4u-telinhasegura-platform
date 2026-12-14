package httpapi

import "testing"

func TestResolveVersionParsing(t *testing.T) {
	cases := []struct {
		name, build, env string
		set              bool
		want             string
	}{
		{"a key that only ends in service.version", "b", "my.service.version=x", true, "b"},
		{"whitespace around key and value", "b", " service.version = x ", true, "x"},
		{"a value containing =", "b", "service.version=a=b", true, "a=b"},
		{"the first non-empty repeat wins", "b", "service.version=,service.version=1,service.version=2", true, "1"},
		{"no build and no env", "", "", false, "dev"},
		{"no build and an empty env", "", "", true, "dev"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := resolveVersion(c.build, func(k string) (string, bool) {
				if k != "OTEL_RESOURCE_ATTRIBUTES" {
					t.Fatalf("looked up %q", k)
				}
				return c.env, c.set
			})
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}
