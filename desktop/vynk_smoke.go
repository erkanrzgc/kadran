//go:build windows && smoke

package main

import (
	"context"
	"sync/atomic"

	"github.com/erkanrzgc/kadran/desktop/internal/bridge"
	"github.com/erkanrzgc/kadran/internal/vynk"
)

// smokeVynk, duman testinde bu bilgisayardaki gerçek kasaya dokunulmasın diye
// her kaydı kabul eder ve hiçbir yere yazmaz.
type smokeVynk struct{ running *atomic.Bool }

func newVynk() bridge.VynkClient { return smokeVynk{running: &atomic.Bool{}} }

func (smokeVynk) EnvRecords(context.Context) ([]vynk.Entry, error) {
	return []vynk.Entry{{ID: "smoke", Title: "blog production", App: "blog", Fields: []string{"SMOKE_TOKEN", "SMOKE_URL"}}}, nil
}

func (smokeVynk) Values(_ context.Context, _ string, fields []string) (map[string]string, error) {
	values := map[string]string{}
	for _, name := range fields {
		values[name] = "smoke-vynk-value"
	}
	return values, nil
}

func (smokeVynk) Installed() bool                           { return true }
func (smokeVynk) Create(context.Context, vynk.Record) error { return nil }

func (s smokeVynk) State(context.Context) vynk.State {
	if s.running.Load() {
		return vynk.StateRunning
	}
	return vynk.StateStopped
}
func (s smokeVynk) Open(context.Context) error { s.running.Store(true); return nil }
func (s smokeVynk) Stop(context.Context) error { s.running.Store(false); return nil }
