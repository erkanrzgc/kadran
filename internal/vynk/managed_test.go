package vynk

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCurrentVersion(t *testing.T) {
	root := t.TempDir()
	if Current("") != "" || Current(root) != "" {
		t.Error("boş dizin kurulu sayıldı")
	}
	if err := SetCurrent(root, "1.1.0"); err != nil {
		t.Fatal(err)
	}
	if got := Current(root); got != "" {
		t.Errorf("programı olmayan sürüm: %q", got)
	}
	if err := os.MkdirAll(filepath.Join(root, "1.1.0"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Command(root, "1.1.0"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Current(root); got != "1.1.0" {
		t.Errorf("%q", got)
	}
	for _, bad := range []string{"../1.1.0", "1.1", "1.1.0\nx", "v1.1.0", "01.1.0"} {
		if SetCurrent(root, bad) == nil {
			t.Errorf("%q yazıldı", bad)
		}
		if err := os.WriteFile(filepath.Join(root, currentFile), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := Current(root); got != "" {
			t.Errorf("%q okundu", bad)
		}
	}
	for range 2 { // olmayanı silmek hata değildir
		if err := SetCurrent(root, ""); err != nil {
			t.Error(err)
		}
	}
}

// Kadran'ın kurduğu kopya PATH'tekinden önce gelir ve kasası kendi yerindedir.
func TestManagedCopyComesFirst(t *testing.T) {
	if runtime.GOOS != "windows" {
		if ManagedRoot() != "" || ManagedData() != "" {
			t.Error("Windows dışında kurulum dizini var")
		}
		return
	}
	install(t, `{"running":true}`, 0)
	if _, env, err := locate(); err != nil || env != nil {
		t.Errorf("PATH'teki: %v, %v", env, err)
	}
	root := ManagedRoot()
	out := filepath.Join(t.TempDir(), "dir.txt")
	if err := os.MkdirAll(filepath.Join(root, "1.1.0"), 0o700); err != nil {
		t.Fatal(err)
	}
	body := "@echo off\r\n>\"" + out + "\" echo %VYNK_DATA_DIR%\r\necho {\"running\":false}\r\n"
	if err := os.WriteFile(Command(root, "1.1.0"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetCurrent(root, "1.1.0"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VYNK_DATA_DIR", `C:\baska`)
	if got := CurrentState(t.Context()); got != StateStopped {
		t.Errorf("durum %s", got)
	}
	raw, err := os.ReadFile(out)
	if err != nil || string(raw) != ManagedData()+"\r\n" {
		t.Errorf("veri dizini %q, %v", raw, err)
	}
	if !Installed() {
		t.Error("kurulu sayılmadı")
	}
}
