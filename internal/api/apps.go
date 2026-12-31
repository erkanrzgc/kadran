package api

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// CreateApp, yeni bir uygulama tanımı kaydeder.
func (s *Server) CreateApp(
	ctx context.Context, req *kadranv1.CreateAppRequest,
) (*kadranv1.CreateAppResponse, error) {
	const action = "app.create"

	spec := req.GetSpec()
	tgt := appTarget(spec.GetAppId())
	params := appAuditParams(spec)

	if reservedPreview.MatchString(spec.GetAppId()) || spec.GetPreviews() != nil || spec.GetPreviewOf() != "" || spec.GetPreviewBranch() != "" {
		return nil, s.denied(ctx, action, tgt, params, errors.New("preview slots are reserved; use app update -previews on the parent app"))
	}
	spec, err := withImageSource(spec)
	if err != nil {
		return nil, s.denied(ctx, action, tgt, params, err)
	}
	if err := validateAppSpec(spec); err != nil {
		return nil, s.denied(ctx, action, tgt, params, err)
	}
	if err := validateNewVolumeNames(spec.GetVolumes()); err != nil {
		return nil, s.denied(ctx, action, tgt, params, err)
	}

	release, err := s.acquireApp(ctx, spec.GetAppId())
	if err != nil {
		return nil, s.completed(ctx, action, tgt, params, err)
	}
	defer release()

	app, opErr := s.store.CreateApp(ctx, appFromProto(spec))
	if err := s.completed(ctx, action, tgt, params, opErr); err != nil {
		return nil, appError(err)
	}
	return &kadranv1.CreateAppResponse{App: appToProto(app)}, nil
}

// ListApps, tanımlı uygulamaları döner. Salt okunur: zincire yazılmaz.
func (s *Server) ListApps(
	ctx context.Context, _ *kadranv1.ListAppsRequest,
) (*kadranv1.ListAppsResponse, error) {
	apps, err := s.store.ListApps(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "could not read apps: %v", err)
	}

	states, err := s.store.AutoDeploys(ctx)
	if err != nil {
		return nil, appError(err)
	}
	byID := make(map[string]store.AutoDeploy, len(states))
	for _, a := range states {
		byID[a.AppID] = a
	}
	out := make([]*kadranv1.App, 0, len(apps))
	for _, a := range apps {
		item := appToProto(a)
		item.AutoDeploy = autoProto(byID[a.ID])
		out = append(out, item)
	}
	return &kadranv1.ListAppsResponse{Apps: out}, nil
}

// GetApp, tek bir uygulamayı ve sürüm geçmişini döner. Salt okunur.
func (s *Server) GetApp(
	ctx context.Context, req *kadranv1.GetAppRequest,
) (*kadranv1.GetAppResponse, error) {
	app, err := s.store.GetApp(ctx, req.GetAppId())
	if err != nil {
		return nil, appError(err)
	}

	releases, err := s.store.ListReleases(ctx, app.ID, int(req.GetReleaseLimit()))
	if err != nil {
		return nil, status.Errorf(codes.Internal, "could not read releases: %v", err)
	}

	out := make([]*kadranv1.Release, 0, len(releases))
	for _, r := range releases {
		out = append(out, releaseToProto(r))
	}

	// Canlı sürüm ayrıca okunuyor: sürümün durumu derlemenin durumu,
	// trafiğin nereye gittiği değil (K-112). Aktif dağıtım yoksa bu bir
	// hata DEĞİL — hiç dağıtılmamış uygulama geçerli bir durum.
	active := ""
	d, err := s.store.ActiveDeployment(ctx, app.ID)
	switch {
	case err == nil:
		active = d.ReleaseID
		// Varsayılan geçmişte mağazanın yeniden dağıtacağı sürüm de bulunur.
		// Açıkça istenen satır sınırını değiştirmiyoruz.
		if req.GetReleaseLimit() == 0 && !slices.ContainsFunc(out, func(r *kadranv1.Release) bool { return r.GetReleaseId() == active }) {
			live, err := s.store.GetRelease(ctx, app.ID, active)
			if err != nil {
				return nil, status.Errorf(codes.Internal, "could not read the live release: %v", err)
			}
			out = append(out, releaseToProto(live))
		}
	case !errors.Is(err, store.ErrNoDeployment):
		return nil, status.Errorf(codes.Internal, "could not read the live release: %v", err)
	}

	// Alan HER ZAMAN gönderiliyor, boş olsa da: yokluğu "sunucu bu bilgiyi
	// bilmiyor (eski sürüm)" demek ve CLI onu ayrı basıyor (api.proto).
	item, err := s.appWithAuto(ctx, app)
	if err != nil {
		return nil, err
	}
	if err := advertiseServices(ctx); err != nil {
		return nil, err
	}
	return &kadranv1.GetAppResponse{
		App: item, Releases: out, ActiveReleaseId: &active, Parts: s.partStatus(ctx, app),
	}, nil
}

// ── Dönüşümler ───────────────────────────────────────────────────────
//
// internal/pbconv'a KONULMADI ve konulmamalı: o paket kadran-exec'in içe
// aktarma grafiğinde ve ayrıcalıklı yüzey bütçesine yazılıyor
// (scripts/check-exec-surface.sh). Yalnızca kadrand'nin kullandığı
// dönüştürücüleri oraya koymak, root süreçle hiç ilgisi olmayan kodu
// root bütçesinden harcamak olurdu — ölçüldü: bütçede 6 satır kalmıştı.

func appFromProto(spec *kadranv1.AppSpec) store.App {
	l := spec.GetLimits()
	return store.App{
		ID:                spec.GetAppId(),
		Parts:             partsFromProto(spec.GetParts()),
		SleepAfterMinutes: spec.GetSleepAfterMinutes(),
		RequestLimit:      spec.GetRequestLimit(),
		Pages:             pagesFromProto(spec.GetPages()),

		StartSeconds:   spec.GetStartSeconds(),
		StopFirst:      spec.GetStopFirst(),
		DailyBackup:    spec.GetDailyBackup(),
		Image:          spec.GetImage(),
		ImageUser:      spec.GetImageUser(),
		PreDeploy:      spec.GetPreDeploy(),
		PostDeploy:     spec.GetPostDeploy(),
		Build:          buildFromProto(spec.GetBuild()),
		GitHost:        spec.GetGitHost(),
		GitOwner:       spec.GetGitOwner(),
		GitRepo:        spec.GetGitRepo(),
		GitBranch:      spec.GetGitBranch(),
		DockerfilePath: spec.GetDockerfilePath(),
		BuildArgs:      spec.GetBuildArgs(),
		Env:            spec.GetEnv(),
		Volumes:        volumesFromProto(spec.GetVolumes()),
		ContainerPort:  spec.GetContainerPort(),
		Replicas:       spec.GetReplicas(),
		HealthPath:     spec.GetHealthPath(),
		Domain:         spec.GetDomain(),
		WWW:            spec.GetWww(),
		Redirects:      spec.GetRedirects(),
		Gate:           spec.GetGate(),
		MemoryBytes:    l.GetMemoryBytes(),
		CPUMillis:      l.GetCpuMillis(),
		BlkioWeight:    l.GetBlkioWeight(),
	}
}

func appToProto(a store.App) *kadranv1.App {
	return &kadranv1.App{
		AsleepSinceUnix: a.AsleepSince,
		AutoDeploy:      &kadranv1.AutoDeploy{},
		Spec: &kadranv1.AppSpec{
			AppId:             a.ID,
			Parts:             partsToProto(a.Parts),
			SleepAfterMinutes: a.SleepAfterMinutes,
			RequestLimit:      a.RequestLimit,
			Pages:             pagesToProto(a.Pages),
			Previews:          previewProto(a.Previews),
			PreviewOf:         a.PreviewOf,
			PreviewBranch:     a.PreviewBranch,

			StartSeconds:   proto.Uint32(a.StartSeconds),
			StopFirst:      proto.Bool(a.StopFirst),
			DailyBackup:    proto.Bool(a.DailyBackup),
			Image:          a.Image,
			ImageUser:      a.ImageUser,
			PreDeploy:      a.PreDeploy,
			PostDeploy:     a.PostDeploy,
			Build:          buildToProto(a.Build),
			GitHost:        a.GitHost,
			GitOwner:       a.GitOwner,
			GitRepo:        a.GitRepo,
			GitBranch:      a.GitBranch,
			DockerfilePath: a.DockerfilePath,
			BuildArgs:      a.BuildArgs,
			Env:            envNamesOnly(a.Env),
			Volumes:        volumesToProto(a.Volumes),
			ContainerPort:  a.ContainerPort,
			Replicas:       a.Replicas,
			HealthPath:     a.HealthPath,
			Domain:         a.Domain,
			// Her zaman dolu: yokluğu "eski sunucu" demek (yeni sunucunun işareti).
			Www:       proto.Bool(a.WWW),
			Redirects: a.Redirects,
			Gate:      proto.String(a.Gate),
			Limits: &kadranv1.ResourceLimits{
				MemoryBytes: a.MemoryBytes,
				CpuMillis:   a.CPUMillis,
				BlkioWeight: a.BlkioWeight,
			},
		},
		CreatedAt:    timestamppb.New(a.CreatedAt),
		UpdatedAt:    timestamppb.New(a.UpdatedAt),
		ReleaseCount: a.ReleaseSeq,
	}
}

// envNamesOnly, ortam değişkenlerinin yalnız ADLARINI döndürür (K-123).
//
// Depodaki değerler executor'ın anahtarıyla mühürlü; daemon onları açamaz
// ve istemciye mühürlü metni vermenin de bir yararı yok. `app show --json`
// bu yüzden değerleri boş gösteriyor. İstemciler değerleri okuyup geri
// göndermiyor (CLI ve masaüstü okundu); boş değer sessiz silmeye yol
// açmıyor.
func envNamesOnly(env map[string]string) map[string]string {
	out := make(map[string]string, len(env))
	for k := range env {
		out[k] = ""
	}
	return out
}

func releaseToProto(r store.Release) *kadranv1.Release {
	out := &kadranv1.Release{
		ReleaseId: r.ID,
		AppId:     r.AppID,
		CommitSha: r.CommitSHA,
		Status:    kadranv1.ReleaseStatus(r.Status),
		ImageId:   r.ImageID,
		StartedAt: timestamppb.New(r.StartedAt),
		Detail:    r.Detail,
		Image:     r.Image,
	}
	// Bitmemiş sürümde alan HİÇ doldurulmaz. timestamppb.New(zero) 1970'i
	// üretirdi ve arayüzde "1 Ocak 1970'te bitti" diye görünürdü.
	if !r.FinishedAt.IsZero() {
		out.FinishedAt = timestamppb.New(r.FinishedAt)
	}
	return out
}

// ── Denetim ve hata eşleme ───────────────────────────────────────────

func appTarget(appID string) string { return "app/" + appID }

// appAuditParams, uygulama tanımının denetime yazılacak alanlarıdır.
//
// Kaynak üçlüsü ve yapılandırma AÇIK yazılır: denetimin işi "hangi
// tanım kaydedildi" sorusunu yanıtlamak. Derleme argümanlarının
// DEĞERLERİ yazılmaz — redactSensitive recordAction içinde uygulanıyor,
// ama burada adları da ayrıca ayrıştırılmıyor: değer hiç girmiyor.
func appAuditParams(spec *kadranv1.AppSpec) map[string]string {
	params := map[string]string{
		"source":        spec.GetGitHost() + "/" + spec.GetGitOwner() + "/" + spec.GetGitRepo(),
		"branch":        spec.GetGitBranch(),
		"start_seconds": strconv.FormatUint(uint64(spec.GetStartSeconds()), 10),
		"stop_first":    strconv.FormatBool(spec.GetStopFirst()),
		"daily_backup":  strconv.FormatBool(spec.GetDailyBackup()),
		"domain":        spec.GetDomain(),
		"www":           strconv.FormatBool(spec.GetWww()),
		"port":          strconv.FormatUint(uint64(spec.GetContainerPort()), 10),
		"replicas": strconv.FormatUint(
			uint64(spec.GetReplicas()), 10),
	}
	auditCommand(params, "pre_deploy", spec.GetPreDeploy())
	auditCommand(params, "post_deploy", spec.GetPostDeploy())
	auditBuild(params, spec.GetBuild())
	if n := spec.GetSleepAfterMinutes(); n != 0 {
		params["sleep_after_minutes"] = strconv.FormatUint(uint64(n), 10)
	}
	if n := spec.GetRequestLimit(); n != 0 {
		params["request_limit"] = strconv.FormatUint(uint64(n), 10)
	}
	if len(spec.GetRedirects()) > 0 {
		params["redirects"] = strings.Join(spec.GetRedirects(), ",")
	}
	if spec.GetGate() != "" {
		params["protection"] = "on"
	}
	if spec.GetImage() != "" {
		params["image"], params["image_user"] = auditImage(spec.GetImage()), spec.GetImageUser()
	}
	for k := range spec.GetBuildArgs() {
		params["build_arg."+k] = "[REDACTED]"
	}
	for _, p := range spec.GetParts().GetItems() {
		for key := range p.GetEnv() {
			params["part."+p.GetName()+".env."+key] = "[REDACTED]"
		}
	}
	for k := range spec.GetEnv() {
		params["env."+k] = "[REDACTED]"
	}
	// Hacim adi ve baglama noktasi SIR DEGIL: "hangi disk nereye
	// baglandi" sorusu denetlenebilir kalmali. Host yolu ise hicbir
	// yerde gecmiyor -- kayitta gorunmesi, onun istekten geldigi
	// izlenimini yaratirdi. Yolu executor kuruyor.
	for _, v := range spec.GetVolumes() {
		params["volume."+v.GetName()] = v.GetMountPath()
	}
	return params
}

// appError, depo hatalarını gRPC kodlarına çevirir.
//
// Eşleme AÇIK tutuluyor: her şeyi Internal döndürmek, "böyle bir
// uygulama yok" ile "veritabanı bozuk" durumlarını istemci için
// ayırt edilemez yapardı.
func appError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrAppNotFound), errors.Is(err, store.ErrReleaseNotFound),
		errors.Is(err, store.ErrNoDatabase):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, store.ErrAppExists), errors.Is(err, store.ErrDatabaseExists):
		return status.Error(codes.AlreadyExists, err.Error())
	// ⚠ ErrAppExists ile AYNI kola konulmadı. İkisi de AlreadyExists'e
	// düşüyor ama farklı şeyler söylüyorlar: biri "bu kimlik dolu", öteki
	// "bu alan adı BAŞKA bir uygulamada". Tek kola indirgemek, ileride
	// biri farklı bir kod alması gerektiğinde ayrımın kaybolduğu yer
	// olurdu — ve mesajlar zaten farklı, yani kullanıcı ikisini ayırt
	// edebiliyor.
	case errors.Is(err, store.ErrDomainTaken), errors.Is(err, store.ErrNameTaken):
		return status.Error(codes.AlreadyExists, err.Error())
	// ⚠ NotFound DEĞİL, FailedPrecondition. Uygulama VAR; eksik olan onun
	// durumu — henüz dağıtılmamış ya da geri alınacak bir öncesi yok.
	// NotFound'a düşürmek, "böyle bir uygulama yok" ile karıştırılırdı ve
	// kullanıcı yazım hatası aramaya başlardı.
	case errors.Is(err, store.ErrNoDeployment), errors.Is(err, store.ErrNoPreviousDeployment),
		errors.Is(err, store.ErrAppHasDatabase), errors.Is(err, store.ErrDatabaseURLTaken):
		return status.Error(codes.FailedPrecondition, err.Error())
	case status.Code(err) != codes.Unknown:
		// Zaten bir gRPC hatası (ör. denetim kaydı yazılamadı).
		return err
	default:
		return status.Error(codes.Internal, err.Error())
	}
}

// volumesFromProto, kullaniciya gorunen hacimleri depo tipine cevirir.
//
// Donusum ACIK: proto tipini dogrudan depoya tasimak, kullaniciya gorunen
// sozlesmenin degismesi hâlinde diskteki bicimi de sessizce degistirirdi.
func volumesFromProto(in []*kadranv1.AppVolume) []store.VolumeMount {
	if len(in) == 0 {
		return nil
	}
	out := make([]store.VolumeMount, 0, len(in))
	for _, v := range in {
		out = append(out, store.VolumeMount{
			Name:      v.GetName(),
			MountPath: v.GetMountPath(),
			ReadOnly:  v.GetReadOnly(),
		})
	}
	return out
}

// volumesToProto, depo tipini kullaniciya gorunen tipe cevirir.
func volumesToProto(in []store.VolumeMount) []*kadranv1.AppVolume {
	if len(in) == 0 {
		return nil
	}
	out := make([]*kadranv1.AppVolume, 0, len(in))
	for _, v := range in {
		out = append(out, &kadranv1.AppVolume{
			Name:      v.Name,
			MountPath: v.MountPath,
			ReadOnly:  v.ReadOnly,
		})
	}
	return out
}
