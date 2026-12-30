package api

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/imageref"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// İmajdan kurulan uygulamanın git alanları (K-200). Yürütücüye giden kaynak
// budur; arşivi GitHub yerine kadran-git verir (imageref.Owner).
const (
	imageHost   = "github.com"
	imageBranch = "image"
)

// errImageApp ve errGitApp, iki tür uygulamanın karıştırıldığını söyler.
var (
	errImageApp = status.Error(codes.FailedPrecondition,
		"this app runs a ready-made image: deploy it with an image digest, not a commit")
	errGitApp = status.Error(codes.FailedPrecondition,
		"this app is built from a repository: deploy it with a commit, not an image digest")
)

// withImageSource, imajdan kurulan uygulamanın git alanlarını doldurur. İstemci
// onları veremez: iki kaynağı olan bir tanımın hangisini çalıştırdığı belirsiz
// olurdu. İmaj yoksa istek olduğu gibi döner.
func withImageSource(spec *kadranv1.AppSpec) (*kadranv1.AppSpec, error) {
	if spec.GetImage() == "" {
		return spec, nil
	}
	if spec.GetGitHost() != "" || spec.GetGitOwner() != "" || spec.GetGitRepo() != "" || spec.GetGitBranch() != "" {
		return nil, errors.New("give either an image or a repository, not both")
	}
	image, err := canonicalImage(spec.GetImage())
	if err != nil {
		return nil, err
	}
	out := proto.CloneOf(spec)
	out.Image = image
	out.GitHost, out.GitOwner, out.GitRepo, out.GitBranch = imageHost, imageref.Owner, spec.GetAppId(), imageBranch
	return out, nil
}

func canonicalImage(image string) (string, error) {
	ref, err := imageref.Parse(image)
	if err != nil {
		return "", err
	}
	return ref.String(), nil
}

// validateImage, tanımın iki türden yalnız birine ait olduğunu denetler.
// Güncellemede birleşmiş tanımı görür: depodan kurulan uygulamaya imaj, imajdan
// kurulana dal verilemez.
func validateImage(spec *kadranv1.AppSpec) error {
	if spec.GetImage() == "" {
		if spec.GetImageUser() != "" {
			return errors.New("image_user is only for apps that run a ready-made image")
		}
		if spec.GetGitOwner() == imageref.Owner {
			return fmt.Errorf("git_owner %q is reserved for apps that run a ready-made image", imageref.Owner)
		}
		return nil
	}
	if _, err := canonicalImage(spec.GetImage()); err != nil {
		return err
	}
	if spec.GetGitHost() != imageHost || spec.GetGitOwner() != imageref.Owner || spec.GetGitRepo() != spec.GetAppId() {
		return errors.New("this app is built from a repository; an image cannot be set on it — create a new app with the image")
	}
	if spec.GetGitBranch() != imageBranch {
		return errors.New("this app runs a ready-made image, so it has no branch — change the image instead")
	}
	if u := spec.GetImageUser(); u != "" && !imageref.ValidUser(u) {
		return fmt.Errorf("invalid image_user (%q) — a number like 1000, not 0", u)
	}
	if spec.GetDockerfilePath() != "" || len(spec.GetBuildArgs()) > 0 {
		return errors.New("a ready-made image has no Dockerfile and takes no build arguments")
	}
	if len(spec.GetParts().GetItems()) > 0 {
		return errors.New("an app that runs a ready-made image cannot have side services")
	}
	return nil
}

// imageSource, uygulamanın kaydındaki imajı istekteki özetle birleştirir.
func imageSource(app store.App, digest string) (src imageref.Source, label string, err error) {
	ref, err := imageref.Parse(app.Image)
	if err != nil {
		return imageref.Source{}, "", err
	}
	src = imageref.Source{Name: ref.Name(), Digest: digest, User: app.ImageUser}
	ref.Digest = digest
	return src, ref.String(), nil
}

// deployImage, Deploy'un imaj hâli: kaynağı kadran-git'e hazırlatır, dönen
// kimlikle normal dağıtımı koşturur. Uygulamanın sırası içinde çalışır; kayıt
// ile hazırlanan kaynak arasına başka bir güncelleme giremez.
func (s *Server) deployImage(ctx context.Context, appID, digest string, send func(*kadranv1.DeployResponse) error) error {
	const action = "app.deploy"
	tgt := appTarget(appID)
	params := map[string]string{"image_digest": digest}

	if !imageref.ValidDigest(digest) {
		return s.denied(ctx, action, tgt, params, errors.New("image_digest must be sha256: and 64 lowercase hex digits"))
	}
	release, err := s.acquireApp(ctx, appID)
	if err != nil {
		return s.completed(ctx, action, tgt, params, err)
	}
	defer release()

	sha, label, err := s.stageImage(ctx, appID, digest)
	if err != nil {
		return s.completed(ctx, action, tgt, params, err)
	}
	_, err = s.deployLocked(ctx, appID, deploySource{sha: sha, image: label}, actorFromContext(ctx), send)
	return err
}

func (s *Server) stageImage(ctx context.Context, appID, digest string) (sha, label string, err error) {
	app, err := s.store.GetApp(ctx, appID)
	if err != nil {
		return "", "", appError(err)
	}
	if app.Image == "" {
		return "", "", errGitApp
	}
	src, label, err := imageSource(app, digest)
	if err != nil {
		return "", "", err
	}
	git, err := s.gitAdmin()
	if err != nil {
		return "", "", err
	}
	if sha, err = git.StageImage(ctx, src); err != nil {
		return "", "", err
	}
	// Kimlik sürümün etiketi olacak; yanlışı geri almayı bozar.
	if want, err := src.Commit(); err != nil || sha != want {
		return "", "", status.Error(codes.Internal, msgGitBadData)
	}
	return sha, label, nil
}

// auditImage, geçersiz adla birlikte gönderilmiş olabilecek parolayı kayda geçirmez.
func auditImage(name string) string {
	if _, err := imageref.Parse(name); err != nil {
		return "[invalid image]"
	}
	return name
}
