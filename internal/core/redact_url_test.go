package core

import (
	"reflect"
	"testing"
)

func TestLoopbackSchemaPathRejectsOpaqueSegments(t *testing.T) {
	for _, path := range []string{"/v1/opaque7/models", "/opaque7/schema.json", "/v1;opaque7/schema.json", "/v1%2Fopaque7/schema.json", "/api/v1/opaque.fixture"} {
		if err := ValidateSchemaSourceURL("http://127.0.0.1" + path); err == nil {
			t.Errorf("accepted credential-shaped path %q", path)
		}
	}
	if err := ValidateSchemaSourceURL("http://localhost./schema.json"); err == nil {
		t.Fatal("accepted a dotted localhost host")
	}
	for _, path := range []string{"/", "/schema.json", "/api/v1/schema.json"} {
		if err := ValidateSchemaSourceURL("http://127.0.0.1" + path); err != nil {
			t.Errorf("refused plain schema path %q: %v", path, err)
		}
	}
}

func TestRedactURLKeepsPublicPath(t *testing.T) {
	for _, fixture := range []struct{ input, want string }{
		{"https://relay.example:8443/api/v1", "https://relay.example:8443/api/v1"},
		{"https://relay.example:8443/api/v2", "https://relay.example:8443/api/v2"},
		{"https://user:fixture@relay.example:8443/api/v1?name=fixture#fixture", "https://relay.example:8443/api/v1?[redacted]"},
		{"https://relay.example/api/v2#fixture", "https://relay.example/api/v2?[redacted]"},
		{"https://relay.example/v1/bot12345:fixture-secret-path/status", "https://relay.example/v1/[redacted]/[redacted]"},
		{"https://relay.example/v1/%73k-fixture-secret/status", "https://relay.example/v1/[redacted]/[redacted]"},
		{"https://relay.example/v2/abcdefghJ12345678901/status", "https://relay.example/v2/[redacted]/[redacted]"},
		{"https://relay.example/v2/key-fixture-secret/token-fixture-secret", "https://relay.example/v2/[redacted]/[redacted]"},
		{"https://relay.example/v2/opaque7/models", "https://relay.example/v2/[redacted]/models"},
		{"https://relay.example/v2/tokenFixtureMarker", "https://relay.example/v2/[redacted]"},
		{"https://relay.example/v1/%61pi-key/models/responses", "https://relay.example/v1/[redacted]/[redacted]/responses"},
		{"https://relay.example/v2/open%20route/tokens", "https://relay.example/v2/[redacted]/[redacted]"},
		{"https://relay.example/v2/encoded%2Fv1", "https://relay.example/v2/[redacted]"},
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
		"https://second@relay.example/v1":    2,
		"https://first@relay.example/v1":     1,
		"https://relay.example/v1?token=old": 3,
		base:                                 nil,
		base + " (2)":                        0,
	}}
	want := []any{map[string]any{
		base:          nil,
		base + " (2)": 0,
		base + " (3)": 1,
		base + " (4)": 3,
		base + " (5)": 2,
	}}
	if got := redactJSONValues(value); !reflect.DeepEqual(got, want) {
		t.Fatalf("redacted JSON = %#v, want %#v", got, want)
	}
}
