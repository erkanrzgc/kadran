package bridge

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/erkanrzgc/kadran/desktop/internal/notify"
	"github.com/erkanrzgc/kadran/desktop/internal/redact"
)

// TestNotification, Settings'teki deneme bildirimini gönderir.
func (b *Bridge) TestNotification() error {
	title, body := notify.Sample(b.deps.Settings.Load(nil).Language)
	if err := b.deps.Host.Notify(title, body); err != nil {
		return errors.New(redact.Error(err))
	}
	return nil
}

// WatchAlarms, kayıtlı sunucuların alarmlarını ctx bitene dek izler. Yöntem
// değil işlev: Bridge'in dışa açık yöntemleri arayüze açılır.
func WatchAlarms(ctx context.Context, b *Bridge) { newAlarmWatcher(b).Run(ctx) }

func newAlarmWatcher(b *Bridge) *notify.Watcher {
	return notify.New(notify.Deps{
		Rules: func() notify.Rules {
			a := b.deps.Settings.Load(nil)
			return notify.Rules{Enabled: a.Notifications, Muted: a.MutedAlarms, Quiet: a.QuietHours.Enabled, QuietFrom: a.QuietHours.From, QuietTo: a.QuietHours.To}
		},
		Language: func() string { return b.deps.Settings.Load(nil).Language },
		Servers: func() ([]notify.Server, error) {
			profiles, err := b.ListServers()
			if err != nil {
				return nil, err
			}
			out := make([]notify.Server, 0, len(profiles))
			for _, p := range profiles {
				out = append(out, notify.Server{Name: p.Name, Target: p.Target})
			}
			return out, nil
		},
		Alarms: b.openAlarms,
		Show:   b.deps.Host.Notify,
		Warn:   func(message string) { b.warn(redact.Text(message, "")) },
	})
}

func (b *Bridge) openAlarms(ctx context.Context, target string) ([]notify.Alarm, error) {
	result, err := b.readFleetContext(ctx, target, "alarms.list")
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	var list struct {
		Alarms []notify.Alarm `json:"alarms"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	// "alarms" alanı olmayan yanıt "alarm yok" sayılmaz: sayılsaydı sonraki
	// iyi okuma açık alarmların hepsini yeni sanırdı.
	if list.Alarms == nil {
		return nil, errors.New("the server's alarm list is not readable")
	}
	return list.Alarms, nil
}
