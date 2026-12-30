// Package packed, ikiliye sıkıştırılmış gömülen arayüz dosyalarını açar:
// vite.config.ts .js ve .css dosyalarını ".gz" olarak bırakır (K-212). Paketin
// boyut sınırı (scripts/dist.ts) bununla tutar.
package packed

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
)

// FS, inner'da olmayan "ad" istenince "ad.gz"yi açıp verir.
type FS struct{ Inner fs.FS }

// Open, fs.FS'i gerçekleştirir.
func (p FS) Open(name string) (fs.File, error) {
	f, err := p.Inner.Open(name)
	if !errors.Is(err, fs.ErrNotExist) {
		return f, err
	}
	gz, gzErr := p.Inner.Open(name + ".gz")
	if gzErr != nil {
		return nil, err
	}
	defer func() { _ = gz.Close() }()
	info, err := gz.Stat()
	if err != nil {
		return nil, err
	}
	r, err := gzip.NewReader(gz)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	body, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &file{Reader: bytes.NewReader(body), info: unpacked{FileInfo: info, size: int64(len(body))}}, nil
}

// file aranabilir (io.Seeker): net/http parça isteklerinde bunu ister.
type file struct {
	*bytes.Reader
	info unpacked
}

func (f *file) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f *file) Close() error               { return nil }

type unpacked struct {
	fs.FileInfo
	size int64
}

func (u unpacked) Size() int64  { return u.size }
func (u unpacked) Name() string { return u.FileInfo.Name()[:len(u.FileInfo.Name())-len(".gz")] }
