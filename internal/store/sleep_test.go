package store

import "testing"

func TestSleepPersistence(t *testing.T) {
	db := newAppStore(t)
	app := sampleApp("web")
	app.Domain = "web.example"
	mustCreate(t, db, app)
	got := mustUpdate(t, db, "web", AppUpdate{SleepAfterMinutes: u32ptr(5)})
	if got.SleepAfterMinutes != 5 {
		t.Fatal(got)
	}
	if err := db.SetAsleep(t.Context(), "web", 100); err != nil {
		t.Fatal(err)
	}
	if got := mustUpdate(t, db, "web", AppUpdate{Replicas: u32ptr(2)}); got.AsleepSince != 100 {
		t.Fatal(got)
	}
}

func TestSleepClearedByReleaseSwitch(t *testing.T) {
	db := newAppStore(t)
	app := sampleApp("web")
	app.Domain = "web.example"
	app.SleepAfterMinutes = 5
	mustCreate(t, db, app)
	for _, sha := range []string{shaA, shaB, shaA} {
		rel := buildRelease(t, db, "web", sha)
		if err := db.SetActiveRelease(t.Context(), "web", rel.ID); err != nil {
			t.Fatal(err)
		}
		d, err := db.ActiveDeployment(t.Context(), "web")
		if err != nil || d.SleepAfterMinutes != 5 || d.AsleepSince != 0 {
			t.Fatal(d, err)
		}
		if err := db.SetAsleep(t.Context(), "web", 100); err != nil {
			t.Fatal(err)
		}
	}
}
