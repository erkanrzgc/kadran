package localsecret

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLoadDelete(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "secrets")}
	if _, ok, err := s.Load("cloudflare"); ok || err != nil {
		t.Fatalf("kaydedilmemiş değer: ok=%v err=%v", ok, err)
	}
	if err := s.Save("cloudflare", []byte("gizli-deger")); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.Load("cloudflare")
	if err != nil || !ok || string(got) != "gizli-deger" {
		t.Fatalf("okunan %q ok=%v err=%v", got, ok, err)
	}
	raw, err := os.ReadFile(filepath.Join(s.Dir, "cloudflare"))
	if err != nil {
		t.Fatal(err)
	}
	if Protected == bytes.Contains(raw, []byte("gizli-deger")) {
		t.Errorf("Protected=%v ama dosya %q", Protected, raw)
	}
	if left, _ := filepath.Glob(filepath.Join(s.Dir, ".secret-*")); len(left) != 0 {
		t.Errorf("geçici dosya kaldı: %v", left)
	}
	for range 2 {
		if err := s.Delete("cloudflare"); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, _ := s.Load("cloudflare"); ok {
		t.Error("silinen değer duruyor")
	}
}

func TestRejectsBadNamesAndDamagedFiles(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	for _, name := range []string{"", "../x", "a/b", "A", "x.y"} {
		if err := s.Save(name, []byte("x")); err == nil {
			t.Errorf("%q kabul edildi", name)
		}
	}
	if err := s.Save("bos", nil); err == nil {
		t.Error("boş değer kabul edildi")
	}
	if !Protected {
		return
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "bozuk"), []byte("mühürlü değil"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Load("bozuk"); ok || err == nil {
		t.Errorf("bozuk dosya: ok=%v err=%v", ok, err)
	}
}
