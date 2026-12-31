// Package githost, Kadran'ın özel depo okuyabildiği siteleri adlandırır (K-215).
package githost

import (
	"regexp"

	"github.com/erkanrzgc/kadran/internal/github"
)

const (
	GitHub = "github.com"
	GitLab = "gitlab.com"
)

// Repo, bir sitedeki depo. Aynı ad iki sitede ayrı iki depodur.
type Repo struct{ Host, Owner, Name string }

// gitlabName yürütücünün yol deseniyle aynıdır (internal/exec, pathSegPattern):
// alt grup (ad/altgrup/depo) temsil edilmez.
var gitlabName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// Valid, sitenin bilindiğini ve adların bir adres yoluna güvenle girdiğini söyler.
func (r Repo) Valid() bool {
	if r.Host == GitLab {
		return gitlabName.MatchString(r.Owner) && gitlabName.MatchString(r.Name)
	}
	return r.Host == GitHub && github.ValidRepoRef(r.Owner, r.Name)
}

// Supported, kadran-git'in siteyi okuyabildiğini söyler. Ötekiler yalnız herkese
// açık depodan, operatörün izniyle derlenir.
func Supported(host string) bool { return host == GitHub || host == GitLab }

// Label, sitenin kullanıcıya görünen adı.
func Label(host string) string {
	if host == GitLab {
		return "GitLab"
	}
	return "GitHub"
}

// StatusCommand, sitenin bağlantısını gösteren komut.
func StatusCommand(host string) string {
	if host == GitLab {
		return "kadran gitlab status"
	}
	return "kadran github status"
}
