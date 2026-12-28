package autodeploy

import (
	"context"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/store"
)

type Outcome string

const (
	Success      Outcome = "success"
	Failed       Outcome = "failed"
	BuildFailed  Outcome = "build_failed"
	ProxyPending Outcome = "proxy_pending"
	DrainFailed  Outcome = "drain_failed"
	Interrupted  Outcome = "interrupted"
)

// Derleyici çıktısı sır içerebilir. Durum ve alarm sabit metin taşır.
var descriptions = map[Outcome]string{
	Success:      "Deployed.",
	Failed:       "Deploy failed before activation. Check the release and deploy manually.",
	BuildFailed:  "Build failed. Check the release and deploy manually.",
	ProxyPending: "Activated, but the reverse proxy has not been reconciled. Check routing.",
	DrainFailed:  "Live, but old containers could not be stopped. Check the previous release.",
	Interrupted:  "Auto-deploy interrupted. Check the live release and deploy manually.",
}

func (l *Loop) finish(ctx context.Context, id string, outcome Outcome) error {
	detail := descriptions[outcome]
	if outcome != Success && l.Alarms != nil {
		l.Alarms.Raise(ctx, store.Alarm{
			ID:   alarm.KindAutoDeployFailed + ":" + id,
			Kind: alarm.KindAutoDeployFailed, Target: id,
			Severity: store.SeverityWarning, Detail: detail,
		})
	}
	return l.DB.FinishAutoDeploy(ctx, id, string(outcome), detail)
}

// Recover yalnızca açılışta, RPC sunucusundan önce çağrılır.
func (l *Loop) Recover(ctx context.Context) error {
	rows, err := l.DB.AutoDeploys(ctx)
	if err != nil {
		return err
	}
	for _, a := range rows {
		if a.Outcome == "running" {
			if err := l.finish(ctx, a.AppID, Interrupted); err != nil {
				return err
			}
		}
	}
	return nil
}
