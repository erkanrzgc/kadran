// Package vaultcopy, hangi sunucunun kasa anahtarının parola yöneticisine ne
// zaman kaydedildiğini bu bilgisayarda tutar (K-207). Anahtarın kendisi
// yazılmaz: yalnız tarih ve AÇIK anahtar. Açık anahtar, sunucu yeniden
// kurulunca eski kaydın artık işe yaramadığını anlatır.
package vaultcopy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/localsecret"
)

const defaultSSHPort = 22

// Copy, bir sunucunun son kaydı.
type Copy struct {
	Saved     time.Time `json:"saved"`
	PublicKey string    `json:"public_key"`
}

// entryName, sunucunun kayıt adı. Kullanıcı adı katılmaz: root@ ve sudo'lu
// kullanıcı aynı kasaya gider.
func entryName(host string, port int) string {
	if port == 0 {
		port = defaultSSHPort
	}
	host = strings.ToLower(host[strings.LastIndex(host, "@")+1:])
	sum := sha256.Sum256(fmt.Appendf(nil, "%s:%d", host, port))
	return "vault-" + hex.EncodeToString(sum[:])[:16]
}

// Load, sunucunun kaydını okur; hiç kaydedilmemişse ok false.
func Load(s localsecret.Store, host string, port int) (c Copy, ok bool, err error) {
	raw, ok, err := s.Load(entryName(host, port))
	if err != nil || !ok {
		return Copy{}, false, err
	}
	if json.Unmarshal(raw, &c) != nil || c.Saved.IsZero() || c.PublicKey == "" {
		return Copy{}, false, errors.New("the note about the saved vault key is damaged")
	}
	return c, true, nil
}

// Save, kaydı yazar; eskisinin yerine geçer.
func Save(s localsecret.Store, host string, port int, c Copy) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("could not note the saved vault key: %w", err)
	}
	return s.Save(entryName(host, port), raw)
}
