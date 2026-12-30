package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/erkanrzgc/kadran/internal/catalog"
)

func TestWriteServices(t *testing.T) {
	dir := t.TempDir()
	for _, s := range catalog.Services() {
		if err := write(s.Recipe(), dir); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "services", s.Name, "Dockerfile"))
		if err != nil || string(raw) != (catalog.App{ID: "test", Parts: []catalog.Part{s.Part}}).Files()["test/part-"+s.Name+".Dockerfile"] {
			t.Fatalf("%s: %v", s.Name, err)
		}
	}
}
