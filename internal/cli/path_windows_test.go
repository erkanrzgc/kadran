package cli

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestPathCommandKeepsTheValueKind(t *testing.T) {
	const name = `Software\KadranPathTest`
	t.Setenv("KADRAN_PATH_KEY", `HKCU:\`+name)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, name, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = k.Close()
		_ = registry.DeleteKey(registry.CURRENT_USER, name)
	})
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(exe)
	run := func(verb string) {
		t.Helper()
		c, _, errOut := newTestCLI("")
		if code := c.run(t.Context(), []string{"path", verb}); code != ExitOK {
			t.Fatalf("%s: çıkış %d: %s", verb, code, errOut)
		}
	}
	check := func(want string, kind uint32) {
		t.Helper()
		if got, gotKind, err := k.GetStringValue("Path"); err != nil || got != want || gotKind != kind {
			t.Fatalf("Path %q (tür %d, %v), beklenen %q (tür %d)", got, gotKind, err, want, kind)
		}
	}
	run("add")
	check(dir, registry.EXPAND_SZ)
	for kind, set := range map[uint32]func(string, string) error{registry.SZ: k.SetStringValue, registry.EXPAND_SZ: k.SetExpandStringValue} {
		if err := set("Path", `%SystemRoot%\x;C:\y`); err != nil {
			t.Fatal(err)
		}
		run("add")
		run("add")
		check(`%SystemRoot%\x;C:\y;`+dir, kind)
		run("remove")
		check(`%SystemRoot%\x;C:\y`, kind)
	}
}
