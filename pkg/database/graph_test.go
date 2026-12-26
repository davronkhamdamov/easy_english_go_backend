package database

import (
	"testing"
	"time"
)

func TestFormatAndParseGraphTimeUsesFixedWidthUTC(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*60*60)
	input := time.Date(2026, 12, 25, 16, 18, 0, 123456000, zone)

	if got, want := FormatGraphTime(input), "2026-12-25T11:18:00.123456Z"; got != want {
		t.Fatalf("FormatGraphTime() = %q, want %q", got, want)
	}
	if got := ParseGraphTime("2026-12-25T11:18:00.123456Z"); !got.Equal(input) {
		t.Fatalf("ParseGraphTime() = %v, want %v", got, input)
	}
	if got := ParseGraphTime("2026-12-25T11:18:00Z"); !got.Equal(input.Truncate(time.Second)) {
		t.Fatalf("ParseGraphTime(RFC3339 fallback) = %v", got)
	}
	if got := ParseGraphTime(nil); !got.IsZero() {
		t.Fatalf("ParseGraphTime(nil) = %v, want zero time", got)
	}
}

func TestGraphRowKeyMatchesMigrationFormat(t *testing.T) {
	if got, want := GraphRowKey("users", "u1"), `users:["u1"]`; got != want {
		t.Fatalf("GraphRowKey() = %q, want %q", got, want)
	}
	composite := GraphRowKey("device_token_registrations", "u1", "token-1")
	if want := `device_token_registrations:["u1","token-1"]`; composite != want {
		t.Fatalf("GraphRowKey(composite) = %q, want %q", composite, want)
	}
}

func TestGraphRowPropertiesBuildsMetadataAndOmitsNulls(t *testing.T) {
	data := map[string]any{
		"id":         "u1",
		"email":      "a&b@example.com",
		"is_active":  true,
		"bio":        "",
		"avatar_key": nil,
	}
	props, err := GraphRowProperties("users", []string{"id"}, data)
	if err != nil {
		t.Fatalf("GraphRowProperties() error = %v", err)
	}
	if got, want := props["_key"], `users:["u1"]`; got != want {
		t.Fatalf("_key = %v, want %q", got, want)
	}
	if got, want := props["_table"], "users"; got != want {
		t.Fatalf("_table = %v, want %q", got, want)
	}
	if got, want := props["_pk"], `{"id":"u1"}`; got != want {
		t.Fatalf("_pk = %v, want %q", got, want)
	}
	if _, exists := props["avatar_key"]; exists {
		t.Fatalf("null property should be omitted: %#v", props)
	}
	if _, exists := props["_hash"]; exists {
		t.Fatalf("runtime writes must not create a migration-only _hash: %#v", props)
	}
	if got := props["email"]; got != "a&b@example.com" {
		t.Fatalf("email = %v, want unescaped HTML characters", got)
	}
}

func TestGraphRowPropertiesRequiresPrimaryKey(t *testing.T) {
	if _, err := GraphRowProperties("users", []string{"id"}, map[string]any{"email": "missing@example.com"}); err == nil {
		t.Fatal("GraphRowProperties() with missing primary key should fail")
	}
	if _, err := GraphRowProperties("users", nil, map[string]any{"id": "u1"}); err == nil {
		t.Fatal("GraphRowProperties() without primary key columns should fail")
	}
}

func TestGraphValueConversions(t *testing.T) {
	if got := GraphValueInt(int64(7)); got != 7 {
		t.Fatalf("GraphValueInt(int64) = %d, want 7", got)
	}
	if got := GraphValueString("value"); got != "value" {
		t.Fatalf("GraphValueString() = %q", got)
	}
	if !GraphValueBool(true) {
		t.Fatal("GraphValueBool(true) = false")
	}
	decoded, err := GraphValueBytes("YWJj")
	if err != nil || string(decoded) != "abc" {
		t.Fatalf("GraphValueBytes() = %q, %v", decoded, err)
	}
	if _, err := GraphValueBytes("not base64!"); err == nil {
		t.Fatal("GraphValueBytes() should reject invalid base64")
	}
	when := time.Date(2026, 1, 2, 3, 4, 5, 6000, time.UTC)
	if got := GraphTimeOrNil(&when); got != "2026-01-02T03:04:05.000006Z" {
		t.Fatalf("GraphTimeOrNil() = %v", got)
	}
	if got := GraphTimePtr("2026-01-02T03:04:05.000006Z"); got == nil || !got.Equal(when) {
		t.Fatalf("GraphTimePtr() = %v", got)
	}
	if GraphTimeOrNil(nil) != nil || GraphTimePtr(nil) != nil {
		t.Fatal("nil time should stay nil")
	}
}

func TestNeo4jConfigRequiresConnectionSettings(t *testing.T) {
	t.Setenv("NEO4J_URI", "")
	t.Setenv("NEO4J_USERNAME", "")
	t.Setenv("NEO4J_PASSWORD", "")
	cfg := DefaultNeo4jConfig()
	if cfg.Enabled() {
		t.Fatal("Neo4j should be disabled without NEO4J_URI")
	}
	cfg.URI = "neo4j+s://example.databases.neo4j.io"
	cfg.Username = "neo4j"
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate() should require NEO4J_PASSWORD")
	}
	cfg.Password = "secret"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}
