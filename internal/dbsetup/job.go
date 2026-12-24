package dbsetup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/store"
)

// checkTimeout, giriş betiğinin en kötü durumundan (60 deneme, her biri 3 sn
// bağlantı sınırı + 1 sn bekleme) uzundur.
const checkTimeout = 5 * time.Minute

// failureLogLines, başarısız girişte her konteynerden gösterilen satır sayısı.
const failureLogLines = 20

// checkLogin, uygulama rolüyle gerçek bir giriş yapan tek seferlik bir
// konteyner çalıştırır.
//
// Yürütücü çıkış kodunu bildirmiyor. Kanıt, konteynerin stdout'a yazdığı ve bu
// işe özel rastgele değerdir: başka hiçbir çıktı onu taklit edemez.
func (m *Manager) checkLogin(ctx context.Context, db store.AppDatabase, p Progress) error {
	token := randomHex(secretBytes)
	env, err := m.sealer.SealEnv(db.AppID, map[string]string{envMode: modeCheck, envJobToken: token})
	if err != nil {
		return err
	}
	env[envAppPassword] = db.Secrets[envAppPassword]

	defer m.removeJob(ctx, db.AppID)
	// Bu iş diske bir şey yazmıyor; bağ, adsız disk kalmasın diye var.
	if err := m.start(ctx, db, appdb.JobReleaseID, env, execclient.VolumeMount{
		VolumeName: appdb.DumpVolume, MountPath: dataMount, ReadOnly: true,
	}); err != nil {
		return err
	}

	found := lineMatcher{want: token}
	jobCtx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	err = m.exec.ContainerLogs(jobCtx, execclient.LogOptions{
		AppID: db.AppID, ReleaseID: appdb.JobReleaseID, TailLines: 1000, Follow: true,
	}, func(data []byte, isStderr bool) error {
		if !isStderr {
			found.write(data)
		}
		return nil
	})
	if found.seen {
		return nil
	}
	// İptal edilen bir akış HATASIZ biter; satır yoksa sonuç yine başarısızdır.
	if err := errors.Join(err, ctx.Err()); err != nil {
		return fmt.Errorf("could not check the database login: %w", err)
	}
	m.showLogs(ctx, db.AppID, appdb.JobReleaseID, p)
	m.showLogs(ctx, db.AppID, appdb.ReleaseID, p)
	return refuse("the database started but did not accept a login — its last log lines are above. "+
		"Run create again to continue, or start over after: kadran db delete %s", db.AppID)
}

// showLogs, teşhis için son satırları gösterir; okunamaması asıl hatayı
// örtmemeli.
func (m *Manager) showLogs(ctx context.Context, appID, releaseID string, p Progress) {
	if err := m.exec.ContainerLogs(ctx, execclient.LogOptions{
		AppID: appID, ReleaseID: releaseID, TailLines: failureLogLines,
	}, p.output); err != nil {
		slog.Warn("could not read the database logs", "app", appID, "release", releaseID, "error", err)
	}
}

// removeJob, istek iptal edilmiş olsa da iş konteynerini kaldırır. Hata işi
// başarısız yapmaz: kalan konteyneri sonraki iş ya da silme kaldırır.
func (m *Manager) removeJob(ctx context.Context, appID string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	if err := m.remove(ctx, appID, appdb.JobReleaseID); err != nil {
		slog.Warn("could not remove the database job container", "app", appID, "error", err)
	}
}

// lineMatcher, parça parça gelen çıktıda want'ın TAM bir satır olarak geçip
// geçmediğine bakar. Uzun satırların yalnız başını tutar.
type lineMatcher struct {
	want string
	line []byte
	seen bool
}

func (l *lineMatcher) write(data []byte) {
	for _, b := range data {
		if b == '\n' {
			l.seen = l.seen || string(l.line) == l.want
			l.line = l.line[:0]
			continue
		}
		if len(l.line) <= len(l.want) {
			l.line = append(l.line, b)
		}
	}
}
