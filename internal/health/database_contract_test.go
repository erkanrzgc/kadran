package health

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/dbsetup"
)

var updateContract = flag.Bool("update-contract", false, "testdata altındaki sözleşme dökümünü yeniden yaz")

// TestPostgresAlarmContract, veritabanı alarmlarının kimliğini ve metnini,
// denetim kaydını sabitler (K-172): açık bir alarm yükseltmeden sonra da aynı
// kimlikle kapanabilmeli.
func TestPostgresAlarmContract(t *testing.T) {
	var out strings.Builder
	for _, tc := range []struct {
		name  string
		state dbsetup.State
		err   error
	}{
		{"yanıtsız", dbsetup.Silent, nil},
		{"açılıyor", dbsetup.Starting, nil},
		{"duruyor", dbsetup.Stopped, nil},
		{"başlatılamıyor", dbsetup.Missing, errors.New("disk yok")},
		{"düzeldi", dbsetup.Accepting, nil},
	} {
		dbs := &fakeDatabases{next: always(tc.state), revive: func() error { return tc.err }}
		h := databaseHarness(t, dbs)
		h.run(t, 20*time.Minute)
		fmt.Fprintln(&out, tc.name)
		seen := map[string]bool{}
		add := func(line string) {
			if !seen[line] {
				seen[line] = true
				fmt.Fprintln(&out, "  "+line)
			}
		}
		for _, a := range h.alarms.raised {
			add(fmt.Sprintf("alarm %s | %s | %s | %v | %s", a.ID, a.Kind, a.Target, a.Severity, a.Detail))
		}
		for _, id := range h.alarms.cleared {
			add("kapandı " + id)
		}
		for _, r := range h.audit.records {
			add(fmt.Sprintf("denetim %s | %s | %s | %s | %s", r.Actor.Origin, r.Action, r.Target, r.ParamsJSON, r.Outcome))
		}
	}
	const golden = "testdata/postgres.txt"
	if *updateContract {
		if err := os.WriteFile(golden, []byte(out.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.ReplaceAll(string(raw), "\r\n", "\n"); out.String() != want {
		t.Errorf("alarm sözleşmesi değişti:\n%s", out.String())
	}
}
