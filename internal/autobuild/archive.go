package autobuild

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"maps"
	"path"
	"slices"
	"strings"
)

// Limits, okunan arşivin üst sınırları; yürütücününkilerle aynıdır
// (internal/exec/privategit.go). Aşan depo derleme başlamadan reddedilir.
type Limits struct {
	Compressed, Expanded int64
	Entries              int
}

var DefaultLimits = Limits{128 << 20, 512 << 20, 100000}

const (
	maxFile      = 1 << 20  // package.json, Procfile gibi okunan dosya
	maxGoFile    = 64 << 10 // paket satırı dosyanın başındadır
	goMainMarker = "package main\n"
)

// limited, sınırı aşınca EOF yerine hata verir.
type limited struct {
	r io.Reader
	n int64
}

func (l *limited) Read(p []byte) (int, error) {
	if l.n <= 0 {
		return 0, problem(codeTooLarge)
	}
	n, err := l.r.Read(p[:min(int64(len(p)), l.n)])
	l.n -= int64(n)
	return n, err
}

// entries, arşivin dosya ve dizinlerini kök dizin adı olmadan gezer. Yürütücünün
// kabul etmeyeceği kaydı visit'e vermez, flaw'a nedeniyle bildirir; flaw hata
// dönerse durur.
func entries(r io.Reader, l Limits, flaw func(error) error, visit func(root, name string, h *tar.Header, body io.Reader) error) error {
	gz, err := gzip.NewReader(&limited{r, l.Compressed + 1})
	if err != nil {
		return archiveError(err)
	}
	defer func() { _ = gz.Close() }()
	unpacked := &limited{gz, l.Expanded + 1}
	tr, count := tar.NewReader(unpacked), 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			// gzip sağlaması ancak sona kadar okununca denetlenir.
			if _, err := io.Copy(io.Discard, unpacked); err != nil {
				return archiveError(err)
			}
			return nil
		}
		if err != nil {
			return archiveError(err)
		}
		if count++; count > l.Entries || h.Size > l.Expanded {
			return problem(codeTooLarge)
		}
		root, name, _ := strings.Cut(strings.TrimSuffix(h.Name, "/"), "/")
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		if strings.ContainsAny(name, `\:`) {
			if err := flaw(problem(codeName, name)); err != nil {
				return err
			}
			continue
		}
		switch h.Typeflag {
		case tar.TypeSymlink, tar.TypeLink:
			if err := flaw(problem(codeLink, name)); err != nil {
				return err
			}
			continue
		case tar.TypeReg, tar.TypeDir:
		default:
			return problem(codeCorrupt)
		}
		if err := visit(root, name, h, tr); err != nil {
			return archiveError(err)
		}
	}
}

// archiveError, kendi hatamızı ve taşıma hatasını korur, kütüphanenin biçim
// hatalarını sabit bir nedene çevirir.
func archiveError(err error) error {
	var own Problem
	switch {
	case errors.As(err, &own):
		return own
	case errors.Is(err, gzip.ErrHeader), errors.Is(err, gzip.ErrChecksum), errors.Is(err, tar.ErrHeader),
		errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return problem(codeCorrupt)
	}
	return err
}

// Read, arşivdeki deponun derleme planını çıkarır. Yürütücünün kabul etmeyeceği
// arşiv yalnız Dockerfile'ı Kadran yazacaksa engeldir: kendi Dockerfile'ı olan
// herkese açık depoyu Docker GitHub'dan kendisi alır.
func Read(r io.Reader, l Limits, o Options) (Plan, error) {
	files, flaw, err := inspect(r, l)
	if errors.Is(err, problem(codeTooLarge)) && o.Kind == "" && files.has("Dockerfile") {
		return Plan{Kind: KindDockerfile}, nil
	}
	if err != nil {
		return Plan{}, err
	}
	p, err := Detect(files, o)
	if err == nil && p.Dockerfile != "" && flaw != nil {
		return Plan{}, flaw
	}
	return p, err
}

// inspect, arşivden yalnız Wanted dosyaları okur. Go dosyalarının içeriği
// tutulmaz, yalnız program olup olmadıkları: kökte binlercesi olabilir.
func inspect(r io.Reader, l Limits) (files Files, flaw, err error) {
	files = Files{}
	first := func(e error) error {
		if flaw == nil {
			flaw = e
		}
		return nil
	}
	err = entries(r, l, first, func(_, name string, h *tar.Header, body io.Reader) error {
		if h.Typeflag != tar.TypeReg || !Wanted(name) {
			return nil
		}
		limit := int64(maxFile)
		if strings.HasSuffix(name, ".go") {
			limit = maxGoFile
		}
		data, err := io.ReadAll(io.LimitReader(body, limit))
		if err != nil {
			return err
		}
		if limit == maxGoFile {
			isMain := goMain.Match(data)
			if data = nil; isMain {
				data = []byte(goMainMarker)
			}
		}
		files[name] = data
		return nil
	})
	return files, flaw, err
}

// Inject, arşivi add'deki dosyalarla yeniden yazar. Deponun kendi .kadran
// dizini atlanır: aynı yol iki kez geçerse yürütücü arşivi reddeder.
func Inject(w io.Writer, r io.Reader, l Limits, add map[string]string) error {
	gz, err := gzip.NewWriterLevel(w, gzip.BestSpeed)
	if err != nil {
		return err
	}
	tw, root := tar.NewWriter(gz), ""
	stop := func(e error) error { return e }
	err = entries(r, l, stop, func(top, name string, h *tar.Header, body io.Reader) error {
		root = top
		if name == Dir || strings.HasPrefix(name, Dir+"/") {
			return nil
		}
		if err := tw.WriteHeader(&tar.Header{Name: h.Name, Typeflag: h.Typeflag, Mode: h.Mode & 0o777, Size: h.Size, ModTime: h.ModTime}); err != nil {
			return err
		}
		_, err := io.CopyN(tw, body, h.Size)
		return err
	})
	if err != nil {
		return err
	}
	dirs := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(add)) {
		for _, dir := range []string{Dir, path.Dir(name)} {
			if dirs[dir] {
				continue
			}
			dirs[dir] = true
			if err := tw.WriteHeader(&tar.Header{Name: root + "/" + dir + "/", Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
				return err
			}
		}
		if err := tw.WriteHeader(&tar.Header{Name: root + "/" + name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(add[name]))}); err != nil {
			return err
		}
		if _, err := io.WriteString(tw, add[name]); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}
