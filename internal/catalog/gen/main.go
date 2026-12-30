// gen, `catalog` dalının ağacını tariflerle eşitler (K-192).
//
//	go run ./internal/catalog/gen write <checkout>   dosyaları dala yazar
//	go run ./internal/catalog/gen pin   <checkout>   daldaki commit'i tariflere yazar
//	go run ./internal/catalog/gen check <checkout>   sabitlenen commit'lerin içeriğini doğrular
//
// Sıra: write, dalda commit, pin. Deponun kökünden çalıştırılır.
package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/erkanrzgc/kadran/internal/catalog"
)

const recipes = "internal/catalog/apps"

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: go run ./internal/catalog/gen write|pin|check <catalog branch checkout>")
		os.Exit(2)
	}
	step, ok := map[string]func(catalog.App, string) error{"write": write, "pin": pin, "check": check}[os.Args[1]]
	if !ok {
		fmt.Fprintf(os.Stderr, "catalog: unknown step %q\n", os.Args[1])
		os.Exit(2)
	}
	failed := false
	apps := catalog.All()
	for _, s := range catalog.Services() {
		apps = append(apps, s.Recipe())
	}
	for _, app := range apps {
		if err := step(app, os.Args[2]); err != nil {
			fmt.Fprintf(os.Stderr, "catalog: %s: %v\n", app.ID, err)
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
}

// write, tarifin klasörünü baştan yazar: artık üretilmeyen bir dosya kalmaz.
func write(app catalog.App, dir string) error {
	if err := os.RemoveAll(filepath.Join(dir, app.ID)); err != nil { //nolint:gosec // kimlik katalog testinden geçti
		return err
	}
	for name, body := range app.Files() {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // herkese açık dal
			return err
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil { //nolint:gosec // herkese açık dal
			return err
		}
	}
	return nil
}

var commitLine = regexp.MustCompile(`"commit": "[0-9a-f]*"`)

func pin(app catalog.App, dir string) error {
	commit, err := git(dir, "log", "-1", "--format=%H", "--", app.ID)
	if err != nil {
		return err
	}
	path := filepath.Join(recipes, app.ID+".json")
	if strings.HasPrefix(app.ID, "services/") {
		path = filepath.Join("internal/catalog", app.ID+".json")
	}
	raw, err := os.ReadFile(path) //nolint:gosec // deponun kendi dosyası
	if err != nil {
		return err
	}
	if len(commitLine.FindAll(raw, -1)) != 1 {
		return fmt.Errorf("%s has no single commit line", path)
	}
	pinned := commitLine.ReplaceAll(raw, fmt.Appendf(nil, `"commit": "%s"`, bytes.TrimSpace(commit)))
	return os.WriteFile(path, pinned, 0o644) //nolint:gosec // deponun kendi dosyası
}

func check(app catalog.App, dir string) error {
	listed, err := git(dir, "ls-tree", "-r", "--name-only", app.Commit, app.ID+"/")
	if err != nil {
		return err
	}
	files := app.Files()
	if got := len(strings.Fields(string(listed))); got != len(files) {
		return fmt.Errorf("commit %s has %d files, the recipe makes %d", app.Commit, got, len(files))
	}
	for name, want := range files {
		got, err := git(dir, "show", app.Commit+":"+name)
		if err != nil {
			return err
		}
		if string(got) != want {
			return fmt.Errorf("commit %s has a different %s", app.Commit, name)
		}
	}
	_, err = git(dir, "merge-base", "--is-ancestor", app.Commit, "HEAD")
	return err
}

func git(dir string, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(context.Background(), "git", append([]string{"-C", dir}, args...)...).Output() //nolint:gosec // elle çalışan araç
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return out, nil
}
