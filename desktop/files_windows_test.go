package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadLimited(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.json")
	if err := os.WriteFile(path, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	if body, err := readLimited(path, 5); err != nil || string(body) != "12345" {
		t.Errorf("%q %v", body, err)
	}
	if _, err := readLimited(path, 4); err == nil {
		t.Error("büyük dosya okundu")
	}
}
