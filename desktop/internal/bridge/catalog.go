package bridge

import (
	"errors"

	"github.com/erkanrzgc/kadran/internal/catalog"
)

// CatalogApp, uygulama mağazasında görünen tarif. Kurulum buradan yapılmaz:
// arayüz `app install` komutunu konsola yazar.
type CatalogApp struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	About      catalog.Text `json:"about"`
	Category   string       `json:"category"`
	Version    string       `json:"version"`
	MemoryMB   uint64       `json:"memory_mb"`
	DownloadMB uint64       `json:"download_mb"`
	DiskMB     uint64       `json:"disk_mb"`
	Arch       []string     `json:"arch"`
	Needs      []string     `json:"needs"`
	KeepsData  bool         `json:"keeps_data"`
	Login      string       `json:"login"`
}

// Catalog, bu sürümün kurabildiği uygulamalar; sunucuya sormaz.
func (b *Bridge) Catalog() []CatalogApp {
	apps := catalog.All()
	out := make([]CatalogApp, 0, len(apps))
	for _, a := range apps {
		out = append(out, CatalogApp{
			ID: a.ID, Name: a.Name, About: a.About, Category: a.Category, Version: a.Pin.Version,
			MemoryMB: a.Memory, DownloadMB: a.Download, DiskMB: a.UnpackedMB(),
			Arch: append([]string{}, a.Pin.Arch...), Needs: append([]string{}, a.Needs...),
			KeepsData: len(a.Volumes) > 0 || len(a.Needs) > 0, Login: a.Login.Kind,
		})
	}
	return out
}

// OpenCatalogSite, tarifin kendi sitesini açar. Arayüz adres değil kimlik
// yollar.
func (b *Bridge) OpenCatalogSite(id string) error {
	app, ok := catalog.Find(id)
	if !ok {
		return errors.New("unknown app")
	}
	if !b.openAllowed(app.Site) {
		return nil
	}
	return b.deps.Host.OpenURL(app.Site)
}
