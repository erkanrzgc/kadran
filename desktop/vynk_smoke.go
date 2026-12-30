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

func (smokeVynk) Installed() bool                           { return true }
func (smokeVynk) Create(context.Context, vynk.Record) error { return nil }
