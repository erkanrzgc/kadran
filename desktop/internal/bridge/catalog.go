package bridge

import (
	"errors"

	"github.com/erkanrzgc/kadran/internal/catalog"
)

// CatalogApp, uygulama mağazasında görünen tarif. Kurulum buradan yapılmaz:
// arayüz `app install` komutunu konsola yazar.
type CatalogApp struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	About    catalog.Text `json:"about"`
	Category string       `json:"category"`
	Version  string       `json:"version"`
	// Commit, bu sürümdeki tarif; canlı uygulamanınkiyle karşılaştırılır.
	Commit     string   `json:"commit"`
	MemoryMB   uint64   `json:"memory_mb"`
	DownloadMB uint64   `json:"download_mb"`
	DiskMB     uint64   `json:"disk_mb"`
	Arch       []string `json:"arch"`
	Needs      []string `json:"needs"`
	// Parts, birlikte kurulan servislerin görünen adları.
	Parts     []string `json:"parts"`
	KeepsData bool     `json:"keeps_data"`
	Login     string   `json:"login"`
	// Protected: Kadran parolası arkasında kurulur.
	Protected bool `json:"protected"`
}

// Catalog, bu sürümün kurabildiği uygulamalar; sunucuya sormaz.
func (b *Bridge) Catalog() []CatalogApp {
	apps := catalog.All()
	out := make([]CatalogApp, 0, len(apps))
	for _, a := range apps {
		parts := make([]string, 0, len(a.Parts))
		for _, p := range a.Parts {
			parts = append(parts, p.Title)
		}
		out = append(out, CatalogApp{
			Parts: parts,
			ID:    a.ID, Name: a.Name, About: a.About, Category: a.Category, Version: a.Pin.Version, Commit: a.Commit,
			MemoryMB: a.TotalMemory(), DownloadMB: a.TotalDownload(), DiskMB: a.UnpackedMB(),
			Arch: append([]string{}, a.Architectures()...), Needs: append([]string{}, a.Needs...),
			KeepsData: len(a.Volumes) > 0 || len(a.Needs) > 0 || len(a.Parts) > 0, Login: a.Login.Kind, Protected: a.Protected(),
		})
	}
	return out
}

// ServiceInfo, bir uygulamaya eklenebilen hazır servis (K-196).
type ServiceInfo struct {
	Name     string       `json:"name"`
	Title    string       `json:"title"`
	About    catalog.Text `json:"about"`
	MemoryMB uint64       `json:"memory_mb"`
	// KeepsData: diski vardır, kaldırılınca verisi sunucuda kalır.
	KeepsData bool `json:"keeps_data"`
}

// Services, bu sürümün ekleyebildiği servisler; sunucuya sormaz. Ekleme
// komutunu arayüz konsola yazar.
func (b *Bridge) Services() []ServiceInfo {
	services := catalog.Services()
	out := make([]ServiceInfo, 0, len(services))
	for _, s := range services {
		out = append(out, ServiceInfo{Name: s.Name, Title: s.Title, About: s.About, MemoryMB: s.Memory, KeepsData: len(s.Volumes) > 0})
	}
	return out
}

// vynkPage, Vynk'in kendi sayfası.
const vynkPage = "https://github.com/erkanrzgc/vynk"

// OpenCatalogSite, tarifin kendi sitesini açar. Arayüz adres değil kimlik
// yollar.
func (b *Bridge) OpenCatalogSite(id string) error {
	site := vynkPage
	if id != "vynk" { // Vynk bir sunucu tarifi değil, bu bilgisayarın uygulaması
		app, ok := catalog.Find(id)
		if !ok {
			return errors.New("unknown app")
		}
		site = app.Site
	}
	if !b.openAllowed(site) {
		return nil
	}
	return b.deps.Host.OpenURL(site)
}
