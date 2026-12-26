package database

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// GraphTimeLayout is the single timestamp representation stored in Neo4j.
// Fixed-width UTC keeps Cypher range comparisons and ORDER BY correct.
const GraphTimeLayout = "2006-01-02T15:04:05.000000Z"

// FormatGraphTime normalizes a time for storage and comparison in Neo4j.
func FormatGraphTime(t time.Time) string {
	return t.UTC().Format(GraphTimeLayout)
}

// ParseGraphTime reads the canonical representation, with RFC3339 as a
// fallback for data written by other tools. Missing or invalid values become
// the zero time.
func ParseGraphTime(value any) time.Time {
	text, ok := value.(string)
	if !ok || text == "" {
		return time.Time{}
	}
	if parsed, err := time.Parse(GraphTimeLayout, text); err == nil {
		return parsed
	}
	if parsed, err := time.Parse(time.RFC3339Nano, text); err == nil {
		return parsed
	}
	return time.Time{}
}

// GraphValueString reads a string property.
func GraphValueString(value any) string {
	text, _ := value.(string)
	return text
}

// GraphValueBool reads a boolean property.
func GraphValueBool(value any) bool {
	flag, _ := value.(bool)
	return flag
}

// GraphValueInt reads an integer property from the driver's int64 value.
func GraphValueInt(value any) int {
	switch typed := value.(type) {
	case int64:
		return int(typed)
	case int:
		return typed
	case float64:
		return int(typed)
	default:
		return 0
	}
}

// GraphValueBytes reads a base64-encoded binary property.
func GraphValueBytes(value any) ([]byte, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return nil, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return nil, fmt.Errorf("decode binary graph property: %w", err)
	}
	return decoded, nil
}

// GraphTimeOrNil formats an optional time for a nullable Neo4j property.
func GraphTimeOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return FormatGraphTime(*t)
}

// GraphTimePtr reads a nullable time property.
func GraphTimePtr(value any) *time.Time {
	if value == nil {
		return nil
	}
	text, ok := value.(string)
	if !ok || text == "" {
		return nil
	}
	parsed := ParseGraphTime(text)
	if parsed.IsZero() {
		return nil
	}
	return &parsed
}

// GraphCanonicalJSON produces stable JSON matching the migration script's
// canonical_json function for map/slice values.
func GraphCanonicalJSON(value any) (string, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buffer.String(), "\n"), nil
}

// GraphRowKey returns the stable node key used by the PostgreSQL-to-Neo4j
// migration, for example users:["u1"] or a composite primary key.
func GraphRowKey(table string, primaryKeyValues ...any) string {
	encoded, err := GraphCanonicalJSON(primaryKeyValues)
	if err != nil {
		// Keys are built from scalar identifiers; keep a deterministic fallback
		// so a bad value cannot panic at runtime.
		encoded = fmt.Sprintf("%v", primaryKeyValues)
	}
	return table + ":" + encoded
}

// GraphRowProperties builds the metadata and data properties for a row node.
// Null values are omitted because Neo4j does not store null properties. The
// migration-only _hash field is deliberately not added to runtime writes.
func GraphRowProperties(table string, primaryKeyColumns []string, data map[string]any) (map[string]any, error) {
	if len(primaryKeyColumns) == 0 {
		return nil, fmt.Errorf("table %s has no primary key columns", table)
	}
	values := make([]any, 0, len(primaryKeyColumns))
	primaryKey := make(map[string]any, len(primaryKeyColumns))
	for _, column := range primaryKeyColumns {
		value, ok := data[column]
		if !ok || value == nil {
			return nil, fmt.Errorf("table %s is missing primary key column %s", table, column)
		}
		values = append(values, value)
		primaryKey[column] = value
	}
	primaryKeyJSON, err := GraphCanonicalJSON(primaryKey)
	if err != nil {
		return nil, fmt.Errorf("encode primary key for %s: %w", table, err)
	}
	properties := make(map[string]any, len(data)+4)
	for key, value := range data {
		if value == nil {
			continue
		}
		properties[key] = value
	}
	properties["_key"] = GraphRowKey(table, values...)
	properties["_table"] = table
	properties["_pk"] = primaryKeyJSON
	return properties, nil
}
