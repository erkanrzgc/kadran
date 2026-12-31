package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/erkanrzgc/kadran/internal/catalog"
)

// Change, bir tarifteki tek imajın yeni hâlidir.
type Change struct {
	Image      string      `json:"image"`
	Old        string      `json:"old"`
	OldVersion string      `json:"old_version"`
	Pin        catalog.Pin `json:"pin"`
	Download   uint64      `json:"download"`
	// Gone: bugünkü imaj kayıt deposundan silinmiş; kurulum bugün olmuyor.
	Gone bool `json:"gone,omitempty"`
}

// Update, tek tarifin birlikte denenen değişiklikleri; ID "n8n" ya da
// "services/mysql" biçimindedir.
type Update struct {
	ID      string   `json:"id"`
	Changes []Change `json:"changes"`
}

func (u Update) gone() bool {
	return slices.ContainsFunc(u.Changes, func(c Change) bool { return c.Gone })
}

// recipes, uygulamalar ve sonradan eklenebilen servisler.
func recipes() []catalog.App {
	apps := catalog.All()
	for _, s := range catalog.Services() {
		apps = append(apps, s.Recipe())
	}
	return apps
}

type pinned struct {
	image    string
	pin      catalog.Pin
	download uint64
}

func images(app catalog.App) []pinned {
	out := []pinned{{app.Image, app.Pin, app.Download}}
	for _, p := range app.Parts {
		out = append(out, pinned{p.Image, p.Pin, p.Download})
	}
	return out
}

// with, tarifin yeni imajlarla hâlini döndürür.
func with(app catalog.App, changes []Change) catalog.App {
	fresh := func(pin catalog.Pin) catalog.Pin {
		for _, c := range changes {
			if c.Old == pin.Digest {
				return c.Pin
			}
		}
		return pin
	}
	app.Pin = fresh(app.Pin)
	app.Parts = slices.Clone(app.Parts)
	for i := range app.Parts {
		app.Parts[i].Pin = fresh(app.Parts[i].Pin)
	}
	return app
}

var leading = regexp.MustCompile(`^v?(\d{1,4})\.\d`)

// major, sürümün ilk sayısı; "latest" ya da "master" gibi adlarda boş.
func major(version string) string {
	m := leading.FindStringSubmatch(version)
	if m == nil {
		return ""
	}
	return m[1]
}

// jump, büyük sürüm atlamasını söyler. known false ise sürümlerden biri
// yazmıyor ve atlama olup olmadığı bilinmiyor.
func (c Change) jump() (big, known bool) {
	was, now := major(c.OldVersion), major(c.Pin.Version)
	return was != now, was != "" && now != ""
}

func recipePath(root, id string) string {
	if !strings.HasPrefix(id, "services/") {
		id = "apps/" + id
	}
	return filepath.Join(root, "internal", "catalog", filepath.FromSlash(id)+".json")
}

var downloadLine = regexp.MustCompile(`"download": \d+`)

// rewrite, tarif dosyasında yalnız değişen imajın satırlarını değiştirir;
// dosyanın geri kalanı bayt bayt aynı kalır.
func rewrite(raw []byte, changes []Change) ([]byte, error) {
	for _, c := range changes {
		var err error
		if raw, err = rewriteOne(raw, c); err != nil {
			return nil, fmt.Errorf("%s: %w", c.Image, err)
		}
	}
	return raw, nil
}

func rewriteOne(raw []byte, c Change) ([]byte, error) {
	at := bytes.Index(raw, []byte(`"digest": "`+c.Old+`"`))
	if at < 0 || bytes.Count(raw, []byte(c.Old)) != 1 {
		return nil, errors.New("the recipe does not hold this digest exactly once")
	}
	const opening = `"pin": {`
	start := bytes.LastIndex(raw[:at], []byte(opening))
	if start < 0 {
		return nil, errors.New("the digest is not inside a pin")
	}
	indent := raw[bytes.LastIndexByte(raw[:start], '\n')+1 : start]
	closing := append(append([]byte("\n"), indent...), '}')
	length := bytes.Index(raw[start:], closing)
	if length < 0 {
		return nil, errors.New("the pin has no end")
	}
	end := start + length + len(closing)

	// Parçalarda entrypoint ve cmd yazılmaz: komutları hep tarifte durur.
	pin := map[string]any{"digest": c.Pin.Digest, "arch": c.Pin.Arch, "entrypoint": c.Pin.Entrypoint, "cmd": c.Pin.Cmd, "version": c.Pin.Version}
	var body bytes.Buffer
	body.WriteString(opening)
	separator := ""
	for _, key := range []string{"digest", "arch", "entrypoint", "cmd", "version"} {
		isNew := key == "version" && c.Pin.Version != ""
		if !isNew && !bytes.Contains(raw[start:end], []byte(`"`+key+`": `)) {
			continue
		}
		var value bytes.Buffer
		encoder := json.NewEncoder(&value)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent(string(indent)+"  ", "  ")
		if err := encoder.Encode(pin[key]); err != nil {
			return nil, err
		}
		fmt.Fprintf(&body, "%s\n%s  %q: %s", separator, indent, key, bytes.TrimSpace(value.Bytes()))
		separator = ","
	}
	body.Write(closing)

	size := downloadLine.FindIndex(raw[end:])
	if size == nil {
		return nil, errors.New("the recipe has no download size after the pin")
	}
	return slices.Concat(raw[:start], body.Bytes(), raw[end:end+size[0]],
		fmt.Appendf(nil, `"download": %d`, c.Download), raw[end+size[1]:]), nil
}
