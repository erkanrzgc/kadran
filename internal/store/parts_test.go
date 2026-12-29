package store

import (
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/vault"
)

func TestSealedPartsAndStartPolicy(t *testing.T) {
	s := newAppStore(t)
	ctx := t.Context()
	app := sampleApp("blog")
	const value = "part-plaintext-1530"
	app.Parts = []AppPart{{Name: "sql", Env: map[string]string{"DB_PASS": value}}}
	app.StartSeconds, app.StopFirst = 900, true
	mustCreate(t, s, app)
	rel := buildRelease(t, s, app.ID, hexSHA(3))
	if err := s.SetActiveRelease(ctx, app.ID, rel.ID); err != nil {
		t.Fatal(err)
	}
	d, err := s.ActiveDeployment(ctx, app.ID)
	if err != nil || !d.StopFirst || d.StartSeconds != 900 {
		t.Fatal("deployment policy")
	}
	if _, err := s.UpdateApp(ctx, app.ID, AppUpdate{GitBranch: strptr("dev")}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetApp(ctx, app.ID)
	if err != nil || len(got.Parts) != 1 || !strings.HasPrefix(got.Parts[0].Env["DB_PASS"], vault.Prefix) || dbFilesContain(t, s, value) {
		t.Fatal("part env not sealed")
	}
	if app.Parts[0].Env["DB_PASS"] != value {
		t.Fatal("changed input")
	}
	for _, q := range []string{"UPDATE apps SET stop_first=2", "UPDATE apps SET start_seconds=29", "UPDATE apps SET start_seconds=901"} {
		if _, err := s.db.ExecContext(ctx, q); err == nil || !strings.Contains(err.Error(), "CHECK") {
			t.Errorf("missing CHECK %s", q)
		}
	}
}
