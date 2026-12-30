package autobuild

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"strings"
	"testing"
)

type entry struct {
	name, body string
	kind       byte
}

// pack, GitHub'ın arşiv biçimi: genel başlık, tek kök dizin, dosyalar.
func pack(t *testing.T, list ...entry) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	write := func(h *tar.Header, body string) {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, body); err != nil {
			t.Fatal(err)
		}
	}
	write(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": "x"}}, "")
	write(&tar.Header{Name: "ben-app-1/", Typeflag: tar.TypeDir, Mode: 0o755}, "")
	for _, e := range list {
		h := &tar.Header{Name: "ben-app-1/" + e.name, Typeflag: e.kind, Mode: 0o644}
		switch e.kind {
		case 0:
			h.Typeflag, h.Size = tar.TypeReg, int64(len(e.body))
		case tar.TypeSymlink:
			h.Linkname, e.body = e.body, ""
		}
		write(h, e.body)
	}
	if tw.Close() != nil || gz.Close() != nil {
		t.Fatal("arşiv kapanmadı")
	}
	return out.Bytes()
}

func unpack(t *testing.T, raw []byte) (names []string, bodies map[string]string) {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	bodies = map[string]string{}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if err == io.EOF {
			return names, bodies
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(tr)
		names, bodies[h.Name] = append(names, h.Name), string(b)
	}
}

func TestInspectReadsOnlyWhatDetectNeeds(t *testing.T) {
	raw := pack(t, entry{name: "package.json", body: "{}"}, entry{name: "src/index.html", body: "x"}, entry{name: ".env", body: "GIZLI=1"},
		entry{name: "main.go", body: "// uzun\npackage main\nvar gizli = 1\n"}, entry{name: "lib.go", body: "package lib\n"})
	f, flaw, err := inspect(bytes.NewReader(raw), DefaultLimits)
	if err != nil || flaw != nil {
		t.Fatal(err)
	}
	if len(f) != 3 || string(f["package.json"]) != "{}" || string(f["main.go"]) != "package main\n" || len(f["lib.go"]) != 0 {
		t.Errorf("okunanlar: %q", f)
	}
}

func TestArchiveRefusals(t *testing.T) {
	ok := pack(t, entry{name: "index.html", body: strings.Repeat("a", 4000)})
	for name, c := range map[string]struct {
		raw    []byte
		limits Limits
		code   string
	}{
		"sembolik bağ":     {pack(t, entry{name: "index.html"}, entry{name: "a/b", body: "../../etc/passwd", kind: tar.TypeSymlink}), DefaultLimits, codeLink},
		"iki nokta":        {pack(t, entry{name: "a:b"}, entry{name: "index.html"}), DefaultLimits, codeName},
		"aygıt":            {pack(t, entry{name: "a", kind: tar.TypeFifo}), DefaultLimits, codeCorrupt},
		"sıkıştırılmış":    {ok, Limits{int64(len(ok)) - 9, 1 << 20, 100}, codeTooLarge},
		"açılmış":          {ok, Limits{1 << 20, 2000, 100}, codeTooLarge},
		"kayıt sayısı":     {ok, Limits{1 << 20, 1 << 20, 2}, codeTooLarge},
		"yarım":            {ok[:len(ok)-6], DefaultLimits, codeCorrupt},
		"gzip değil":       {[]byte("<html>"), DefaultLimits, codeCorrupt},
		"boş":              {nil, DefaultLimits, codeCorrupt},
		"sağlama bozulmuş": {append(bytes.Clone(ok[:len(ok)-8]), 1, 2, 3, 4, 5, 6, 7, 8), DefaultLimits, codeCorrupt},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Read(bytes.NewReader(c.raw), c.limits, Options{Port: 80})
			var p Problem
			if !errors.As(err, &p) || p.Code != c.code {
				t.Errorf("Read: %v, beklenen %s", err, c.code)
			}
			if err := Inject(io.Discard, bytes.NewReader(c.raw), c.limits, nil); err == nil {
				t.Error("Inject kabul etti")
			}
		})
	}
	// Sınırın tam üstünde duran arşiv geçer.
	if _, err := Read(bytes.NewReader(ok), Limits{int64(len(ok)), 1 << 20, 3}, Options{Port: 80}); err != nil {
		t.Errorf("sınırdaki arşiv reddedildi: %v", err)
	}
}

// Kendi Dockerfile'ı olan depoyu Docker kendisi alır; arşivin kusuru engel değildir.
func TestOwnDockerfileIgnoresArchiveFlaws(t *testing.T) {
	link := entry{name: "a", body: "b", kind: tar.TypeSymlink}
	own, page := entry{name: "Dockerfile", body: "FROM x"}, entry{name: "index.html"}
	for name, raw := range map[string][]byte{"bağ": pack(t, link, own, page), "büyük": pack(t, own, page, entry{name: "z", body: strings.Repeat("a", 9000)})} {
		limits := Limits{1 << 20, 8000, 100}
		if p, err := Read(bytes.NewReader(raw), limits, Options{Port: 80}); err != nil || p.Kind != KindDockerfile {
			t.Errorf("%s: %+v, %v", name, p, err)
		}
		if p, err := Read(bytes.NewReader(raw), limits, Options{Port: 80, Kind: KindStatic}); err == nil {
			t.Errorf("%s: seçilen türde kabul edildi: %+v", name, p)
		}
	}
}

// Ağ hatası "bozuk arşiv" sanılmaz: kullanıcı yeniden denesin.
func TestReadKeepsTransportErrors(t *testing.T) {
	broken := errors.New("ağ koptu")
	r := io.MultiReader(bytes.NewReader(pack(t)[:20]), errReader{broken})
	if _, err := Read(r, DefaultLimits, Options{Port: 80}); !errors.Is(err, broken) {
		t.Errorf("%v", err)
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func TestInjectAddsFilesOnce(t *testing.T) {
	raw := pack(t, entry{name: "index.html", body: "sayfa"}, entry{name: ".kadran/", kind: tar.TypeDir}, entry{name: ".kadran/a/Dockerfile", body: "FROM kotu"},
		entry{name: ".kadranrc", body: "kalir"})
	var out bytes.Buffer
	if err := Inject(&out, bytes.NewReader(raw), DefaultLimits, map[string]string{".kadran/b/Dockerfile": "FROM b", ".kadran/a/Dockerfile": "FROM a"}); err != nil {
		t.Fatal(err)
	}
	names, bodies := unpack(t, out.Bytes())
	const want = "ben-app-1/ ben-app-1/index.html ben-app-1/.kadranrc ben-app-1/.kadran/ ben-app-1/.kadran/a/ ben-app-1/.kadran/a/Dockerfile " +
		"ben-app-1/.kadran/b/ ben-app-1/.kadran/b/Dockerfile"
	if strings.Join(names, " ") != want {
		t.Errorf("kayıtlar %v", names)
	}
	if bodies["ben-app-1/.kadran/a/Dockerfile"] != "FROM a" || bodies["ben-app-1/index.html"] != "sayfa" {
		t.Errorf("içerik %q", bodies)
	}
}

func TestProblemTextsAreBounded(t *testing.T) {
	p := Problem{Code: codeLink, Paths: []string{"a\n\x1b[31m" + strings.Repeat("ş", 500), "2", "3", "4", "5", "6"}}
	if s := p.Error(); len(s) > 900 || strings.ContainsAny(s, "\n\x1b") || strings.Contains(s, `"6"`) {
		t.Errorf("%d %q", len(s), s)
	}
	if s := (Problem{Code: "jeton ghu_x"}).Error(); strings.Contains(s, "ghu_") {
		t.Errorf("bilinmeyen kod metne girdi: %s", s)
	}
}
