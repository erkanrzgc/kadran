// Package address, mağazadan kurulan uygulamanın alan adı değişince kendi
// adresini taşıyan ayarlarını da değiştirir (K-199). Komut satırı ve masaüstü
// aynı işlevi kullanır.
package address

import (
	"context"
	"slices"

	"github.com/erkanrzgc/kadran/internal/catalog"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// Move, isteğe uygulamanın adresini taşıyan değişkenleri yeni alan adıyla
// ekler; eklediyse true döner. Yoksa trafik yeni ada gider, uygulama ise
// bağlantılarını ve girişini eski ada göre kurar. İstekte verilen ya da silinen
// değişkene dokunulmaz.
func Move(ctx context.Context, rpc kadranv1.KadranServiceClient, req *kadranv1.UpdateAppRequest) (bool, error) {
	if req.GetDomain() == "" {
		return false, nil
	}
	current, err := rpc.GetApp(ctx, &kadranv1.GetAppRequest{AppId: req.GetAppId()})
	if err != nil {
		return false, err
	}
	spec := current.GetApp().GetSpec()
	recipe, ok := catalog.FromSource(spec.GetGitHost(), spec.GetGitOwner(), spec.GetGitRepo(), spec.GetGitBranch(), spec.GetDockerfilePath())
	if !ok || spec.GetDomain() == req.GetDomain() {
		return false, nil
	}
	moved := false
	for key, value := range recipe.AddressEnv(req.GetDomain()) {
		if _, given := req.GetEnv()[key]; given || slices.Contains(req.GetEnvRemove(), key) {
			continue
		}
		if req.Env == nil {
			req.Env = map[string]string{}
		}
		req.Env[key], moved = value, true
	}
	return moved, nil
}
