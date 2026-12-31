//go:build windows && smoke

package main

import (
	"context"
	"sync"

	"github.com/erkanrzgc/kadran/desktop/internal/bridge"
	"github.com/erkanrzgc/kadran/desktop/internal/vynkapp"
	"github.com/erkanrzgc/kadran/internal/vynk"
)

// smokeVynk, duman testinde bu bilgisayardaki gerçek kasaya ve kuruluma
// dokunulmasın diye her şeyi bellekte yapar.
type smokeVynk struct {
	mu      *sync.Mutex
	version *string
	running *bool
}

func newVynk() bridge.VynkClient {
	return smokeVynk{mu: &sync.Mutex{}, version: new(string), running: new(bool)}
}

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

func (s smokeVynk) set(version string, running bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	*s.version, *s.running = version, running
	return nil
}

func (s smokeVynk) Status(context.Context) vynkapp.Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	if *s.version == "" {
		return vynkapp.Status{State: vynk.StateMissing, Available: "1.0.9"}
	}
	st := vynkapp.Status{State: vynk.StateStopped, Managed: true, Version: *s.version, Data: `C:\Users\smoke\AppData\Local\Vynk\data`}
	if *s.running {
		st.State = vynk.StateRunning
	}
	if st.Version != "1.1.0" {
		st.Available = "1.1.0"
	}
	return st
}
func (s smokeVynk) Install(context.Context) error { return s.set("1.0.9", false) }
func (s smokeVynk) Update(context.Context) error  { return s.set("1.1.0", *s.running) }
func (s smokeVynk) Remove(context.Context) error  { return s.set("", false) }
func (s smokeVynk) Open(context.Context) error    { return s.set(*s.version, true) }
func (s smokeVynk) Stop(context.Context) error    { return s.set(*s.version, false) }
