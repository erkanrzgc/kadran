package gitref

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/catalog"
	"github.com/erkanrzgc/kadran/internal/githost"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// resolveBranch, anonim dal çözümüdür; testler ağa çıkmamak için değiştirir.
var resolveBranch = ResolveBranch

// FullSHA, tam commit özeti: 40 küçük onaltılık hane.
var FullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// ResolveCommit, dağıtılacak commit'i belirler. commit verilmişse yalnız
// biçimi denetlenir; verilmemişse dal (boşsa uygulamanın varsayılan dalı)
// deponun kendisinden çözülür. progress'e kısa bir ilerleme satırı yazılır;
// nil olabilir.
//
// ── Neden çözümü İSTEMCİ yapıyor? ──────────────────────────────────
//
// kadrand yapamaz. Gerekçe dilim 4c'de DEĞİŞTİ ama sonuç aynı kaldı:
// birim artık AF_INET açıyor (sağlık yoklaması için), ancak
// `IPAddressDeny=any` + `IPAddressAllow=172.16.0.0/12` yalnızca Docker'ın
// özel ağına izin veriyor. GitHub'a bağlanmak hâlâ imkânsız — gerçek
// sunucuda ölçüldü: 1.1.1.1'e bağlanma denemesi engelleniyor, aynı
// deneme cgroup dışında başarılı.
//
// Yani kontrol düzlemi süreci internete hiç çıkmıyor; bu bir eksiklik
// değil, en-az-yetkinin ölçülebilir hâli. `git ls-remote` karşılığı
// burada, iş istasyonunda koşar.
func ResolveCommit(
	ctx context.Context, rpc kadranv1.KadranServiceClient,
	appID, commit, branch string, progress io.Writer,
) (string, error) {
	if commit != "" {
		if !FullSHA.MatchString(commit) {
			return "", fmt.Errorf(
				"-commit must be a full 40-character lowercase hex sha (%q) — "+
					"short shas and branch names are refused: builds must be reproducible", commit)
		}
		return commit, nil
	}

	// Dal çözümü için deponun nerede olduğunu bilmek gerekiyor; onu
	// sunucudaki tanımdan okuyoruz. Böylece kullanıcı depoyu iki kez
	// yazmıyor ve `app create`'te kaydedilen tanım tek gerçek kaynak
	// olarak kalıyor.
	resp, err := rpc.GetApp(ctx, &kadranv1.GetAppRequest{AppId: appID})
	if status.Code(err) == codes.PermissionDenied {
		// Dağıtım anahtarı uygulama tanımını okuyamaz: ortam
		// değişkenlerinin değerlerini taşıyor (K-131). Dal çözülemez.
		return "", fmt.Errorf("this key cannot read the app definition, so the branch cannot be resolved: "+
			"pass the commit with -commit (in GitHub Actions -commit \"$GITHUB_SHA\"): %w", err)
	}
	if err != nil {
		return "", fmt.Errorf("could not get the app definition: %w", err)
	}
	spec := resp.GetApp().GetSpec()
	if spec.GetImage() != "" {
		return "", &ImageAppError{Spec: spec}
	}

	if branch == "" {
		if recipe, ok := catalog.FromSource(spec.GetGitHost(), spec.GetGitOwner(), spec.GetGitRepo(), spec.GetGitBranch(), spec.GetDockerfilePath()); ok {
			return storeCommit(resp, recipe, progress)
		}
		branch = spec.GetGitBranch()
	}
	if branch == "" {
		return "", errors.New("could not determine the branch: pass -branch or -commit")
	}

	if progress != nil {
		fmt.Fprintf(progress, "resolving branch %[4]q of %[1]s/%[2]s/%[3]s…\n",
			spec.GetGitHost(), spec.GetGitOwner(), spec.GetGitRepo(), branch)
	}

	sha, err := resolveBranch(ctx,
		spec.GetGitHost(), spec.GetGitOwner(), spec.GetGitRepo(), branch)
	if err != nil {
		if !githost.Supported(spec.GetGitHost()) {
			return "", err
		}
		return resolveViaServer(ctx, rpc, appID, spec.GetGitHost(), branch, err, progress)
	}
	return sha, nil
}

// ImageAppError, uygulamanın hazır bir imajdan kurulduğunu söyler (K-200):
// commit'i yoktur, çağıran imajın özetini çözmelidir.
type ImageAppError struct{ Spec *kadranv1.AppSpec }

func (e *ImageAppError) Error() string {
	return e.Spec.GetAppId() + " runs the ready-made image " + e.Spec.GetImage() + " and has no commit to resolve"
}

// storeCommit, mağaza uygulamasının yeniden dağıtımı (K-199): çalışan sürümün
// commit'i. Dalın ucu yeni sürüm olabilir; ayar değişikliği için yapılan
// dağıtım uygulamayı habersiz ve yedeksiz yükseltirdi. Hiç yayına çıkmamışsa bu
// Kadran sürümünün denediği tarif.
func storeCommit(resp *kadranv1.GetAppResponse, recipe catalog.App, progress io.Writer) (string, error) {
	if resp.ActiveReleaseId == nil {
		return "", errors.New("the server did not report the live release")
	}
	if resp.GetActiveReleaseId() == "" {
		return recipe.Commit, nil
	}
	for _, r := range resp.GetReleases() {
		if r.GetReleaseId() == resp.GetActiveReleaseId() && FullSHA.MatchString(r.GetCommitSha()) {
			if progress != nil {
				fmt.Fprintf(progress, "deploying the version of %s that is already running\n", recipe.Name)
			}
			return r.GetCommitSha(), nil
		}
	}
	return "", errors.New("could not read the commit of the live release")
}

// resolveViaServer, anonim çözüm başarısız olunca (özel depo) dalı
// kadrand'ın GitHub ya da GitLab bağlantısı üzerinden çözer. Dağıtım anahtarları buraya
// hiç gelmez: GetApp'te PermissionDenied ile zaten dönmüşlerdir.
//
// Eski sunucu (Unimplemented) ilk, anonim hatayı aynen korur; öteki
// hatalarda iki hata birlikte söylenir. kadrand'ın metni sabit ve güvenli.
func resolveViaServer(
	ctx context.Context, rpc kadranv1.KadranServiceClient,
	appID, host, branch string, anonErr error, progress io.Writer,
) (string, error) {
	resp, err := rpc.ResolveGitHubBranch(ctx,
		&kadranv1.ResolveGitHubBranchRequest{AppId: appID, Branch: branch})
	through := "through your " + githost.Label(host) + " connection"
	if status.Code(err) == codes.Unimplemented {
		return "", anonErr
	}
	if err != nil {
		return "", fmt.Errorf("%w; %s: %s", anonErr, through, status.Convert(err).Message())
	}
	sha := resp.GetCommitSha()
	if !FullSHA.MatchString(sha) {
		return "", fmt.Errorf("%w; %s: the server returned an invalid commit", anonErr, through)
	}
	if progress != nil {
		fmt.Fprintln(progress, "resolved "+through)
	}
	return sha, nil
}
