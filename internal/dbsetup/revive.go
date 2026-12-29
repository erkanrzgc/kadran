package dbsetup

import (
	"context"
	"errors"
	"net"
	"slices"
	"strconv"

	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/store"
)

// ErrChanged, veritabanının gözetmenin son bakışından beri değiştiğini
// bildirir: siliniyor, yeniden kurulmuş ya da çoktan çalışıyor.
var ErrChanged = errors.New("the database changed since it was checked")

// Ready, gözetilecek veritabanlarını döndürür: kurulumu bitmiş, silinmeyen.
// Uygulamanın dağıtılmış olması gerekmez.
func (m *Manager) Ready(ctx context.Context) ([]store.AppDatabase, error) {
	return m.dbs.ReadyDatabases(ctx)
}

// Check, veritabanının durumuna bakar; hiçbir şeyi değiştirmez. Hata, durumun
// OKUNAMADIĞINI söyler, durduğunu değil.
func (m *Manager) Check(ctx context.Context, db store.AppDatabase) (State, string, error) {
	c, found, err := m.server(ctx, db.AppID)
	switch {
	case err != nil:
		return 0, "", err
	case !found:
		return Missing, "the container is missing", nil
	case !c.Running():
		return Stopped, "the container is not running", nil
	case c.IPAddress == "":
		return Silent, "the container has no network address", nil
	}
	state, why := m.probe(ctx, net.JoinHostPort(c.IPAddress, strconv.FormatUint(uint64(m.engine.port), 10)))
	return state, why, nil
}

// Revive, durmuş konteyneri başlatır; konteyner ya da ağı kaybolmuşsa kayıttan yeniden kurar.
// Uygulamanın kilidi alınmış olmalı; kayıt ve konteyner kilidin altında
// yeniden okunur, yoksa `db delete`in az önce durdurduğu başlatılırdı.
func (m *Manager) Revive(ctx context.Context, db store.AppDatabase) (recreated bool, _ error) {
	cur, err := m.dbs.GetDatabase(ctx, db.AppID)
	if errors.Is(err, store.ErrNoDatabase) {
		return false, ErrChanged
	}
	if err != nil {
		return false, err
	}
	if cur.Status != store.DatabaseReady || cur.DataVolume != db.DataVolume {
		return false, ErrChanged
	}
	c, found, err := m.server(ctx, db.AppID)
	switch {
	case err != nil:
		return false, err
	case !found:
		return true, m.recreate(ctx, cur)
	case c.Running():
		return false, ErrChanged
	}
	err = m.exec.StartReplica(ctx, db.AppID, m.engine.releaseID, 0)
	if execclient.NetworkGone(err) {
		return true, m.recreate(ctx, cur)
	}
	return false, err
}

// recreate, konteyneri veri diskiyle yeniden kurar. Kurulum türü değil
// modeExisting: disk de kaybolmuşsa boş bir veritabanı açılmamalı.
func (m *Manager) recreate(ctx context.Context, db store.AppDatabase) error {
	mode, err := m.sealer.Seal(db.AppID, envMode, modeExisting)
	if err != nil {
		return err
	}
	if _, err := m.exec.EnsureNetwork(ctx, db.AppID); err != nil {
		return err
	}
	env := map[string]string{envMode: mode}
	for _, key := range m.engine.serverSecrets {
		env[key] = db.Secrets[key]
	}
	return m.start(ctx, db, m.engine.releaseID, env,
		execclient.VolumeMount{VolumeName: db.DataVolume, MountPath: m.engine.dataMount})
}

// server, veritabanı konteynerini bulur; iş konteynerini saymaz.
func (m *Manager) server(ctx context.Context, appID string) (_ execclient.Replica, found bool, _ error) {
	containers, err := m.containers(ctx, appID)
	if err != nil {
		return execclient.Replica{}, false, err
	}
	for _, c := range containers {
		if c.ReleaseID == m.engine.releaseID {
			return c, true, nil
		}
	}
	return execclient.Replica{}, false, nil
}

// containers, servisin kendi konteynerleridir. ListDatabase, uygulamanın
// ayrılmış adlı bütün konteynerlerini döndürür; komşu servisinkiler elenir.
func (m *Manager) containers(ctx context.Context, appID string) ([]execclient.Replica, error) {
	all, err := m.exec.ListDatabase(ctx, appID)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(c execclient.Replica) bool {
		return c.ReleaseID != m.engine.releaseID && c.ReleaseID != m.engine.jobReleaseID
	}), nil
}
