//go:build windows && smoke

package main

import (
	"context"

	"github.com/erkanrzgc/kadran/desktop/internal/bridge"
	"github.com/erkanrzgc/kadran/internal/vynk"
)

// smokeVynk, duman testinde bu bilgisayardaki gerçek kasaya dokunulmasın diye
// her kaydı kabul eder ve hiçbir yere yazmaz.
type smokeVynk struct{}

func newVynk() bridge.VynkClient { return smokeVynk{} }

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
