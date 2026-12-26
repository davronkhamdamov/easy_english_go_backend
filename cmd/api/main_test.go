package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnvFilePreservesExplicitEmptyValue(t *testing.T) {
	t.Setenv("REDIS_ADDR", "")
	t.Setenv("EASY_ENGLISH_TEST_UNSET", "")
	if err := os.Unsetenv("EASY_ENGLISH_TEST_UNSET"); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("REDIS_ADDR=localhost:6379\nEASY_ENGLISH_TEST_UNSET=loaded\n"), 0600); err != nil {
		t.Fatal(err)
	}
	loadEnvFile(path)

	if value := os.Getenv("REDIS_ADDR"); value != "" {
		t.Fatalf("REDIS_ADDR = %q, want an empty value", value)
	}
	if value := os.Getenv("EASY_ENGLISH_TEST_UNSET"); value != "loaded" {
		t.Fatalf("EASY_ENGLISH_TEST_UNSET = %q, want loaded", value)
	}
}
