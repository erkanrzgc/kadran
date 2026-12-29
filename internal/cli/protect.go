package cli

import (
	"crypto/rand"
	"fmt"
	"strings"

	"google.golang.org/protobuf/proto"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
)

// newGate, uygulamanın önüne konacak parolayı üretir (K-193). Sunucuya yalnız
// özeti gider; parola bu çıktıdan başka bir yerde durmaz.
func newGate() (password string, gate *string) {
	password = strings.ToLower(rand.Text())
	return password, proto.String(proxydrv.GateHash(password))
}

// serverKnowsGate: sunucu cevabında Gate HER ZAMAN doludur. Eski sunucu alanı
// sessizce düşürür; uygulama parolasız kalırken "parola kondu" denmemeli.
func serverKnowsGate(spec *kadranv1.AppSpec) bool { return spec.Gate != nil }

const gateUnsupported = "this server does not support app passwords, so NO password was set; upgrade kadrand"

func gateLine(spec *kadranv1.AppSpec) string {
	if spec.GetGate() == "" {
		return "open to everyone who knows the address"
	}
	return "visitors need the Kadran password"
}

// printGate, parolayı bir kez yazar. Kullanıcı adı denetlenmez; tarayıcı
// istediği için bir örnek verilir.
func (c *cli) printGate(domain, password string) {
	fmt.Fprintf(c.stdout, "\nVisitors of %s need this to get in:\n  User     : admin\n  Password : %s\n"+
		"  Save it now: Kadran cannot show it again.\n", domain, password)
}
