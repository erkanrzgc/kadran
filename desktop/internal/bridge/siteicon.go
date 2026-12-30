package bridge

import (
	"errors"

	"github.com/erkanrzgc/kadran/desktop/internal/site"
)

// readIcon, testlerin ağa çıkmaması için değişken.
var readIcon = site.Icon

// SiteIcon, uygulamanın kendi ikonunu sitesinden okur ve data: adresi olarak
// döndürür. place "server", "vercel" ya da "railway"; ref sunucu hedefi ya da
// Railway servis anahtarıdır. Adres arayüzden değil, Kadran'ın kendi okuduğu
// listeden gelir; shown (ekranda yazan ad) ondan farklıysa istek gitmez.
func (b *Bridge) SiteIcon(place, ref, name, shown string) (string, error) {
	host, e := b.iconHost(place, ref, name, shown)
	if e != nil {
		return "", e
	}
	if host != shown || !site.Valid(host) {
		return "", errors.New("the app's domain has changed; refresh the list")
	}
	return readIcon(host)
}

func (b *Bridge) iconHost(place, ref, name, shown string) (string, error) {
	switch place {
	case "server":
		return b.appDomain(ref, name, shown)
	case "vercel":
		b.sites.Lock()
		defer b.sites.Unlock()
		return b.sites.projects[name].Address, nil
	case "railway":
		_, s, e := b.services.find(ref)
		return s.Address, e
	}
	return "", errors.New("invalid place")
}
