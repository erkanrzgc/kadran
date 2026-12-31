package vynk

import (
	"errors"
	"strings"
	"testing"
)

func TestCurrentState(t *testing.T) {
	for out, want := range map[string]State{
		`{"running":true,"port":3000}`: StateRunning,
		`{"running":false}`:            StateStopped,
		`{}`:                           StateUnknown,
		"Status: LOCKED\n":             StateUnknown,
	} {
		f := install(t, out, 0)
		if got := CurrentState(t.Context()); got != want {
			t.Errorf("%q: %s", out, got)
		}
		if args := f.read(t, "args"); args != `["status","--json"]` {
			t.Errorf("argümanlar %s", args)
		}
	}
	install(t, `{"running":true}`, 1)
	if got := CurrentState(t.Context()); got != StateUnknown {
		t.Errorf("hata veren araç: %s", got)
	}
	t.Setenv("PATH", t.TempDir())
	if got := CurrentState(t.Context()); got != StateMissing {
		t.Errorf("kurulu değil: %s", got)
	}
}

func TestOpenAndStop(t *testing.T) {
	f := install(t, "", 0)
	if err := Open(t.Context()); err != nil || f.read(t, "args") != `["up"]` {
		t.Errorf("aç: %v", err)
	}
	if err := Stop(t.Context()); err != nil || f.read(t, "args") != `["down"]` {
		t.Errorf("durdur: %v", err)
	}
	install(t, "", 1)
	for name, err := range map[string]error{"aç": Open(t.Context()), "durdur": Stop(t.Context())} {
		if !errors.Is(err, ErrFailed) || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: %v", name, err)
		}
	}
	t.Setenv("PATH", t.TempDir())
	for name, err := range map[string]error{"aç": Open(t.Context()), "durdur": Stop(t.Context())} {
		if !errors.Is(err, ErrNotInstalled) {
			t.Errorf("%s, kurulu değil: %v", name, err)
		}
	}
}
