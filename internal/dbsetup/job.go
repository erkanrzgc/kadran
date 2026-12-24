package dbsetup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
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

// job, veritabanı imajından tek seferlik bir konteynerdir.
type job struct {
	mode string
	// env, mühürlenecek ek değişkenler.
	env map[string]string
	// secret, kayıttaki mühürlü parolalardan işin alacağı.
	secret   string
	readOnly bool
	timeout  time.Duration
}

// checkLogin, uygulama rolüyle gerçek bir giriş yapar.
func (m *Manager) checkLogin(ctx context.Context, db store.AppDatabase, p Progress) error {
	// Bu iş diske bir şey yazmıyor; bağ, adsız disk kalmasın diye var.
	out, err := m.runJob(ctx, db, job{
		mode: modeCheck, secret: envAppPassword, readOnly: true, timeout: checkTimeout,
	}, p)
	if err != nil {
		return fmt.Errorf("could not check the database login: %w", err)
	}
	if out.done {
		return nil
	}
	m.showLogs(ctx, db.AppID, appdb.ReleaseID, p)
	return refuse("the database started but did not accept a login — its last log lines are above. "+
		"Run create again to continue, or start over after: kadran db delete %s", db.AppID)
}

// runJob, işi çalıştırır ve sonuç satırlarını döndürür. İşin kilidi alınmış
// olmalı.
//
// Yürütücü çıkış kodunu bildirmiyor. Kanıt, konteynerin stdout'a yazdığı ve bu
// işe özel rastgele değerle başlayan satırlardır: başka hiçbir çıktı onları
// taklit edemez. İş bitti demek, out.done demektir.
func (m *Manager) runJob(ctx context.Context, db store.AppDatabase, j job, p Progress) (jobOutput, error) {
	token := randomHex(secretBytes)
	plain := map[string]string{envMode: j.mode, envJobToken: token}
	maps.Copy(plain, j.env)
	env, err := m.sealer.SealEnv(db.AppID, plain)
	if err != nil {
		return jobOutput{}, err
	}
	env[j.secret] = db.Secrets[j.secret]

	defer m.removeJob(ctx, db.AppID)
	if err := m.start(ctx, db, appdb.JobReleaseID, env, execclient.VolumeMount{
		VolumeName: appdb.DumpVolume, MountPath: dataMount, ReadOnly: j.readOnly,
	}); err != nil {
		return jobOutput{}, err
	}

	out := jobOutput{token: token}
	jobCtx, cancel := context.WithTimeout(ctx, j.timeout)
	defer cancel()
	err = m.exec.ContainerLogs(jobCtx, execclient.LogOptions{
		AppID: db.AppID, ReleaseID: appdb.JobReleaseID, TailLines: 1000, Follow: true,
	}, func(data []byte, isStderr bool) error {
		if !isStderr {
			out.write(data)
		}
		return nil
	})
	if out.done {
		return out, nil
	}
	// İptal edilen bir akış HATASIZ biter; satır yoksa sonuç yine başarısızdır.
	if err := errors.Join(err, jobCtx.Err()); err != nil {
		return out, err
	}
	m.showLogs(ctx, db.AppID, appdb.JobReleaseID, p)
	return out, nil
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

const (
	maxJobLine  = 256
	maxJobLines = 64
)

// jobOutput, parça parça gelen çıktıdan işin sonuç satırlarını toplar. Yalnız
// değer varsa iş bitmiştir; "<değer> <metin>" bir sonuç satırıdır. Uzun
// satırların yalnız başını tutar.
type jobOutput struct {
	token string
	done  bool
	lines []string

	line []byte
}

func (o *jobOutput) write(data []byte) {
	for _, b := range data {
		if b != '\n' {
			if len(o.line) <= maxJobLine {
				o.line = append(o.line, b)
			}
			continue
		}
		o.take(string(o.line))
		o.line = o.line[:0]
	}
}

func (o *jobOutput) take(line string) {
	if line == o.token {
		o.done = true
		return
	}
	result, ok := strings.CutPrefix(line, o.token+" ")
	if ok && len(line) <= maxJobLine && len(o.lines) < maxJobLines {
		o.lines = append(o.lines, result)
	}
}
