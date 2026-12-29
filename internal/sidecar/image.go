package sidecar

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/erkanrzgc/kadran/internal/imageapp"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/registry"
)

func (d *Dispatcher) registry() *registry.Client {
	if d.deps.Registry != nil {
		return d.deps.Registry
	}
	return registry.New()
}

// createFromImage, uygulamayı hazır bir imajdan açar (K-200). volume_detail,
// imajın kalıcı saydığı ama diske bağlanmamış yolları söyler; masaüstü onu
// güncelleme yanıtındaki aynı alan gibi gösterir.
func (d *Dispatcher) createFromImage(ctx context.Context, rpc kadranv1.KadranServiceClient, spec *kadranv1.AppSpec) (any, error) {
	img, err := imageapp.Complete(ctx, d.registry(), rpc, spec)
	if err != nil {
		return nil, err
	}
	resp, err := imageapp.Create(ctx, rpc, spec)
	if err != nil {
		return nil, err
	}
	body, err := ProtoToJSON(resp)
	lost := imageapp.Unkept(img, spec.GetVolumes())
	if err != nil || len(lost) == 0 {
		return body, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}
	detail, err := json.Marshal("The image keeps data in " + strings.Join(lost, ", ") +
		", and it is lost on every deploy without a persistent disk. Add one under Configuration.")
	if err != nil {
		return nil, err
	}
	fields["volume_detail"] = detail
	return fields, nil
}

// deployImage, etiketi yeniden çözüp dağıtır. İmajın dalı ve commit'i yoktur.
func (d *Dispatcher) deployImage(ctx context.Context, rpc kadranv1.KadranServiceClient, app *kadranv1.AppSpec, ref string) (any, error) {
	if ref != "" {
		return nil, errors.New("this app runs a ready-made image, so it has no branch or commit to deploy")
	}
	img, err := imageapp.Resolve(ctx, d.registry(), rpc, app)
	if err != nil {
		return nil, err
	}
	stream, err := rpc.Deploy(ctx, &kadranv1.DeployRequest{AppId: app.GetAppId(), ImageDigest: img.Digest})
	if err != nil {
		return nil, err
	}
	return collectDesktopDeploy(stream.Recv)
}
