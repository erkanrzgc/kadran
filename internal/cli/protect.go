package cli

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	"google.golang.org/protobuf/proto"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
	"github.com/erkanrzgc/kadran/internal/vynk"
)

// newGate, uygulamanın önüne konacak parolayı üretir (K-193). Sunucuya yalnız
// özeti gider; parola bu çıktıdan başka bir yerde durmaz.
func newGate() (password string, gate *string) {
	password = strings.ToLower(rand.Text())
	return password, proto.String(proxydrv.GateHash(password))
}

// serverKnowsGate: sunucu cevabında Gate HER ZAMAN doludur. Eski sunucu alanı
// sessizce düşürür; uygulama parolasız kalırken "parola kondu" denmemeli.
func serverKnowsGate(spec *kadranv1.AppSpec) bool { return spec != nil && spec.Gate != nil }

const gateUnsupported = "this server does not support app passwords, so NO password was set; upgrade kadrand"

// ensureGate, yayına girmeden önce uygulamanın parolası olduğundan emin olur.
// Kayıt parolayı bilmeyen eski bir sunucuda açılmış olabilir: sunucu
// yükseltilince alan boş görünür ve kurulum parolasız sürerdi.
func (c *cli) ensureGate(ctx context.Context, rpc kadranv1.KadranServiceClient, spec *kadranv1.AppSpec) error {
	current, err := rpc.GetApp(ctx, &kadranv1.GetAppRequest{AppId: spec.GetAppId()})
	if err != nil {
		return err
	}
	if current.GetApp().GetSpec().GetGate() != "" {
		return nil
	}
	password, gate := newGate()
	resp, err := rpc.UpdateApp(ctx, &kadranv1.UpdateAppRequest{AppId: spec.GetAppId(), Gate: gate})
	if err != nil && !oldServerRejected(&kadranv1.UpdateAppRequest{Gate: gate}, err) {
		return err
	}
	if resp.GetApp().GetSpec().GetGate() != *gate {
		return errors.New(gateUnsupported)
	}
	c.printGate(spec.GetAppId(), current.GetApp().GetSpec().GetDomain(), password)
	return nil
}

const gateNeedsDomain = "-protect needs an app with a domain: nothing else is reachable from outside"

func gateLine(spec *kadranv1.AppSpec) string {
	if spec.GetGate() == "" {
		return "open to everyone who knows the address"
	}
	return "visitors need the Kadran password"
}

// printGate, parolayı bir kez yazar. Kullanıcı adı denetlenmez; tarayıcı
// istediği için bir örnek verilir.
func (c *cli) printGate(app, domain, password string) {
	c.reveal(fmt.Sprintf("\nVisitors of %s need this to get in:\n  User     : admin\n  Password : %s\n"+
		"  Save it now: Kadran cannot show it again.\n", domain, password),
		signInRecord(domain+" (Kadran password)", app, "https://"+domain, "admin", password))
}

// signInRecord, üretilen parolanın parola yöneticisindeki kaydı.
func signInRecord(title, app, url, user, password string) vynk.Record {
	fields := map[string]string{"url": url, "password": password}
	if user != "" {
		fields["username"] = user
	}
	return vynk.Record{Type: "login", Title: title, App: app, Fields: fields}
}
