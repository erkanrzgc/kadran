package bridge

import "errors"

const (
	repoPage   = "https://github.com/erkanrzgc/kadran/"
	guidesPage = repoPage + "blob/main/docs/guides/"
)

// helpPages, yardım sayfasının açabildiği adresler. Arayüz adres değil konu
// adı yollar: ele geçmiş bir arayüz buradan başka site açamaz.
var helpPages = map[string]string{
	"desktop":     guidesPage + "desktop.md",
	"domains":     guidesPage + "domains.md",
	"private-git": guidesPage + "private-git.md",
	"totp":        guidesPage + "totp.md",
	"operations":  guidesPage + "operations.md",
	"releases":    repoPage + "releases",
	"bug":         repoPage + "issues/new?template=bug_report.yml",
	"idea":        repoPage + "issues/new?template=feature_request.yml",
	// Yolları SECURITY.md anlatır; doğrudan form, depo ayarı kapalıysa açılmaz.
	"security": repoPage + "blob/main/SECURITY.md",
}

// OpenHelp, bir yardım konusunu varsayılan tarayıcıda açar.
func (b *Bridge) OpenHelp(topic string) error {
	page, ok := helpPages[topic]
	if !ok {
		return errors.New("unknown help topic")
	}
	if !b.openAllowed(page) {
		return nil
	}
	return b.deps.Host.OpenURL(page)
}
