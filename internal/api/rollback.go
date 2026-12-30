package api

import (
	"context"
	"log/slog"
	"strconv"

	"github.com/erkanrzgc/kadran/internal/deploy"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// Rollback, trafiği bir önceki aktif sürüme geri çevirir.
//
// ── Akış ────────────────────────────────────────────────────────────
//
//	canlı sürümü oku → geçmişten hedefi bul → hedef sürüm satırını oku →
//	replikaları çalışır hâle getir → KAPI → aktif sürümü yaz → uzlaştır →
//	boşaltma → eskiyi durdur
//
// Son beş adım dağıtımla AYNI koddan geçiyor (deploy.switchTraffic); sıra
// orada gerekçelendirilmiş ve burada tekrarlanmıyor.
//
// ── Hiçbir şey DERLENMİYOR ──────────────────────────────────────────
//
// Hedef sürümün imajı zaten var ve konteynerleri çoğu zaman durmuş hâlde
// bekliyor (K-061: boşaltma durdurur, silmez). Bu yüzden geri alma
// saniyeler sürer — Faz 1'in 5. kabul ölçütünün istediği de budur.
// Konteyner kaybolmuşsa imajdan kurulur ve yanıt bunu `recreated` ile
// söyler.
//
// ── Kapı geri almada da işliyor ─────────────────────────────────────
//
// "Bu sürüm daha önce çalışıyordu" bir sağlık kanıtı değildir. Kapıyı
// atlamak, geri almayı siteyi kurtaran değil ikinci kez düşüren işleme
// çevirirdi.
func (s *Server) Rollback(
	ctx context.Context, req *kadranv1.RollbackRequest,
) (*kadranv1.RollbackResponse, error) {
	const action = "app.rollback"

	appID := req.GetAppId()
	tgt := appTarget(appID)
	params := map[string]string{}
	release, err := s.acquireApp(ctx, appID)
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, err)
	}
	defer release()

	app, err := s.store.GetApp(ctx, appID)
	if err != nil {
		_ = s.recordAction(ctx, action, tgt, params, auditFailure, "app not found")
		return nil, appError(err)
	}

	// Çağrıdan ÖNCE canlı olan sürüm. Yanıtta dönüyor çünkü operatörün
	// doğrulaması gereken şey "komut hata vermedi" değil, trafiğin nereden
	// nereye taşındığı.
	live, err := s.store.ActiveDeployment(ctx, appID)
	if err != nil {
		_ = s.recordAction(ctx, action, tgt, params, auditFailure, "no active release")
		return nil, appError(err)
	}
	params["from_release_id"] = live.ReleaseID

	targetID, err := s.store.PreviousActiveRelease(ctx, appID)
	if err != nil {
		_ = s.recordAction(ctx, action, tgt, params, auditFailure,
			"no previous release to roll back to")
		return nil, appError(err)
	}
	params["to_release_id"] = targetID
	tgt = releaseTarget(appID, targetID)

	// Sürüm satırı gerekiyor: konteyner kaybolmuşsa imajdan kurmak için
	// commit sha lazım. Ayrıca bu okuma, geçmişin gösterdiği sürümün
	// GERÇEKTEN var olduğunu doğruluyor.
	rel, err := s.store.GetRelease(ctx, appID, targetID)
	if err != nil {
		_ = s.recordAction(ctx, action, tgt, params, auditFailure, "could not read the target release")
		return nil, appError(err)
	}

	if app.AsleepSince != 0 {
		parts := deploy.Parts{Exec: s.exec, Store: s.store}
		if err := parts.ResumeAll(ctx, app); err != nil {
			return nil, s.completed(ctx, action, tgt, params, err)
		}
	}
	recreated, err := s.rollout.Rollback(ctx, app, rel)
	params["recreated"] = strconv.FormatBool(recreated)
	if err != nil {
		skipped, warningOnly := unrelatedSkippedRoutes(err, app.ID)
		if !warningOnly {
			return nil, s.completed(ctx, action, tgt, params, err)
		}
		// Bu sürüm canlıya ÇIKTI; rotalanamayan BAŞKA uygulamalar var.
		// Geri almayı başarısız saymak yanlış olurdu ama sessiz kalmak da:
		// operatörün bunu görmesi gerekiyor.
		slog.Warn("rollback finished but some apps could not be routed",
			"app", app.ID, "release", rel.ID, "detail", skipped.Error())
		params["skipped_routes"] = skipped.Error()
	}

	s.clearAutoAlarm(ctx, appID)
	if err := s.completed(ctx, action, tgt, params, nil); err != nil {
		return nil, err
	}
	return &kadranv1.RollbackResponse{
		AppId:         appID,
		FromReleaseId: live.ReleaseID,
		ToReleaseId:   rel.ID,
		Recreated:     recreated,
	}, nil
}
