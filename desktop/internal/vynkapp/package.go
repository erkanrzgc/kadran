package vynkapp

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Package, kurulacak tek paket. Boyut ve özet Kadran'ın içinde sabittir:
// sürüm sayfasındaki dosya değişse bile başkası kurulmaz.
type Package struct {
	Version string
	URL     string
	Size    int64
	SHA256  string
}

// Pinned, bu Kadran'ın kurduğu Vynk. Değişince dört alan birlikte değişir.
var Pinned = Package{
	Version: "1.1.0",
	URL:     "https://github.com/erkanrzgc/vynk/releases/download/v1.1.0/Vynk-Windows-x64.zip",
	Size:    34747572,
	SHA256:  "c41e41145356f0054e7ea0741bc8b6115bb0ee083f165546be2c07457c084951",
}

const (
	maxFiles    = 500
	maxUnpacked = 256 << 20
	topFolder   = "Vynk/"
)

// Dönen hatalar; arayüz çevirisini bunlara göre seçer.
var (
	ErrDownload = errors.New("the Vynk package could not be downloaded")
	ErrPackage  = errors.New("the downloaded file is not the Vynk package this Kadran expects")
)

// client yalnız https izler. İçeriği asıl denetleyen özet.
var client = &http.Client{
	Timeout: 15 * time.Minute,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) > 5 {
			return ErrDownload
		}
		return nil
	},
}

// download, paketi file'a yazar; boyutu ya da özeti tutmayan hata döner.
func download(ctx context.Context, p Package, file io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.URL, nil)
	if err != nil {
		return ErrDownload
	}
	resp, err := client.Do(req)
	if err != nil {
		return ErrDownload
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrDownload
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, sum), io.LimitReader(resp.Body, p.Size+1))
	if err != nil {
		return ErrDownload
	}
	if n != p.Size || hex.EncodeToString(sum.Sum(nil)) != p.SHA256 {
		return ErrPackage
	}
	return nil
}

// entryName, paketteki adın "Vynk/" altındaki hâli. Dizin dışına çıkan,
// sürücü ya da akış adı taşıyan yol reddedilir.
func entryName(name string) (string, bool) {
	rel, inside := strings.CutPrefix(name, topFolder)
	if !inside || rel == "." || strings.ContainsAny(rel, `\:`) || path.Clean(rel) != rel || !filepath.IsLocal(filepath.FromSlash(rel)) {
		return "", false
	}
	return rel, true
}

// unpack, paketi boş dir'e açar. os.Root, denetimden kaçan bir yolun bile
// dizinin dışına yazmasını önler.
func unpack(archive, dir string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return ErrPackage
	}
	defer z.Close()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if len(z.File) > maxFiles {
		return ErrPackage
	}
	left := int64(maxUnpacked)
	for _, f := range z.File {
		rel, ok := entryName(f.Name)
		if !ok || !f.Mode().IsRegular() {
			return ErrPackage
		}
		if err := root.MkdirAll(filepath.Dir(filepath.FromSlash(rel)), 0o700); err != nil {
			return err
		}
		n, err := unpackFile(root, f, filepath.FromSlash(rel), left)
		if err != nil {
			return err
		}
		left -= n
	}
	return nil
}

// unpackFile, bir dosyayı yazar; left'i aşan boyut hatadır. Başlıkta yazan
// boyuta güvenilmez, açılan bayt sayılır.
func unpackFile(root *os.Root, f *zip.File, name string, left int64) (int64, error) {
	in, err := f.Open()
	if err != nil {
		return 0, ErrPackage
	}
	defer in.Close()
	// O_EXCL: aynı ada (Windows'ta harf farkıyla da) iki dosya yazılmaz.
	out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(in, left+1))
	if closeErr := out.Close(); err == nil && closeErr != nil {
		return n, closeErr
	}
	if err != nil || n > left {
		return n, ErrPackage
	}
	return n, nil
}
