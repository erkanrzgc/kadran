package api

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/totp"
)

// ── Taze kod (K-177) ──────────────────────────────────────────────────
//
// 7 günlük oturumda geri alınamaz işlemler her seferinde yeni bir kod ister:
// çalınmış bir oturum okuyabilir, yayın yapabilir ve uygulama ayarını
// değiştirebilir ama uygulamayı, veritabanını ve yedekleri silemez. 8 saatlik
// oturumda istenmez.

// msgNeedsFreshCode; istemci (client.IsFreshCodeError) başına bakıyor.
const msgNeedsFreshCode = "fresh code needed: this action needs a current code from your authenticator app or a recovery code (upgrade kadran if it does not ask for one)"

// freshCode, her yöntemin taze kod isteyip istemediği. Her yöntem burada
// yazılı olmalı; test eksik kalanı bulur, needsFreshCode da onu İSTER sayar.
//
// TOTP'yi kuran, kapatan ve seçeneği değiştiren yöntemler false: onlar kodu
// istek gövdesinde kendileri, her seçenekte istiyor.
var freshCode = map[string]bool{
	kadranv1.KadranService_DeleteDatabase_FullMethodName:   true,
	kadranv1.KadranService_RestoreApp_FullMethodName:       true,
	kadranv1.KadranService_BackupApp_FullMethodName:        true,
	kadranv1.KadranService_ListAppBackups_FullMethodName:   false,
	kadranv1.KadranService_ListAppFiles_FullMethodName:     false,
	kadranv1.KadranService_ReadAppFile_FullMethodName:      false,
	kadranv1.KadranService_RestoreDatabase_FullMethodName:  true,
	kadranv1.KadranService_UpgradeDatabase_FullMethodName:  true,
	kadranv1.KadranService_DeleteRedis_FullMethodName:      true,
	kadranv1.KadranService_RestoreRedis_FullMethodName:     true,
	kadranv1.KadranService_UpgradeRedis_FullMethodName:     true,
	kadranv1.KadranService_DisconnectGitHub_FullMethodName: true,
	// Yalnız en yeni yedekler saklanır: art arda yedek almak eskileri siler.
	kadranv1.KadranService_CreateBackup_FullMethodName:   true,
	kadranv1.KadranService_BackupDatabase_FullMethodName: true,
	kadranv1.KadranService_BackupRedis_FullMethodName:    true,
	// Tamamlanan yeni bağlantı eskisinin yerine geçer.
	kadranv1.KadranService_StartGitHubConnect_FullMethodName: true,
	kadranv1.KadranService_SetAutoDeploy_FullMethodName:      true,

	// Kodu işleyicisi istiyor (proveDelete): canlı uygulamada her seçenekte.
	kadranv1.KadranService_DeleteApp_FullMethodName: false,

	kadranv1.KadranService_Ping_FullMethodName:                  false,
	kadranv1.KadranService_GetSystemInfo_FullMethodName:         false,
	kadranv1.KadranService_ListAuditRecords_FullMethodName:      false,
	kadranv1.KadranService_VerifyAuditChain_FullMethodName:      false,
	kadranv1.KadranService_GetResourceUsage_FullMethodName:      false,
	kadranv1.KadranService_GetTraffic_FullMethodName:            false,
	kadranv1.KadranService_GetHistory_FullMethodName:            false,
	kadranv1.KadranService_CreateApp_FullMethodName:             false,
	kadranv1.KadranService_UpdateApp_FullMethodName:             false,
	kadranv1.KadranService_ListApps_FullMethodName:              false,
	kadranv1.KadranService_GetApp_FullMethodName:                false,
	kadranv1.KadranService_Deploy_FullMethodName:                false,
	kadranv1.KadranService_StreamLogs_FullMethodName:            false,
	kadranv1.KadranService_Rollback_FullMethodName:              false,
	kadranv1.KadranService_PruneApp_FullMethodName:              false,
	kadranv1.KadranService_CreateDatabase_FullMethodName:        false,
	kadranv1.KadranService_GetDatabase_FullMethodName:           false,
	kadranv1.KadranService_ListDatabaseBackups_FullMethodName:   false,
	kadranv1.KadranService_CreateRedis_FullMethodName:           false,
	kadranv1.KadranService_GetRedis_FullMethodName:              false,
	kadranv1.KadranService_ListRedisBackups_FullMethodName:      false,
	kadranv1.KadranService_ListBackups_FullMethodName:           false,
	kadranv1.KadranService_ListAlarms_FullMethodName:            false,
	kadranv1.KadranService_Login_FullMethodName:                 false,
	kadranv1.KadranService_BeginTotpEnrollment_FullMethodName:   false,
	kadranv1.KadranService_ConfirmTotpEnrollment_FullMethodName: false,
	kadranv1.KadranService_DisableTotp_FullMethodName:           false,
	kadranv1.KadranService_GetTotpStatus_FullMethodName:         false,
	kadranv1.KadranService_SetSessionPolicy_FullMethodName:      false,
	kadranv1.KadranService_GetGitHubStatus_FullMethodName:       false,
	kadranv1.KadranService_GetGitLabStatus_FullMethodName:       false,
	kadranv1.KadranService_ResolveGitHubBranch_FullMethodName:   false,
	kadranv1.KadranService_InspectBuild_FullMethodName:          false,
}

func needsFreshCode(method string) bool {
	needs, listed := freshCode[method]
	return needs || !listed
}

// checkFreshCode, oturumu geçerli bulunan çağrıdan gerekiyorsa taze kod ister.
func (s *Server) checkFreshCode(ctx context.Context, fp, method string, st store.TOTPState) error {
	// Yalnız bilinen kısa seçenek muaf: tanınmayan değer kod ister.
	if st.Policy == totp.PolicyEightHours || !needsFreshCode(method) {
		return nil
	}
	return s.demandFreshCode(ctx, fp, st)
}

// demandFreshCode, çağrının taşıdığı taze kodu ya da kurtarma kodunu doğrular.
// Kod tek kullanımlık ve girişle aynı kilide sayılır.
func (s *Server) demandFreshCode(ctx context.Context, fp string, st store.TOTPState) error {
	md, _ := metadata.FromIncomingContext(ctx)
	if len(md.Get(totp.CodeMetadataKey)) > 1 || len(md.Get(totp.RecoveryMetadataKey)) > 1 {
		return status.Error(codes.InvalidArgument, msgOneProof)
	}
	p := newProof(single(md, totp.CodeMetadataKey), single(md, totp.RecoveryMetadataKey))
	if p.empty() {
		return status.Error(codes.Unauthenticated, msgNeedsFreshCode)
	}
	return s.stepUp(ctx, "auth.fresh_code", msgNeedsFreshCode, fp, st, p, s.now())
}

// single, anahtarın tek değerini döner; yoksa ya da birden çoksa boş.
func single(md metadata.MD, key string) string {
	v := md.Get(key)
	if len(v) != 1 {
		return ""
	}
	return v[0]
}
