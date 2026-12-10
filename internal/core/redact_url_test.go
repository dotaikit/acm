package core

import (
	"reflect"
	"testing"
)

func TestRedactURLKeepsPublicPath(t *testing.T) {
	for _, fixture := range []struct{ input, want string }{
		{"https://relay.example:8443/api/v1", "https://relay.example:8443/api/v1"},
		{"https://relay.example:8443/api/v2", "https://relay.example:8443/api/v2"},
		{"https://user:fixture@relay.example:8443/api/v1?name=fixture#fixture", "https://relay.example:8443/api/v1?[redacted]"},
		{"https://relay.example/api/v2#fixture", "https://relay.example/api/v2?[redacted]"},
		{"https://relay.example/v1/bot12345:fixture-secret-path/status", "https://relay.example/v1/[redacted]/status"},
		{"https://relay.example/v1/%73k-fixture-secret/status", "https://relay.example/v1/[redacted]/status"},
		{"https://relay.example/v2/abcdefghJ12345678901/status", "https://relay.example/v2/[redacted]/status"},
		{"https://relay.example/v2/key-fixture-secret/token-fixture-secret", "https://relay.example/v2/[redacted]/[redacted]"},
		{"https://relay.example/v2/tokenFixtureMarker", "https://relay.example/v2/[redacted]"},
		{"https://relay.example/v2/open%20route/tokens", "https://relay.example/v2/open%20route/tokens"},
		{"https://relay.example/v2/encoded%2Fv1", "https://relay.example/v2/encoded%2Fv1"},
		{"https://relay.example/v2/encoded%2Fsk-fixture", "https://relay.example/v2/[redacted]"},
	} {
		if got := RedactURLs(fixture.input); got != fixture.want {
			t.Errorf("redaction of %q = %q, want %q", fixture.input, got, fixture.want)
		}
		if got := RedactURLs(fixture.want); got != fixture.want {
			t.Errorf("re-redaction of %q = %q", fixture.want, got)
		}
	}
}

func TestRedactJSONValuesPreservesCollidingKeys(t *testing.T) {
	const base = "https://relay.example/v1?[redacted]"
	value := []any{map[string]any{
		"https://second@relay.example/v1":    "second",
		"https://first@relay.example/v1":     "first",
		"https://relay.example/v1?token=old": "third",
		base:                                 nil,
		base + " (2)":                        "existing",
	}}
	want := []any{map[string]any{
		base:          nil,
		base + " (2)": "existing",
		base + " (3)": "first",
		base + " (4)": "third",
		base + " (5)": "second",
	}}
	if got := redactJSONValues(value); !reflect.DeepEqual(got, want) {
		t.Fatalf("redacted JSON = %#v, want %#v", got, want)
	}
}
