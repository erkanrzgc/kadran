package health

import (
	"errors"
	"testing"
	"time"
)

func TestSleepingNeverRepairsOrAlarms(t *testing.T) {
	h := newHarness(t, &fakeHealer{healErr: errors.New("failed")})
	h.store.deps[0].AsleepSince = 100
	h.sup.StartupCycle(t.Context())
	for range 15 {
		h.sup.Cycle(t.Context())
	}
	if h.healer.checks != 0 || h.healer.heals != 0 || len(h.alarms.raised) != 0 {
		t.Fatal(h.healer, h.alarms)
	}
}

func TestWakeFailureHealAndAlarm(t *testing.T) {
	h := newHarness(t, &fakeHealer{healErr: errors.New("failed")})
	h.store.deps[0].AsleepSince = 1
	h.sup.StartupCycle(t.Context())
	h.store.deps[0].AsleepSince = 0
	for range 4 {
		h.cycles(3)
		h.clock.now = h.clock.now.Add(time.Minute)
	}
	if h.healer.heals < 3 || len(h.alarms.raised) == 0 {
		t.Fatal(h.healer, h.alarms)
	}
}

func TestSleepingWhileSupervisorWaited(t *testing.T) {
	for _, parts := range []bool{false, true} {
		h := newHarness(t, &fakeHealer{healErr: errors.New("failed")})
		h.store.active = h.store.deps[0]
		h.store.active.AsleepSince = 100
		p := &watchedParts{}
		if parts {
			h.sup.store = partStore{h.store}
			h.sup.opts.Parts = p
		}
		for range 5 {
			h.sup.StartupCycle(t.Context())
			h.clock.now = h.clock.now.Add(time.Hour)
		}
		if h.healer.heals != 0 || p.starts != 0 || len(h.alarms.raised) != 0 {
			t.Fatal(h.healer, p, h.alarms)
		}
	}
}

func TestSleepingWhileHealthyCheckFinished(t *testing.T) {
	h := newHarness(t, &fakeHealer{healthy: true})
	h.store.active = h.store.deps[0]
	h.store.active.AsleepSince = 100
	st := h.sup.stateFor(h.store.deps[0])
	for range DefaultOptions.CrashesBeforeAlarm {
		st.repairs = append(st.repairs, h.clock.now)
	}
	h.sup.Cycle(t.Context())
	if len(h.alarms.raised) != 0 {
		t.Fatal(h.alarms)
	}
}
