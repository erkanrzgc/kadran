package vynk

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/erkanrzgc/kadran/internal/toolrun"
)

// ── Kadran'ın kurduğu Vynk (K-207) ───────────────────────────────────
//
// Program sürüm başına bir dizindedir; `current` dosyası kullanılanı söyler.
// Kasa program dizininin DIŞINDADIR: güncelleme ve kaldırma ona dokunmaz.

// currentFile, kullanılan sürümün adını tutar.
const currentFile = "current"

// VersionPattern, bir sürüm adı; dizin adı olarak da kullanılır.
var VersionPattern = regexp.MustCompile(`\A(0|[1-9][0-9]{0,3})(\.(0|[1-9][0-9]{0,3})){2}\z`)

// localAppData, bu kullanıcının program ve veri dizini; Windows dışında boş.
func localAppData() string {
	dir := os.Getenv("LOCALAPPDATA")
	if runtime.GOOS != "windows" || !filepath.IsAbs(dir) {
		return ""
	}
	return dir
}

// ManagedRoot, Kadran'ın Vynk'i kurduğu dizin; kurulamayan sistemde boş.
func ManagedRoot() string {
	if dir := localAppData(); dir != "" {
		return filepath.Join(dir, "Programs", "Vynk")
	}
	return ""
}

// ManagedData, Kadran'ın kurduğu Vynk'in kasasının dizini.
func ManagedData() string {
	if dir := localAppData(); dir != "" {
		return filepath.Join(dir, "Vynk", "data")
	}
	return ""
}

// Current, root'ta kullanılan sürüm; kurulu değilse boş.
func Current(root string) string {
	if root == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(root, currentFile)) //nolint:gosec // G304: Kadran'ın kendi dizini, sabit ad.
	version := strings.TrimSpace(string(raw))
	if err != nil || !VersionPattern.MatchString(version) {
		return ""
	}
	if info, err := os.Stat(Command(root, version)); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return version
}

// SetCurrent, kullanılan sürümü değiştirir; boş ad kaydı siler. Yarım kalan
// yazma eskisini bozmaz.
func SetCurrent(root, version string) error {
	file := filepath.Join(root, currentFile)
	if version == "" {
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if !VersionPattern.MatchString(version) {
		return ErrFailed
	}
	next := file + ".new"
	if err := os.WriteFile(next, []byte(version+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(next, file)
}

// Command, kurulu bir sürümün `vynk` komutu.
func Command(root, version string) string { return filepath.Join(root, version, "vynk.cmd") }

// ManagedEnv, Kadran'ın kurduğu kopyaya kasasının yerini söyler.
func ManagedEnv() []string { return []string{"VYNK_DATA_DIR=" + ManagedData()} }

// OnPath, kullanıcının kendi kurduğu bir Vynk olduğunu söyler.
func OnPath() bool {
	_, err := toolrun.Find("vynk")
	return err == nil
}

// locate, konuşulacak Vynk: önce Kadran'ın kurduğu, sonra PATH'teki.
func locate() (path string, env []string, err error) {
	root := ManagedRoot()
	if version := Current(root); version != "" {
		return Command(root, version), ManagedEnv(), nil
	}
	path, err = toolrun.Find("vynk")
	if errors.Is(err, toolrun.ErrNotFound) {
		return "", nil, ErrNotInstalled
	}
	if err != nil {
		return "", nil, ErrFailed
	}
	return path, nil, nil
}
