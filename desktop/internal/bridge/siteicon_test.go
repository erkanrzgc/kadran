package bridge

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/erkanrzgc/kadran/desktop/internal/railway"
	"github.com/erkanrzgc/kadran/desktop/internal/vercel"
)

func TestSiteIcon(t *testing.T) {
	var asked []string
	old := readIcon
	readIcon = func(host string) (string, error) {
		asked = append(asked, host)
		if host == "plain.example.org" {
			return "", errors.New("no icon")
		}
		return "data:image/png;base64,AA==", nil
	}
	t.Cleanup(func() { readIcon = old })
	h := newHarness(t, false)
	b := h.b
	h.d.results["apps.overview"] = json.RawMessage(`{"apps":[{"name":"blog","domain":"blog.example.org","replicas":1,"branch":"main","repository":"r","releaseCount":0,"state":"never"},
		{"name":"plain","domain":"plain.example.org","replicas":1,"branch":"main","repository":"r","releaseCount":0,"state":"never"}]}`)
	if _, e := b.AppsOverview(target); e != nil {
		t.Fatal(e)
	}
	b.sites.projects = map[string]vercel.Project{"shop": {Name: "shop", Address: "shop.example.org"}, "empty": {Name: "empty"}}
	b.services.services = map[string]railway.Service{"k1": {Address: "api.example.org"}}

	for _, c := range [][4]string{
		{"server", target, "blog", "blog.example.org"}, {"vercel", "", "shop", "shop.example.org"}, {"railway", "k1", "api", "api.example.org"},
	} {
		if got, e := b.SiteIcon(c[0], c[1], c[2], c[3]); e != nil || got != "data:image/png;base64,AA==" {
			t.Errorf("%v: %q %v", c, got, e)
		}
	}
	if _, e := b.SiteIcon("server", target, "plain", "plain.example.org"); e == nil {
		t.Error("ikonsuz site hata vermedi")
	}
	want := []string{"blog.example.org", "shop.example.org", "api.example.org", "plain.example.org"}
	for _, c := range [][4]string{
		{"server", target, "blog", "old.example.org"}, {"server", target, "none", "none.example.org"}, {"server", "bad target", "blog", "blog.example.org"},
		{"vercel", "", "shop", "other.example.org"}, {"vercel", "", "none", ""}, {"vercel", "", "empty", ""},
		{"railway", "k1", "api", "other.example.org"}, {"railway", "k2", "api", "api.example.org"}, {"elsewhere", "", "blog", "blog.example.org"},
	} {
		if got, e := b.SiteIcon(c[0], c[1], c[2], c[3]); e == nil || got != "" {
			t.Errorf("%v: %q %v", c, got, e)
		}
	}
	if !slices.Equal(asked, want) {
		t.Fatalf("istenen siteler %q", asked)
	}
}
