//go:build smoke

package bridge

import "errors"

// Duman testi ağa çıkmaz: ikon okumak isteyen yolculuk SiteIcon'u kendi yazar.
func init() {
	readIcon = func(string) (string, error) { return "", errors.New("the smoke test reads no site") }
}
