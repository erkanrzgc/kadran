package main

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestRejectEscapes(t *testing.T) {
	for _, h := range []tar.Header{
		{Name: "/etc/passwd"}, {Name: "data/../x"}, {Name: "data/a/../../b"},
		{Name: "data/link", Typeflag: tar.TypeLink, Linkname: "other/file"},
	} {
		var buf bytes.Buffer
		w := tar.NewWriter(&buf)
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := extract(&buf, map[string]string{"data": t.TempDir()}); err == nil {
			t.Errorf("kabul edildi: %+v", h)
		}
	}
}

func TestOnlyPublishComplete(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "a.tar.gz")
	write := func(w io.Writer) error {
		if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("erken yayın")
		}
		_, err := io.WriteString(w, "ok")
		return err
	}
	if err := publish(dst, func(w io.Writer) error { _ = write(w); return io.ErrUnexpectedEOF }); err == nil {
		t.Fatal("hata kayboldu")
	}
	if err := publish(dst, write); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(dst); err != nil || string(b) != "ok" {
		t.Fatal(err, string(b))
	}
}

func TestBackupRejectsUnrestorableName(t *testing.T) {
	if safe("../outside") || safe("/outside") || safe("a//b") {
		t.Fatal("mutlak yol")
	}
}

func TestBackupManifestFailureDoesNotPublish(t *testing.T) {
	j := job{backup: t.TempDir(), Name: "20261229T101010Z", volumes: map[string]string{"data": t.TempDir()}}
	base := filepath.Join(j.backup, j.Name)
	if err := os.Mkdir(base+".json", 0700); err != nil {
		t.Fatal(err)
	}
	if err := j.save(); err == nil {
		t.Fatal("üstveri kaydedilemedi")
	}
	if _, err := os.Stat(base + ".tar.gz"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("yarım takım yayımlandı", err)
	}
}

func TestRoundTripAndUndo(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, ".data")
	j := job{backup: t.TempDir(), volumes: map[string]string{"data": dir}, Name: "20260101T000000Z", Stage: "restore-1234"}
	set := func(v string) {
		if err := os.WriteFile(file, []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(v string) {
		if b, err := os.ReadFile(file); err != nil || string(b) != v {
			t.Fatal(err, string(b))
		}
	}
	set("saved")
	if err := j.save(); err != nil {
		t.Fatal(err)
	}
	set("live")
	digest := j.SHA256
	j.SHA256 = "bad"
	if j.load() == nil {
		t.Fatal("bozuk özet")
	}
	check("live")
	j.SHA256 = digest
	for _, mode := range []string{"load", "swap", "undo"} {
		if err := j.run(mode); err != nil {
			t.Fatal(mode, err)
		}
		if mode == "swap" {
			check("saved")
		} else {
			check("live")
		}
	}
}

// Kesilen iş arşivi yarım bırakır. Sonraki yedek onu silmezse disk dolar.
func TestBackupRemovesAbandonedPartials(t *testing.T) {
	j := job{backup: t.TempDir(), Name: "20261229T101010Z", volumes: map[string]string{"data": t.TempDir()}}
	left := filepath.Join(j.backup, "20261228T101010Z.tar.gz.partial")
	if err := os.WriteFile(left, []byte("yarım"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := j.save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("artık duruyor", err)
	}
}
