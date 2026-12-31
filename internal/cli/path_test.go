package cli

import (
	"runtime"
	"strings"
	"testing"
)

func TestPathEdit(t *testing.T) {
	const dir = `C:\Users\a\Programs\kadran`
	expand := func(s string) string { return strings.ReplaceAll(s, "%HOME%", `C:\Users\a`) }
	long := strings.Repeat(`C:\bir\klasor;`, 300) + `C:\son`
	for _, tc := range []struct{ raw, added, removed string }{
		{"", dir, ""},
		{`C:\x`, `C:\x;` + dir, `C:\x`},
		{`C:\x;`, `C:\x;` + dir, `C:\x;`},
		{`%SystemRoot%;C:\x`, `%SystemRoot%;C:\x;` + dir, `%SystemRoot%;C:\x`},
		{long, long + ";" + dir, long},
		// Zaten var: başka yazımla da.
		{`C:\x;` + dir + `;C:\y`, "", `C:\x;C:\y`},
		{strings.ToUpper(dir) + `\;C:\y`, "", `C:\y`},
		{`C:\x;;%HOME%\Programs\kadran`, "", `C:\x;`},
		{dir + "2", dir + "2;" + dir, dir + "2"},
	} {
		got, changed := addToPath(tc.raw, dir, expand)
		if want := tc.added; want == "" && (changed || got != tc.raw) || want != "" && (!changed || got != want) {
			t.Errorf("ekle %.60q: %.90q %v", tc.raw, got, changed)
		}
		if got, changed := removeFromPath(tc.raw, dir, expand); got != tc.removed || changed != (tc.raw != tc.removed) {
			t.Errorf("çıkar %.60q: %.90q %v", tc.raw, got, changed)
		}
	}
}

func TestPathUsage(t *testing.T) {
	for _, args := range [][]string{{"path"}, {"path", "list"}, {"path", "add", `C:\x`}} {
		c, _, _ := newTestCLI("")
		if code := c.run(t.Context(), args); code != ExitUsage {
			t.Errorf("%v: çıkış %d", args, code)
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	c, _, errOut := newTestCLI("")
	if code := c.run(t.Context(), []string{"path", "add"}); code != ExitError || !strings.Contains(errOut.String(), "only for Windows") {
		t.Errorf("çıkış %d: %s", code, errOut)
	}
}
