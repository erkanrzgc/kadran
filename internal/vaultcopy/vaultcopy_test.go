package vaultcopy

import (
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/localsecret"
)

func TestSaveAndLoad(t *testing.T) {
	s := localsecret.Store{Dir: t.TempDir()}
	if _, ok, err := Load(s, "root@srv", 0); ok || err != nil {
		t.Fatalf("boş depo: %v %v", ok, err)
	}
	want := Copy{Saved: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC), PublicKey: "age1x"}
	if err := Save(s, "root@srv", 0, want); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		host string
		port int
		ok   bool
	}{{"root@srv", 0, true}, {"ops@SRV", 22, true}, {"srv", 0, true}, {"root@srv", 2222, false}, {"root@srv2", 0, false}} {
		got, ok, err := Load(s, tc.host, tc.port)
		if err != nil || ok != tc.ok || (ok && (got.PublicKey != want.PublicKey || !got.Saved.Equal(want.Saved))) {
			t.Errorf("%s:%d: %+v %v %v", tc.host, tc.port, got, ok, err)
		}
	}
}

func TestDamagedNoteIsAnError(t *testing.T) {
	s := localsecret.Store{Dir: t.TempDir()}
	if err := s.Save(entryName("srv", 0), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := Load(s, "srv", 0); ok || err == nil {
		t.Errorf("bozuk kayıt: %v %v", ok, err)
	}
}
