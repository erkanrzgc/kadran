package bridge

import (
	"context"
	"errors"
	"sync"

	"github.com/erkanrzgc/kadran/desktop/internal/updates"
)

// ReleaseReader, son yayınlanan sürümün etiketini okur.
type ReleaseReader func(context.Context) (string, error)

// releasePage, son okunan etiket: açılacak adres arayüzden gelmez.
type releasePage struct {
	sync.Mutex
	tag string
}

// LatestRelease, son yayınlanan sürüm. Yalnız kullanıcı isteyince çağrılır;
// Kadran kendiliğinden github.com'a sormaz.
func (b *Bridge) LatestRelease() (string, error) {
	if b.deps.Release == nil {
		return "", errors.New("checking for updates is not available")
	}
	// Kilit okuma boyunca tutulur: aynı anda tek istek gider.
	p := &b.release
	p.Lock()
	defer p.Unlock()
	tag, err := b.deps.Release(context.Background())
	if err != nil {
		return "", err
	}
	p.tag = tag
	return tag, nil
}

// OpenRelease, son okunan sürümün sayfasını tarayıcıda açar.
func (b *Bridge) OpenRelease() error {
	b.release.Lock()
	tag := b.release.tag
	b.release.Unlock()
	if tag == "" {
		return errors.New("check for updates first")
	}
	page := updates.Page(tag)
	if !b.openAllowed(page) {
		return nil
	}
	return b.deps.Host.OpenURL(page)
}
