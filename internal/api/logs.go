package api

import (
	"context"
	"slices"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// maxTailLines, geçmişten istenebilecek azami satır sayısıdır.
//
// Sınırsız bırakmak, aylardır koşan bir konteynerin bütün geçmişini tek
// istekte executor'dan kadrand'ye, oradan SSH üzerinden istemciye
// pompalamak demekti. Sınır kaba ama gerçek: 10.000 satır bir teşhis
// için fazlasıyla yeter, gigabaytlık bir akışı ise engeller.
const maxTailLines = 10_000

// StreamLogs, uygulamanın CANLI sürümünün çıktısını akıtır.
//
// ── Sürümü sunucu buluyor ───────────────────────────────────────────
//
// İstek yalnızca `app_id` taşıyor. Aktif sürüm dağıtım kaydında duruyor
// ve onu burada okumak, istemcinin bayat bir sürüm kimliği göndermesini
// imkânsız kılıyor: kullanıcı `app show` çıktısından bir sürüm kopyalayıp
// komutu çalıştırana kadar dağıtım değişmiş olabilirdi.
//
// ── Neden denetim zincirine YAZILMIYOR ──────────────────────────────
//
// Günlük okumak durum DEĞİŞTİRMEYEN bir işlem ve zincir yıkıcı eylemler
// için var. Her `logs -f` çağrısını yazmak, zinciri asıl aradığın
// kayıtların görünmez olacağı kadar gürültüyle doldururdu — `audit list`
// zaten sayfalı ve varsayılanı 50 satır.
//
// ⚠ Bu bir TERCİH, bir unutma değil: okuma erişimi zaten `kadran-client`
// grubuyla sınırlı ve o sınır SO_PEERCRED ile bağlantı kurulurken
// uygulanıyor. Kimin okuduğu sorusu gerekirse ayrı bir okuma günlüğü
// ister; append-only zincire karıştırmak yanlış yer olurdu.
func (s *Server) StreamLogs(
	req *kadranv1.StreamLogsRequest,
	stream grpc.ServerStreamingServer[kadranv1.StreamLogsResponse],
) error {
	ctx := stream.Context()
	appID := req.GetAppId()

	app, err := s.store.GetApp(ctx, appID)
	if err != nil {
		return appError(err)
	}

	tail := min(req.GetTailLines(), maxTailLines)

	// Parçanın günlüğü canlı sürüm istemez: uygulama çoğu zaman tam da
	// parçası açılmadığı için yayında değildir.
	if name := req.GetPart(); name != "" {
		if !slices.ContainsFunc(app.Parts, func(p store.AppPart) bool { return p.Name == name }) {
			return status.Errorf(codes.NotFound, "%s has no side service named %q", appID, name)
		}
		return s.forwardLogs(ctx, stream, execclient.LogOptions{
			AppID: appID, ReleaseID: appdb.PartPrefix + name, Replica: app.PartStates[name].Index,
			TailLines: tail, Follow: req.GetFollow(),
		})
	}

	// Canlı sürüm YOKSA bu bir argüman hatası değil, durum hatası:
	// istek kusursuz, henüz dağıtılmamış bir uygulamanın günlüğü yok.
	// appError bu ayrımı ErrNoDeployment için zaten yapıyor.
	live, err := s.store.ActiveDeployment(ctx, appID)
	if err != nil {
		return appError(err)
	}

	return s.forwardLogs(ctx, stream, execclient.LogOptions{
		AppID:     appID,
		ReleaseID: live.ReleaseID,
		// Replica 0: bugün varsayılan tek replika. Çoklu replikada doğru
		// davranış hepsini harmanlamak ve o, şemaya alan eklemeden
		// yapılabilir — bkz. api.proto'daki gerekçe.
		Replica:   0,
		TailLines: tail,
		Follow:    req.GetFollow(),
	})
}

func (s *Server) forwardLogs(
	ctx context.Context,
	stream grpc.ServerStreamingServer[kadranv1.StreamLogsResponse],
	opts execclient.LogOptions,
) error {
	return s.exec.ContainerLogs(ctx, opts, func(data []byte, isStderr bool) error {
		return stream.Send(&kadranv1.StreamLogsResponse{
			Data:     data,
			IsStderr: isStderr,
		})
	})
}
