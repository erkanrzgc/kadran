package main

import (
	"archive/tar"
	"bytes"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Gerçek uygulama diskleri: MySQL mutlak bağ, npm "../" bağ, Gitea yuva bırakır.
func TestBackupKeepsWhatAppsLeaveOnDisk(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	links := map[string]string{"mysql.sock": "/var/run/mysqld/mysqld.sock", "bin": "../pkg/run"}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(src, name)); err != nil {
			t.Fatal(err)
		}
	}
	files := []string{"a\\b", "c:d", "caf\xe9.txt", "şema.sql"}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(src, name), []byte(name), 0640); err != nil {
			t.Fatal(err)
		}
	}
	l, err := net.Listen("unix", filepath.Join(src, "S.agent"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := syscall.Mkfifo(filepath.Join(src, "pipe"), 0600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	if err := pack(w, "data", src); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := extract(&buf, map[string]string{"data": dst}); err != nil {
		t.Fatal(err)
	}
	for name, target := range links {
		if got, err := os.Readlink(filepath.Join(dst, name)); err != nil || got != target {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	for _, name := range files {
		b, err := os.ReadFile(filepath.Join(dst, name))
		info, statErr := os.Stat(filepath.Join(dst, name))
		if err != nil || statErr != nil || string(b) != name || info.Mode().Perm() != 0640 {
			t.Errorf("%q: %q %v %v", name, b, err, statErr)
		}
	}
	for _, name := range []string{"S.agent", "pipe"} {
		if _, err := os.Lstat(filepath.Join(dst, name)); !os.IsNotExist(err) {
			t.Errorf("%s arşive girdi: %v", name, err)
		}
	}
}

// Bağ kendisi açılır, üzerinden disk dışına hiçbir dosya yazılmaz.
func TestExtractNeverWritesThroughALink(t *testing.T) {
	outside := t.TempDir()
	for _, target := range []string{outside, "../../" + filepath.Base(outside)} {
		var buf bytes.Buffer
		w := tar.NewWriter(&buf)
		for _, h := range []tar.Header{
			{Name: "data/link", Typeflag: tar.TypeSymlink, Linkname: target},
			{Name: "data/link/evil", Typeflag: tar.TypeReg, Mode: 0600},
		} {
			if err := w.WriteHeader(&h); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := extract(&buf, map[string]string{"data": t.TempDir()}); err == nil {
			t.Errorf("%s: kabul edildi", target)
		}
		if left, err := os.ReadDir(outside); err != nil || len(left) != 0 {
			t.Fatal("disk dışına yazıldı", left, err)
		}
	}
}
