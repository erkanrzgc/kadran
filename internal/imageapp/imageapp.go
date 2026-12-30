// Package imageapp, hazır bir imajdan kurulan uygulamanın istemci yanıdır
// (K-200): tanımı imajdan tamamlar ve dağıtımdan önce etiketi özete çevirir.
// CLI ile masaüstü aynı denetimi kullanır.
package imageapp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/imageref"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/registry"
)

// ErrOldServer, sunucunun imaj alanlarını tanımadığını söyler.
var ErrOldServer = errors.New("this server cannot run ready-made images yet — upgrade the server first (kadran bootstrap)")

// ErrNotImage, depodan kurulan bir uygulamada imaj ayarı istendiğini söyler.
// İmaj alanını tanımayan eski sunucuda da her uygulama böyle görünür.
var ErrNotImage = errors.New("this app is built from a repository, so it has no image or image user to change")

// Complete, imajı okuyup yeni uygulamanın tanımını tamamlar: imajın tam adı
// ve verilmemişse (0) portu. Kurmadan önce durulması gereken her şey burada
// söylenir.
func Complete(ctx context.Context, reg *registry.Client, rpc kadranv1.KadranServiceClient, spec *kadranv1.AppSpec) (registry.Image, error) {
	ref, img, err := inspect(ctx, reg, rpc, spec)
	if err != nil {
		return registry.Image{}, err
	}
	spec.Image = ref.String()
	if spec.GetContainerPort() != 0 {
		return img, nil
	}
	switch len(img.Ports) {
	case 1:
		spec.ContainerPort = img.Ports[0]
		return img, nil
	case 0:
		return registry.Image{}, errors.New("the image does not say which port it listens on — give it (-port)")
	}
	return registry.Image{}, fmt.Errorf("the image listens on more than one port (%s) — choose one (-port)", strings.Trim(fmt.Sprint(img.Ports), "[]"))
}

// Resolve, uygulamanın etiketini şu anki özete çevirir. Denetimler yinelenir:
// etiket kurulumdan sonra başka bir imaja taşınmış olabilir.
func Resolve(ctx context.Context, reg *registry.Client, rpc kadranv1.KadranServiceClient, spec *kadranv1.AppSpec) (registry.Image, error) {
	_, img, err := inspect(ctx, reg, rpc, spec)
	return img, err
}

func inspect(ctx context.Context, reg *registry.Client, rpc kadranv1.KadranServiceClient, spec *kadranv1.AppSpec) (imageref.Ref, registry.Image, error) {
	stop := func(err error) (imageref.Ref, registry.Image, error) { return imageref.Ref{}, registry.Image{}, err }
	ref, err := imageref.Parse(spec.GetImage())
	if err != nil {
		return stop(err)
	}
	if err := checkUser(spec.GetImageUser()); err != nil {
		return stop(err)
	}
	info, err := rpc.GetSystemInfo(ctx, &kadranv1.GetSystemInfoRequest{})
	if err != nil {
		return stop(fmt.Errorf("could not read the server: %w", err))
	}
	arch := info.GetHost().GetArchitecture()
	img, err := reg.Inspect(ctx, ref, arch)
	if err != nil {
		return stop(err)
	}
	if !img.Supports(arch) {
		return stop(fmt.Errorf("the image has no version for this server's processor (%s, only %s)", arch, strings.Join(img.Archs, ", ")))
	}
	if err := img.Fits(spec.GetImageUser(), len(spec.GetVolumes()) > 0); err != nil {
		return stop(err)
	}
	return ref, img, nil
}

func checkUser(user string) error {
	if user != "" && !imageref.ValidUser(user) {
		return fmt.Errorf("invalid image user (%q) — a number like 1000, not 0", user)
	}
	return nil
}

// Create, Complete ile tamamlanmış tanımdan uygulamayı açar.
func Create(ctx context.Context, rpc kadranv1.KadranServiceClient, spec *kadranv1.AppSpec) (*kadranv1.CreateAppResponse, error) {
	resp, err := rpc.CreateApp(ctx, &kadranv1.CreateAppRequest{Spec: spec})
	// Eski sunucu bilmediği alanı atar ve boş depoyu reddeder.
	if status.Code(err) == codes.InvalidArgument && strings.Contains(err.Error(), "git_host must not be empty") {
		return nil, ErrOldServer
	}
	return resp, err
}

// PrepareUpdate, güncellemedeki imaj alanlarını denetler ve adı tamamlar.
// İmajın varlığı burada, uygunluğu dağıtımda denetlenir. Uygulama önce okunur:
// aynı istekteki alan adı, imaj değişmeden uygulanmış olmasın.
func PrepareUpdate(ctx context.Context, reg *registry.Client, rpc kadranv1.KadranServiceClient, req *kadranv1.UpdateAppRequest) error {
	if err := checkUser(req.GetImageUser()); err != nil {
		return err
	}
	if req.Image == nil && req.ImageUser == nil {
		return nil
	}
	current, err := rpc.GetApp(ctx, &kadranv1.GetAppRequest{AppId: req.GetAppId()})
	if err != nil {
		return err
	}
	if current.GetApp().GetSpec().GetImage() == "" {
		return ErrNotImage
	}
	if req.Image == nil {
		return nil
	}
	ref, err := imageref.Parse(req.GetImage())
	if err != nil {
		return err
	}
	if _, err := reg.Digest(ctx, ref); err != nil {
		return err
	}
	name := ref.String()
	req.Image = &name
	return nil
}

// Applied, sunucunun imaj değişikliğini gerçekten yazdığını denetler: eski
// sunucu bilmediği alanı sessizce atar.
func Applied(req *kadranv1.UpdateAppRequest, spec *kadranv1.AppSpec) error {
	if req.Image != nil && req.GetImage() != spec.GetImage() || req.ImageUser != nil && req.GetImageUser() != spec.GetImageUser() {
		return ErrOldServer
	}
	return nil
}

// Unkept, imajın kalıcı saydığı ama diske bağlanmamış yollar.
func Unkept(img registry.Image, volumes []*kadranv1.AppVolume) []string {
	mounts := make([]string, 0, len(volumes))
	for _, v := range volumes {
		mounts = append(mounts, v.GetMountPath())
	}
	return img.Unkept(mounts)
}
