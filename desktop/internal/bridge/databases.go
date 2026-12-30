package bridge

import (
	"errors"
	"github.com/erkanrzgc/kadran/desktop/internal/guard"
)

func (b *Bridge) DatabasesList(target string) (any, error) {
	t, err := guard.Target(target)
	if err != nil {
		return nil, err
	}
	return b.readFleet(t, "databases.list")
}

// AppBackups, diski olan uygulamaların yedekleri (K-197).
func (b *Bridge) AppBackups(target string) (any, error) {
	t, err := guard.Target(target)
	if err != nil {
		return nil, err
	}
	return b.dispatch("apps.backups", map[string]any{"target": t})
}

// SessionStatus, sunucunun oturum seçeneği (K-177).
func (b *Bridge) SessionStatus(target string) (any, error) {
	t, err := guard.Target(target)
	if err != nil {
		return nil, err
	}
	return b.dispatch("session.status", map[string]any{"target": t})
}

func (b *Bridge) DatabaseBackups(target, appID, engine string) (any, error) {
	t, id, err := targetAndApp(target, appID)
	if err != nil {
		return nil, err
	}
	if engine != "db" && engine != "redis" {
		return nil, errors.New("invalid engine")
	}
	return b.dispatch("databases.backups", map[string]any{"target": t, "app_id": id, "engine": engine})
}
