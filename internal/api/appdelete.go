package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/totp"
)

// deleteGrace, silmeden önce konteynere SIGTERM ile SIGKILL arasında
// verilen süredir.
//
// Boşaltma penceresinden (deploy.DefaultDrain.Grace) kısa tutulabilirdi
// ama tutulmadı: silinen uygulamanın da düzgün kapanma hakkı var ve
// aradaki fark yalnızca operatörün beklediği birkaç saniye.
const deleteGrace = 10 * time.Second

// DeleteApp, uygulamayı ve izlerini kaldırır.
//
// Sıra: ucuz retler → kod → (istendiyse) servislerin yedekleri → rota →
// konteynerler → servisler → kayıtlar. Retler kodu
// harcamaz: kurtarma kodu tek kullanımlık. Rota kalkmadan uygulama canlı sayılır
// ve yineleme yine kod ister; sonra düşen silme aynı komutla sürer.
func (s *Server) DeleteApp(
	ctx context.Context, req *kadranv1.DeleteAppRequest,
) (*kadranv1.DeleteAppResponse, error) {
	const action = "app.delete"

	appID := req.GetAppId()
	tgt := appTarget(appID)
	params := map[string]string{}
	release, err := s.acquireApp(ctx, appID)
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, err)
	}
	defer release()

	// Tanım silmeden önce okunuyor: kayıt gidince hangi hacimlerin diskte
	// kaldığını söyleyebilecek kimse kalmaz.
	app, err := s.store.GetApp(ctx, appID)
	if err != nil {
		_ = s.recordAction(ctx, action, tgt, params, auditFailure, "app not found")
		return nil, appError(err)
	}
	services, err := s.attachedServices(ctx, appID)
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, appError(err))
	}
	if req.GetServices() {
		params["services"] = strconv.Itoa(len(services))
		params["skip_backup"] = strconv.FormatBool(req.GetSkipBackup())
	}
	live, err := s.checkDeletable(ctx, appID, req.GetLive(), services, req.GetServices())
	if live != "" {
		params["live_release_id"] = live
	}
	if errors.Is(err, errDeleteRefused) {
		_ = s.recordAction(ctx, action, tgt, params, audit.OutcomeDenied, err.Error())
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, appError(err))
	}
	if err := s.proveDelete(ctx, live != ""); err != nil {
		return nil, err
	}
	if !req.GetSkipBackup() {
		if err := s.backupServices(ctx, appID, services); err != nil {
			return nil, s.completed(ctx, action, tgt, params, err)
		}
	}
	// Yarım kalan silme uygulamayı yeniden yayına sokmamalı.
	if err := s.store.DisableAutoDeploy(ctx, appID); err != nil {
		return nil, s.completed(ctx, action, tgt, params, err)
	}
	s.clearAutoAlarm(ctx, appID)
	if err := s.deletePreviews(ctx, app); err != nil {
		return nil, s.completed(ctx, action, tgt, params, err)
	}
	if live != "" {
		if err := s.takeOffline(ctx, app); err != nil {
			return nil, s.completed(ctx, action, tgt, params, err)
		}
	}

	removed, err := s.removeContainers(ctx, appID)
	params["containers_removed"] = strconv.FormatUint(uint64(removed), 10)
	if err != nil {
		// Kayıtlara DOKUNULMADI: komut yeniden çalıştırılabilir.
		return nil, s.completed(ctx, action, tgt, params, err)
	}

	// Hacim adlari SILMEDEN ONCE okunuyor: kayit gidince hangi hacimlerin
	// diskte kaldigini soyleyebilecek kimse kalmaz.
	kept := app.VolumeNames()
	for _, svc := range services {
		deleted, err := s.removeDatabase(ctx, svc.databaseService, appID, true)
		if err != nil {
			return nil, s.completed(ctx, action, tgt, params, err)
		}
		if deleted.DataVolume != "" {
			kept = append(kept, deleted.DataVolume)
		}
	}
	for _, state := range app.PartStates {
		kept = append(kept, state.RetiredVolumes...)
	}
	backups, err := s.store.ListAppBackups(ctx, appID)
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, err)
	}
	// Yedekler de uygulamadan sonra diskte kalır (K-197).
	disks := map[string]bool{}
	for _, b := range backups {
		for name := range b.Digests {
			disks[name] = true
		}
	}
	kept = slices.AppendSeq(kept, maps.Keys(disks))
	if len(kept) > 0 {
		params["volumes_kept"] = strconv.Itoa(len(kept))
	}

	counts, err := s.store.DeleteApp(ctx, appID)
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, err)
	}
	// Gözetmen yalnız canlı uygulamalara bakıyor; silinenin açık alarmını kimse
	// kapatmazdı. Alarm uygulamanın sırası tutulurken açılır: buradan sonra açılmaz.
	if s.alarms != nil {
		s.alarms.Clear(ctx, alarm.KindAppBackup+":"+appID)
		s.alarms.Clear(ctx, alarm.KindHealExhausted+":"+appID)
		s.alarms.Clear(ctx, alarm.KindAppCrashing+":"+appID)
		s.alarms.Clear(ctx, alarm.KindAppSlow+":"+appID)
		for _, p := range app.Parts {
			s.alarms.Clear(ctx, alarm.KindPartDown+":"+appID+":"+p.Name)
		}
	}
	params["releases_deleted"] = strconv.FormatUint(uint64(counts.Releases), 10)
	params["deployments_deleted"] = strconv.FormatUint(uint64(counts.Deployments), 10)

	if err := s.completed(ctx, action, tgt, params, nil); err != nil {
		return nil, err
	}
	return &kadranv1.DeleteAppResponse{
		AppId:              appID,
		ContainersRemoved:  removed,
		ReleasesDeleted:    counts.Releases,
		DeploymentsDeleted: counts.Deployments,
		VolumesKept:        kept,
	}, nil
}

// errDeleteRefused, sistemin durumu yüzünden reddedilen silme. İstek kusursuz
// olduğu için kod InvalidArgument değil FailedPrecondition.
var errDeleteRefused = errors.New("not deleted")

const msgLiveNeedsTOTP = "deleting a live app needs a code from your authenticator app, and TOTP is off on this server: run kadran totp enable first"

// checkDeletable, canlı sürümü (yoksa boş) döner ve silinemeyecek uygulamayı
// errDeleteRefused ile reddeder. Okunamayan durum silmeye izin değildir.
func (s *Server) checkDeletable(ctx context.Context, appID string, allowLive bool, services []attachedService, withServices bool) (string, error) {
	live := ""
	switch dep, err := s.store.ActiveDeployment(ctx, appID); {
	case err == nil:
		live = dep.ReleaseID
	case !errors.Is(err, store.ErrNoDeployment):
		return "", err
	}
	if live != "" && !allowLive {
		return live, fmt.Errorf("%w: the app has a live release (%s) and deleting it takes the site offline. "+
			"To do that anyway: kadran app delete -live %s (upgrade kadran if it has no -live option)", errDeleteRefused, live, appID)
	}
	// Veritabanı ListReplicas'ta görünmüyor. Kayıtlar silinince ona ulaşan
	// app_id de giderdi: çalışan, sahipsiz bir veritabanı kalırdı (K-171).
	if len(services) > 0 && !withServices {
		return live, fmt.Errorf("%w: the app has a %s — remove it first with: %s %s, or remove everything at once with the -services option",
			errDeleteRefused, services[0].name, services[0].command, appID)
	}
	return live, nil
}

// proveDelete, silmenin istediği taze kodu denetler: canlı uygulamada her
// oturum seçeneğinde, ötekinde yalnız 7 günlük oturumda (K-177). TOTP kapalıyken
// canlı uygulama silinemez (K-181).
func (s *Server) proveDelete(ctx context.Context, live bool) error {
	st, err := s.readTOTP(ctx)
	if err != nil {
		return err
	}
	if !st.Enabled() {
		if live {
			return status.Error(codes.FailedPrecondition, msgLiveNeedsTOTP)
		}
		return nil
	}
	// Uygulamanın sırası beklenirken oturum seçeneği değişmiş olabilir: kapıdan
	// geçen jeton bu okumada artık geçersizdir.
	caller, _ := callerFromContext(ctx)
	if err := s.verifySession(ctx, caller.Identity, kadranv1.KadranService_DeleteApp_FullMethodName, st); err != nil {
		return err
	}
	if !live && st.Policy == totp.PolicyEightHours {
		return nil
	}
	return s.demandFreshCode(ctx, caller.Identity.Fingerprint, st)
}

// takeOffline, rotayı vekilden kaldırır, sonra canlı sürümü kapatır. Rota
// dururken silinen konteyner, alan adını 502'ye düşürürdü.
//
// Alan adı boş kayıtta da vekile gidilir: `app update -domain ""` kaydı önce
// yazar, vekile ulaşamadıysa eski rota hâlâ orada.
func (s *Server) takeOffline(ctx context.Context, app store.App) error {
	closeRelease := func(ctx context.Context) error { return s.store.ClearActiveRelease(ctx, app.ID) }
	if err := s.reconciler.TakeOffline(ctx, app.ID, closeRelease); err != nil {
		// Unavailable değil: masaüstü onu kopan bağlantı sayıp SSH'ı kapatıyor.
		return status.Errorf(codes.Internal, "not deleted: %s could not be taken off the reverse proxy. Cause: %v", app.ID, err)
	}
	return nil
}

// attachedService, uygulamaya bağlı bir Postgres ya da Redis.
type attachedService struct {
	databaseService
	name, command string
	// ready: kaydı var ve kurulumu bitmiş; yalnız böylesi yedeklenebilir.
	ready bool
}

// attachedServices, uygulamanın Postgres'ini ve Redis'ini bulur. Kayda VE
// konteynerlere bakar: yalnız biri kalmış olabilir. Kayıt konteynerden önce
// yazılıyor, konteyner de geri yüklenen eski bir kontrol veritabanında kayıtsız
// kalabilir.
func (s *Server) attachedServices(ctx context.Context, appID string) ([]attachedService, error) {
	containers, err := s.exec.ListDatabase(ctx, appID)
	if err != nil {
		return nil, err
	}
	var out []attachedService
	for _, kind := range []struct {
		attachedService
		records *store.Databases
		redis   bool
	}{
		{attachedService{databaseService: s.databases, name: "database", command: "kadran db delete"}, s.store.Postgres(), false},
		{attachedService{databaseService: s.redis, name: "Redis server", command: "kadran redis delete"}, s.store.Redis(), true},
	} {
		db, err := kind.records.GetDatabase(ctx, appID)
		if err != nil && !errors.Is(err, store.ErrNoDatabase) {
			return nil, err
		}
		running := slices.ContainsFunc(containers, func(c execclient.Replica) bool { return appdb.IsRedis(c.ReleaseID) == kind.redis })
		if err == nil || running {
			kind.ready = err == nil && db.Status == store.DatabaseReady
			out = append(out, kind.attachedService)
		}
	}
	return out, nil
}

// backupServices, hiçbir şey kaldırılmadan bütün servislerin son yedeğini alır:
// ikincisi alınamazsa birincisi de yerinde kalır.
func (s *Server) backupServices(ctx context.Context, appID string, services []attachedService) error {
	for _, svc := range services {
		if !svc.ready {
			continue
		}
		if _, err := s.backupDatabase(ctx, svc.databaseService, appID); err != nil {
			return status.Errorf(codes.FailedPrecondition, "the final backup of the %s failed, so nothing was removed (%s) — "+
				"to remove everything without it, add -skip-backup", svc.name, status.Convert(err).Message())
		}
	}
	return nil
}

// removeContainers, uygulamanın bütün SÜRÜM konteynerlerini durdurup siler.
// Veritabanı ve Redis bunlardan değil (DeleteApp).
//
// Sürümler kontrol düzleminden değil, HOST'tan okunuyor: gerçek olan
// orada duran konteynerler. Kayıtlarda olmayan bir konteyner (elle
// yaratılmış, göç sırasında kalmış) de böylece temizleniyor.
func (s *Server) removeContainers(ctx context.Context, appID string) (uint32, error) {
	reps, err := s.exec.ListReplicas(ctx, appID)
	if err != nil {
		return 0, fmt.Errorf("could not list containers: %w", err)
	}

	parts, err := s.exec.ListParts(ctx, appID)
	if err != nil {
		return 0, fmt.Errorf("could not list parts: %w", err)
	}
	replicas := map[string][]uint32{}
	for _, r := range slices.Concat(reps, parts) {
		replicas[r.ReleaseID] = append(replicas[r.ReleaseID], r.Index)
	}

	var removed uint32
	// Sıra belirleyici olsun: aynı girdi aynı denetim kaydını üretmeli.
	for _, relID := range slices.Sorted(maps.Keys(replicas)) {
		// Replikalar tek tek: executor çağrısının süresi TEK kapanmaya göre.
		// StopRelease onları o süre içinde art arda durdururdu; kapanmaya
		// direnen yedi replika çağrıyı yarıda bırakırdı.
		for _, index := range replicas[relID] {
			if _, err := s.exec.StopReplica(ctx, appID, relID, index, deleteGrace); err != nil {
				return removed, fmt.Errorf("could not stop release %s: %w", relID, err)
			}
		}
		n, err := s.exec.RemoveRelease(ctx, appID, relID)
		if err != nil {
			return removed, fmt.Errorf("could not remove release %s: %w", relID, err)
		}
		removed += n
	}
	return removed, nil
}
