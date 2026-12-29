package registry_test

import (
	"testing"

	"github.com/erkanrzgc/kadran/internal/imageref"
	"github.com/erkanrzgc/kadran/internal/registry/registrytest"
)

// Aynı etiketin iki işlemcideki imajı farklı kullanıcıyla çalışabilir.
func TestInspectReadsTheServersArchitecture(t *testing.T) {
	c, _ := registrytest.Multi(t, `{"User":"1000"}`, `{"User":"2000"}`)
	ref, err := imageref.Parse("ghcr.io/ben/web:1")
	if err != nil {
		t.Fatal(err)
	}
	for arch, user := range map[string]string{"x86_64": "1000", "amd64": "1000", "aarch64": "2000", "arm64": "2000"} {
		if img, err := c.Inspect(t.Context(), ref, arch); err != nil || img.User != user {
			t.Errorf("%s: %+v %v", arch, img, err)
		}
	}
}
