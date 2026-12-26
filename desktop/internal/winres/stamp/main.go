// stamp, sürüm bilgisi taşıyan .syso'yu yazar (scripts/dist.ts, K-173).
// Depodaki nesne sürümsüzdür: `go build` simgeyi onunla bağlar, sürüm ise
// yalnız paketlenen ikiliye girer.
//
// Çıktıya sayısal sürümü yazar: kurulum dosyası da aynısını taşır.
//
// Kullanım (desktop/ içinde): go run ./internal/winres/stamp <sürüm> <çıktı>
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/erkanrzgc/kadran/desktop/internal/winres"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "stamp:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 2 || args[0] == "" {
		return fmt.Errorf("usage: stamp <version> <output>")
	}
	ico, err := os.ReadFile(filepath.Join("assets", "kadran.ico"))
	if err != nil {
		return err
	}
	manifest, err := os.ReadFile(filepath.Join("assets", "kadran.manifest"))
	if err != nil {
		return err
	}
	obj, err := winres.Build(ico, manifest, &winres.VersionInfo{
		Version: args[0], Product: "Kadran", File: "Kadran.exe", Copyright: "Copyright 2026 erkanrzgc",
	})
	if err != nil {
		return err
	}
	if err := os.WriteFile(args[1], obj, 0o600); err != nil { //nolint:gosec // yolu yalnız dist.ts veriyor
		return err
	}
	n := winres.ParseVersion(args[0])
	_, err = fmt.Printf("%d.%d.%d.%d\n", n[0], n[1], n[2], n[3])
	return err
}
