package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/autodeploy"
	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// maxReleaseDetail, sürüm satırına yazılacak hata metninin üst sınırı.
//
// Derleyici hatası kullanıcının deposundan gelir ve uzunluğu sınırsızdır;
// kontrol veritabanı bir günlük deposu değildir.
const maxReleaseDetail = 4 << 10

// sealTimeout, sürüm mühürlemesi için üst sınır.
//
// Mühürleme çağıranın bağlamından KOPARILIYOR (aşağıya bakın), yani
// oradan bir iptal gelmez. Sınırsız bırakmak, asılı kalmış bir
// veritabanında dağıtım gorutinini sonsuza kadar tutardı.
const sealTimeout = 10 * time.Second

// Deploy, bir commit'i derler, ayağa kaldırır ve trafiği ona çevirir.
//
// ── Akışın tamamı ───────────────────────────────────────────────────
//
//	derle → sürümü mühürle → konteynerleri başlat → KAPI →
//	aktif sürümü yaz → ters vekili uzlaştır
//
// Kapı İKİ şeyi birden ölçüyor: konteynerin çalışıp adreslenebilir
// olmasını (Lifecycle) ve uygulamanın sağlık yoluna cevap vermesini
// (HTTP yoklaması). İkincisi olmadan açılan ama 500 dönen bir uygulama
// kapıdan geçerdi. Ayrıntı deploy.awaitReady'de.
//
// Kapıdan sonra boşaltma penceresi beklenir ve ESKİ sürümlerin
// konteynerleri durdurulur — ama silinmez, geri alma hızlı olsun diye.
//
// Geri almanın dayandığı geçmiş burada birikiyor: `SetActiveRelease` açık
// dağıtım satırını kapatıp yenisini ekliyor (göç 0005), yani "önceki AKTİF
// sürüm" sorusunun cevabı her dağıtımda şemaya yazılıyor.
//
// ── Başarı ölçütü akışın ŞEKLİNDE ──────────────────────────────────
//
// Akış şöyle biter:
//
//	başarı → son mesaj DeploySucceeded (imaj kimliğiyle)
//	hata   → gRPC hata durumu, DeploySucceeded YOK
//
// Bu, K-042'nin bu katmandaki karşılığıdır. Docker'ın klasik derleyicisi
// derleme ORTASINDA ölen bir yapı için de HTTP 200 döner; "hata karesi
// görmedim" bir başarı kanıtı değildir. İstemci de aynı ölçütü
// kullanabilir: DeploySucceeded görmeden biten akış BAŞARISIZDIR.
func (s *Server) Deploy(
	req *kadranv1.DeployRequest,
	stream grpc.ServerStreamingServer[kadranv1.DeployResponse],
) error {
	if digest := req.GetImageDigest(); digest != "" {
		if req.GetCommitSha() != "" {
			return s.denied(stream.Context(), "app.deploy", appTarget(req.GetAppId()), map[string]string{"commit_sha": req.GetCommitSha()},
				errors.New("give either a commit or an image digest, not both"))
		}
		return s.deployImage(stream.Context(), req.GetAppId(), digest, stream.Send)
	}
	return s.deployCommit(stream.Context(), req.GetAppId(), req.GetCommitSha(), stream.Send)
}

// deployCommit, Deploy'un akıştan bağımsız çekirdeği. send her olayı alır;
// hatası trafik taşınmadan önce dağıtımı durdurur.
func (s *Server) deployCommit(ctx context.Context, appID, sha string, send func(*kadranv1.DeployResponse) error) error {
	const action = "app.deploy"

	tgt := appTarget(appID)
	params := map[string]string{"commit_sha": sha}

	if err := validateCommitSHA(sha); err != nil {
		return s.denied(ctx, action, tgt, params, err)
	}
	release, err := s.acquireApp(ctx, appID)
	if err != nil {
		return s.completed(ctx, action, tgt, params, err)
	}
	defer release()

	_, err = s.deployLocked(ctx, appID, deploySource{sha: sha}, actorFromContext(ctx), send)
	return err
}

// deploySource, dağıtılacak sürüm: commit ya da kadran-git'in hazırladığı imaj
// kaynağının kimliği. image yalnız imajda doludur ("ad:etiket@sha256:…").
type deploySource struct{ sha, image string }

// deployLocked doğrulanmış kaynakla uygulama sırasının içinde çalışır.
func (s *Server) deployLocked(ctx context.Context, appID string, src deploySource, actor audit.Actor, send func(*kadranv1.DeployResponse) error) (autodeploy.Outcome, error) {
	const action = "app.deploy"
	tgt := appTarget(appID)
	sha := src.sha
	params := map[string]string{"commit_sha": sha}
	if src.image != "" {
		params["image"] = src.image
	}
	result := autodeploy.Failed
	if send == nil {
		send = func(*kadranv1.DeployResponse) error { return nil }
	}
	app, err := s.store.GetApp(ctx, appID)
	if err != nil {
		// Bilinmeyen uygulama bir doğrulama reddi DEĞİL, bir arama
		// başarısızlığıdır: denied() InvalidArgument döndürürdü ve istemci
		// "yazım hatası yaptım" ile "bu uygulama yok"u ayırt edemezdi.
		_ = s.recordAs(ctx, actor, action, tgt, params, auditFailure, "app not found")
		return result, appError(err)
	}
	if src.image == "" && app.Image != "" {
		return result, s.completedAs(ctx, actor, action, tgt, params, errImageApp)
	}
	params["source"] = app.GitHost + "/" + app.GitOwner + "/" + app.GitRepo
	if err := s.refuseDatabaseCommit(ctx, appID, sha); err != nil {
		return result, s.completedAs(ctx, actor, action, tgt, params, err)
	}

	// Sürüm kaydı derleme BAŞLAMADAN açılır: istemci düşse bile sürüm
	// veritabanında adreslenebilir kalmalı ve hostta oluşabilecek bir
	// imajın karşılığı bulunmalı.
	if err := s.skipHostReleases(ctx, appID); err != nil {
		return result, s.completedAs(ctx, actor, action, tgt, params, err)
	}
	rel, err := s.store.StartImageRelease(ctx, appID, sha, src.image)
	if err != nil {
		_ = s.recordAs(ctx, actor, action, tgt, params, auditFailure, "could not open a release")
		return result, appError(err)
	}
	params["release_id"] = rel.ID
	tgt = releaseTarget(appID, rel.ID)

	if err := send(&kadranv1.DeployResponse{
		Event: &kadranv1.DeployResponse_Accepted{Accepted: &kadranv1.DeployAccepted{
			ReleaseId: rel.ID,
			AppId:     appID,
			CommitSha: sha,
		}},
	}); err != nil {
		s.sealFailed(ctx, rel, "could not send the release to the client")
		return result, s.completedAs(ctx, actor, action, tgt, params, err)
	}

	output := func(data []byte, isStderr bool) error {
		return send(&kadranv1.DeployResponse{
			Event: &kadranv1.DeployResponse_Output{Output: &kadranv1.BuildOutput{
				Data:     data,
				IsStderr: isStderr,
			}},
		})
	}
	var imageID string
	build := buildRequest(app, rel, sha)
	kind, buildErr := s.prepareBuild(ctx, app, build, output)
	if kind != "" {
		params["build"] = kind
	}
	if buildErr == nil {
		imageID, buildErr = s.buildImage(ctx, app, build, output)
	}

	var images map[string]string
	if buildErr == nil {
		images, buildErr = s.buildParts(ctx, app, sha, output)
	}
	// Döngünün kapanışta yarım bıraktığı denemeyi dal hatası diye
	// mühürleme. Süre aşımı ve istemci iptali bu istisnaya girmez.
	previewShutdown := func() bool {
		return actor.Origin == "preview" && ctx.Err() == context.Canceled
	}
	if buildErr != nil {
		// ⚠ Hata METNİ sürüm satırına yazılır ama denetim zincirine
		// YAZILMAZ. Ayrım kasıtlı ve önemli: zincir ekle-sadece'dir, bir
		// kez yazılan bir sır geri alınamaz. `releases.detail` ise
		// değiştirilebilir ve kullanıcının kendi derleme çıktısıdır —
		// hata sebebini orada görmesi gerekir.
		result = autodeploy.BuildFailed
		if !previewShutdown() {
			s.sealFailed(ctx, rel, buildErr.Error())
		}
		return result, s.completedAs(ctx, actor, action, tgt, params, buildErr)
	}

	params["image_id"] = imageID
	if err := s.sealBuilt(ctx, rel, imageID); err != nil {
		return result, s.completedAs(ctx, actor, action, tgt, params, err)
	}

	// ── Trafik buradan sonra taşınıyor ──────────────────────────────
	//
	// Sürüm BUILT olarak mühürlendi ve öyle KALIYOR: imaj gerçekten
	// üretildi ve bu, dağıtımın devamı başarısız olsa bile doğru.
	// Önizlemede sonuçsuz kalan derlemeyi gerçek bir hatadan ayır.
	beforeLive := func(err error) (autodeploy.Outcome, error) {
		if app.PreviewOf != "" && !previewShutdown() {
			s.noteRelease(ctx, rel, "Preview deployment failed before activation.")
		}
		return result, s.completedAs(ctx, actor, action, tgt, params, err)
	}
	if err := s.store.RememberVolumes(ctx, app); err != nil {
		return beforeLive(err)
	}
	parts := deploy.Parts{Exec: s.exec, Store: s.store}
	if err := parts.Apply(ctx, app, sha, images); err != nil {
		sendLastOutput(err, output)
		return beforeLive(err)
	}
	rel.CommitSHA = sha
	if err := s.deployCommand(ctx, app, rel, preDeploy, output); err != nil {
		return autodeploy.PreDeployFailed, s.completedAs(ctx, actor, action, tgt, params, err)
	}
	var liveErr error
	if err := s.rollout.Run(ctx, app, rel); err != nil {
		sendLastOutput(err, output)
		skipped, warningOnly := unrelatedSkippedRoutes(err, app.ID)
		var drain deploy.DrainError
		var proxy deploy.ProxyError
		switch {
		case errors.As(err, &drain):
			result = autodeploy.DrainFailed
			liveErr = err
		case errors.As(err, &proxy):
			result = autodeploy.ProxyPending
			if app.PostDeploy != "" {
				s.noteRelease(ctx, rel, "The post-deploy command was skipped because the proxy switch could not be confirmed.")
			}
			return result, s.completedAs(ctx, actor, action, tgt, params, err)
		case !warningOnly:
			return beforeLive(err)
		default:
			slog.Warn("deploy finished but some apps could not be routed",
				"app", app.ID, "release", rel.ID, "detail", skipped.Error())
			params["skipped_routes"] = skipped.Error()
		}
	}

	if liveErr == nil {
		if err := parts.RemoveRetired(ctx, app); err != nil {
			liveErr = fmt.Errorf("app is live but part removal failed; deploy again: %w", err)
		}
	}
	// Trafik taşındı. Çıktıyı iletememek komutu yarıda bırakmamalı.
	var streamErr error
	write := output
	output = func(data []byte, stderr bool) error {
		if streamErr == nil {
			streamErr = write(data, stderr)
		}
		return nil
	}
	postErr := s.deployCommand(ctx, app, rel, postDeploy, output)
	if liveErr != nil {
		return result, s.completedAs(ctx, actor, action, tgt, params, errors.Join(liveErr, postErr, streamErr))
	}
	result = autodeploy.Success
	if postErr != nil {
		result = autodeploy.PostDeployFailed
	} else {
		s.clearAutoAlarm(ctx, appID)
	}
	if streamErr != nil {
		return result, s.completedAs(ctx, actor, action, tgt, params, errors.Join(postErr, streamErr))
	}
	if err := send(&kadranv1.DeployResponse{
		Event: &kadranv1.DeployResponse_Succeeded{Succeeded: &kadranv1.DeploySucceeded{
			ReleaseId: rel.ID,
			ImageId:   imageID,
		}},
	}); err != nil {
		// İmaj gerçekten üretildi ve sürüm BUILT: bunu geri almıyoruz.
		// Yalnızca istemciye ulaştıramadık ve denetim bunu böyle yazar.
		return result, s.completedAs(ctx, actor, action, tgt, params, errors.Join(postErr, err))
	}
	return result, s.completedAs(ctx, actor, action, tgt, params, postErr)
}

// sendLastOutput, açılamayan konteynerin son satırlarını derleme çıktısının
// ardına ekler. Yalnız dağıtımı isteyene gider, kayda yazılmaz.
func sendLastOutput(err error, output func([]byte, bool) error) {
	var gate deploy.GateError
	if !errors.As(err, &gate) || len(gate.Output) == 0 {
		return
	}
	if output([]byte("\nLast output before it was stopped:\n"), true) == nil {
		_ = output(gate.Output, true)
	}
}

// refuseDatabaseCommit, uygulamanın veritabanı imajıyla aynı commit'i reddeder
// (K-171). Etiket kadran/<app_id>:<commit>: Kadran'ın kendisi ya da bir çatalı
// dağıtılırsa uygulamanın imajı veritabanınınkinin yerine geçerdi.
func (s *Server) refuseDatabaseCommit(ctx context.Context, appID, sha string) error {
	db, err := s.store.Postgres().GetDatabase(ctx, appID)
	if errors.Is(err, store.ErrNoDatabase) {
		return nil
	}
	if err != nil {
		return err
	}
	if db.SourceCommit == sha {
		return status.Errorf(codes.FailedPrecondition,
			"the database of %s was built from this same commit — their images would get the same name", appID)
	}
	return nil
}

// buildRequest, uygulama tanımı ve çözülmüş sha'dan executor isteğini
// KURAR.
//
// GitSource'un parçaları tek tek veriliyor; bir URL alınmıyor. Bağlam
// URL'ini executor kendisi kuruyor (exec.BuildContextURL) ve şema sabit
// https, fragment de doğrulanmış 40 haneli bir sha olduğu için subdir
// bileşeni oluşturulamıyor.
func buildRequest(app store.App, rel store.Release, sha string) *kadranv1.ImageBuildRequest {
	return &kadranv1.ImageBuildRequest{
		Release: &kadranv1.ReleaseRef{
			AppId:     app.ID,
			ReleaseId: rel.ID,
		},
		Source: &kadranv1.GitSource{
			Host:      app.GitHost,
			Owner:     app.GitOwner,
			Repo:      app.GitRepo,
			CommitSha: sha,
		},
		DockerfilePath: app.DockerfilePath,
		BuildArgs:      app.BuildArgs,
	}
}

// sealFailed ve sealBuilt, sürümü kapatır.
//
// ── Bağlam KASTEN koparılıyor ──────────────────────────────────────
//
// En sık başarısızlık sebebi istemcinin kopmasıdır ve o anda stream'in
// bağlamı ZATEN İPTAL OLMUŞTUR. Mühürlemeyi o bağlamla yapmak, tam da
// mühürlemenin en gerekli olduğu durumda çalışmamak demekti: sürüm
// sonsuza kadar BUILDING'de asılı kalırdı.
//
// context.WithoutCancel iptali keser; WithTimeout sınırı geri koyar.
func (s *Server) sealFailed(ctx context.Context, rel store.Release, detail string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sealTimeout)
	defer cancel()

	if len(detail) > maxReleaseDetail {
		detail = detail[:maxReleaseDetail] + "… (truncated)"
	}
	if err := s.store.FailRelease(ctx, rel.AppID, rel.ID, detail); err != nil {
		// Yutulmuyor, günlüğe yazılıyor. Çağıran zaten bir hata döndürecek
		// (derleme başarısız oldu) ve onun yerine mühürleme hatasını
		// döndürmek asıl sebebi gizlerdi. Ama sessiz kalmak da olmaz:
		// sürüm BUILDING'de asılı kalmış demektir ve operatörün bunu
		// görmesi gerekir.
		slog.Error("release could not be marked failed — stuck in BUILDING",
			"app", rel.AppID, "release", rel.ID, "error", err)
	}
}

func (s *Server) sealBuilt(ctx context.Context, rel store.Release, imageID string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sealTimeout)
	defer cancel()

	if err := s.store.FinishRelease(ctx, rel.AppID, rel.ID, imageID); err != nil {
		// Bu hata YUTULMAZ. İmaj hostta duruyor ama sürüm BUILDING'de
		// kalmış demektir; istemciye başarı bildirmek, kontrol düzleminin
		// gerçeği ile hostun gerçeğini ayrıştırırdı.
		return appError(err)
	}
	return nil
}

func releaseTarget(appID, releaseID string) string {
	return "app/" + appID + "/release/" + releaseID
}

// skipHostReleases, yeni sürümün adının sunucuda duran bir konteynerinkiyle
// çakışmamasını sağlar (store.SkipReleases).
func (s *Server) skipHostReleases(ctx context.Context, appID string) error {
	replicas, err := s.exec.ListReplicas(ctx, appID)
	if err != nil {
		return fmt.Errorf("could not list containers: %w", err)
	}
	ids := make([]string, 0, len(replicas))
	for _, r := range replicas {
		ids = append(ids, r.ReleaseID)
	}
	return s.store.SkipReleases(ctx, appID, ids)
}

// buildParts, kaynağı belirtilmeyen parçaları uygulamanın commit'inden derler.
// Uygulamanın derleme argümanları parçaya VERİLMEZ.
func (s *Server) buildParts(ctx context.Context, app store.App, sha string, output execclient.BuildSink) (map[string]string, error) {
	images := make(map[string]string, len(app.Parts))
	for _, p := range app.Parts {
		req := buildRequest(app, store.Release{ID: appdb.PartPrefix + p.Name}, sha)
		if src := p.Source; src != nil {
			req.Source = &kadranv1.GitSource{Host: "github.com", Owner: src.GitOwner, Repo: src.GitRepo, CommitSha: src.CommitSHA}
		}
		req.DockerfilePath = p.DockerfilePath
		req.BuildArgs = nil
		image, err := s.exec.ImageBuild(ctx, req, output)
		if err != nil {
			return nil, fmt.Errorf("could not build part %s: %w", p.Name, err)
		}
		if image == "" {
			return nil, fmt.Errorf("could not build part %s: no image", p.Name)
		}
		images[p.Name] = image
	}
	return images, nil
}
