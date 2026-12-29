package store

import "testing"

func TestMigration0020RetainsVolumeNames(t *testing.T) {
	s := newAppStore(t)
	ctx := t.Context()
	a := sampleApp("demo")
	a.Volumes = []VolumeMount{{Name: "docs", MountPath: "/docs"}}
	a.Parts = []AppPart{{Name: "sql", Volumes: []VolumeMount{{Name: "data", MountPath: "/data"}}}, {Name: "cache"}}
	if _, err := s.CreateApp(ctx, a); err != nil {
		t.Fatal(err)
	}
	const migration = "0020_volume_history.sql"
	if _, err := s.db.ExecContext(ctx, "DROP TABLE volume_history; DELETE FROM schema_migrations WHERE version='0020_volume_history.sql'"); err != nil {
		t.Fatal(err)
	}
	if err := s.applyMigration(ctx, migration); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteApp(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"docs", "sql-data"} {
		if used, err := s.VolumeUsed(ctx, a.ID, name); err != nil || !used {
			t.Fatalf("%s: %v", name, err)
		}
		if used, err := s.VolumeUsed(ctx, "another", name); err != nil || used {
			t.Fatalf("başka uygulama: %v", err)
		}
	}
}
