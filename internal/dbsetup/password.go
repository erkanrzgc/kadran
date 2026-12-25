package dbsetup

import (
	"crypto/rand"
	"encoding/hex"
	"net/url"

	"github.com/erkanrzgc/kadran/internal/store"
)

const (
	secretBytes = 32
	// volumeBytes, appdb'nin ayırdığı `pgdata-<16 hane>` kalıbına uyar.
	volumeBytes = 8
)

// randomHex, n rastgele baytı onaltılık yazar. crypto/rand.Read hata
// döndürmez; rastgele değer alınamazsa süreci düşürür.
func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// newSecrets, bir Postgres kurulumunun parolalarını üretir. kadrand mühürlü değeri
// açamadığı için her parola, kullanılacağı bütün değişken adlarıyla burada
// hazırlanır.
func newSecrets() map[string]string {
	password := randomHex(secretBytes)
	address := url.URL{
		// "postgresql": bazı kitaplıklar kısa "postgres" yazımını tanımıyor.
		Scheme: "postgresql", User: url.UserPassword("app", password),
		Host: "db:5432", Path: "/app",
	}
	return map[string]string{
		envAdminPassword:     randomHex(secretBytes),
		envAppPassword:       password,
		store.DatabaseURLKey: address.String(),
	}
}
