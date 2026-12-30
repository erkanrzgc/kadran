package store

import (
	"strings"
	"testing"
)

func TestMigration0017AppGate(t *testing.T) {
	ctx := t.Context()
	files := realMigrations(t)
	const name = "0017_app_gate.sql"
	gateMigration := files["migrations/"+name]
	for path := range files {
		if path >= "migrations/"+name {
			delete(files, path)
		}
	}
	withMigrations(t, files)
	s := newAppStore(t)
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO apps (id, git_host, git_owner, git_repo, git_branch, container_port,
		    replicas, memory_bytes, cpu_millis, blkio_weight, created_at, updated_at)
		VALUES ('web', 'github.com', 'u', 'r', 'main', 8080, 1, 268435456, 500, 500, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	files["migrations/"+name] = gateMigration
	if err := s.applyMigration(ctx, name); err != nil {
		t.Fatal(err)
	}
	var gate string
	if err := s.db.QueryRowContext(ctx, "SELECT gate FROM apps WHERE id='web'").Scan(&gate); err != nil || gate != "" {
		t.Fatalf("eski satırda gate = %q, hata %v", gate, err)
	}
	// API doğrulamasından bağımsız olarak doğrudan sütun kısıtını sına.
	valid := strings.Repeat("ab09", 16)
	for _, bad := range []string{valid[:63], valid + "0", strings.ToUpper(valid), valid[:63] + "g", valid + "\x00x"} {
		if _, err := s.db.ExecContext(ctx, "UPDATE apps SET gate=? WHERE id='web'", bad); err == nil || !strings.Contains(err.Error(), "CHECK") {
			t.Errorf("%q için CHECK hatası bekleniyordu, gelen %v", bad, err)
		}
	}
}

func TestAppGateRoundTrip(t *testing.T) {
	s := newAppStore(t)
	ctx := t.Context()
	app := sampleApp("blog")
	app.Gate = strings.Repeat("a0", 32)
	created := mustCreate(t, s, app)
	got, err := s.GetApp(ctx, app.ID)
	if err != nil || created.Gate != app.Gate || got.Gate != app.Gate {
		t.Fatalf("oluşturulan %q, okunan %q, hata %v", created.Gate, got.Gate, err)
	}
	rel := buildRelease(t, s, app.ID, hexSHA(1))
	if err := s.SetActiveRelease(ctx, app.ID, rel.ID); err != nil {
		t.Fatal(err)
	}

	next := strings.Repeat("b1", 32)
	for _, step := range []struct {
		change AppUpdate
		want   string
	}{
		{AppUpdate{GitBranch: strptr("dev")}, app.Gate},
		{AppUpdate{Gate: &next}, next},
		{AppUpdate{Gate: strptr("")}, ""},
	} {
		updated, err := s.UpdateApp(ctx, app.ID, step.change)
		if err != nil || updated.Gate != step.want {
			t.Fatalf("güncelleme %q, beklenen %q, hata %v", updated.Gate, step.want, err)
		}
		saved, err := s.GetApp(ctx, app.ID)
		if err != nil || saved.Gate != step.want {
			t.Fatalf("diskte %q, beklenen %q, hata %v", saved.Gate, step.want, err)
		}
		one, err := s.ActiveDeployment(ctx, app.ID)
		if err != nil || one.Gate != step.want {
			t.Fatalf("tek dağıtım %q, beklenen %q, hata %v", one.Gate, step.want, err)
		}
		all, err := s.ActiveDeployments(ctx)
		if err != nil || len(all) != 1 || all[0].Gate != step.want {
			t.Fatalf("dağıtımlar %v, beklenen %q, hata %v", all, step.want, err)
		}
	}
}
