package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ── `kadran path add|remove` (K-212) ──────────────────────────────────
//
// Kurulum sihirbazı bu programın klasörünü kullanıcının Path'ine bununla ekler:
// NSIS'in metinleri 1024 karakterle sınırlı, uzun bir Path'i keserek geri yazardı.

const pathUsage = "usage: kadran path add|remove"

func (c *cli) runPath(_ context.Context, args []string) int {
	if len(args) == 0 {
		return c.usageError("%s", pathUsage)
	}
	if args[0] != "add" && args[0] != "remove" {
		return c.usageError("unknown path subcommand %q — add or remove", args[0])
	}
	fs := c.newFlagSet("path " + args[0])
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 0 {
		return c.argCountError("%s", pathUsage)
	}
	exe, err := os.Executable()
	if err != nil {
		return c.fail(fmt.Errorf("path: %w", err))
	}
	dir := filepath.Dir(exe)
	edit, done, already := addToPath, "added %s to your user Path; open a new terminal to use it\n", "%s is already in your user Path\n"
	if args[0] == "remove" {
		edit, done, already = removeFromPath, "removed %s from your user Path\n", "%s is not in your user Path\n"
	}
	changed, err := editUserPath(func(raw string) (string, bool) { return edit(raw, dir, expandPath) })
	if err != nil {
		return c.fail(fmt.Errorf("path: %w", err))
	}
	if !changed {
		done = already
	}
	fmt.Fprintf(c.stdout, done, dir)
	return ExitOK
}

// sameDir, Windows'taki gibi büyük/küçük harfe ve sondaki ters bölüye bakmaz.
// item %DEĞİŞKEN% taşıyabilir.
func sameDir(item, dir string, expand func(string) string) bool {
	return item != "" && strings.EqualFold(strings.TrimRight(expand(item), `\`), strings.TrimRight(dir, `\`))
}

func addToPath(raw, dir string, expand func(string) string) (string, bool) {
	for _, item := range strings.Split(raw, ";") {
		if sameDir(item, dir, expand) {
			return raw, false
		}
	}
	if raw = strings.TrimRight(raw, ";"); raw != "" {
		raw += ";"
	}
	return raw + dir, true
}

// removeFromPath, öteki girdilere (boş olanlara da) dokunmaz.
func removeFromPath(raw, dir string, expand func(string) string) (string, bool) {
	items := strings.Split(raw, ";")
	kept := make([]string, 0, len(items))
	for _, item := range items {
		if !sameDir(item, dir, expand) {
			kept = append(kept, item)
		}
	}
	return strings.Join(kept, ";"), len(kept) != len(items)
}
