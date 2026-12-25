package dbsetup

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/vault"
	"github.com/erkanrzgc/kadran/internal/vault/vaulttest"
)

func TestCreateSetsUpAWorkingDatabase(t *testing.T) {
	f := newFixture(t)
	db := f.mustCreate(t)

	if db.Status != store.DatabaseReady || db.SourceCommit != testCommit ||
		db.MemoryBytes != DefaultMemoryBytes || db.CPUMillis != DefaultCPUMillis {
		t.Errorf("kayıt %+v", db)
	}
	if !appdb.ReservedVolume(db.DataVolume) || db.DataVolume == appdb.DumpVolume {
		t.Errorf("veri diskinin adı ayrılmış kalıpta değil: %q", db.DataVolume)
	}
	src := f.host.buildReq.GetSource()
	if src.GetHost() != "github.com" || src.GetOwner() != "erkanrzgc" || src.GetRepo() != "kadran" ||
		src.GetCommitSha() != testCommit || f.host.buildReq.GetDockerfilePath() != "deploy/postgres/Dockerfile" {
		t.Errorf("imaj yanlış yerden derleniyor: %v", f.host.buildReq)
	}

	// Uygulamaya giden adres, diskin kurulduğu parolayı taşımalı.
	app, key, plain := vaulttest.Open(t, testIdentity, f.env(t)[store.DatabaseURLKey])
	u, err := url.Parse(plain)
	if err != nil || app != "blog" || key != store.DatabaseURLKey {
		t.Fatalf("adres okunamadı (%s/%s): %v", app, key, err)
	}
	password, _ := u.User.Password()
	if u.Scheme != "postgresql" || u.Host != "db:5432" || u.Path != "/app" ||
		u.User.Username() != "app" || password != f.host.volumes[db.DataVolume] || len(password) < 32 {
		t.Error("DATABASE_URL veritabanının kabul edeceği adres değil")
	}

	if c := f.host.containers[appdb.ReleaseID]; c == nil || !c.running || len(f.host.containers) != 1 {
		t.Errorf("konteynerler %v; yalnız çalışan db bekleniyordu", f.host.containers)
	}
	if strings.Contains(f.out.String()+strings.Join(f.steps, "\n"), password) {
		t.Error("parola çıktıya yazıldı")
	}
}

// Yönetici parolası yalnız sunucuya gider; iş konteyneri veri diskini görmez.
func TestContainersGetOnlyWhatTheyNeed(t *testing.T) {
	f := newFixture(t)
	var job *fakeContainer
	f.host.onJobLogs = func() { job = f.host.containers[appdb.JobReleaseID] }
	db := f.mustCreate(t)

	for _, tc := range []struct {
		name, volume string
		c            *fakeContainer
		env          []string
		readOnly     bool
	}{
		{"sunucu", db.DataVolume, f.host.containers[appdb.ReleaseID], []string{envMode, envAdminPassword, envAppPassword}, false},
		{"iş", appdb.DumpVolume, job, []string{envMode, envAppPassword, envJobToken}, true},
	} {
		if len(tc.c.opts.Env) != len(tc.env) {
			t.Errorf("%s: %d değişken aldı, %v bekleniyordu", tc.name, len(tc.c.opts.Env), tc.env)
		}
		for _, key := range tc.env {
			if !strings.HasPrefix(tc.c.opts.Env[key], vault.Prefix) {
				t.Errorf("%s: %s yok ya da mühürsüz", tc.name, key)
			}
		}
		// Bağ yoksa imajın VOLUME satırı her konteynerde adsız bir disk bırakır.
		v := tc.c.opts.Volumes
		if len(v) != 1 || v[0].MountPath != "/var/lib/postgresql" || v[0].VolumeName != tc.volume || v[0].ReadOnly != tc.readOnly {
			t.Errorf("%s: diskler %+v", tc.name, v)
		}
	}
}

// Kurulum HER çağrıda kesilir: ikinci deneme aynı diskle bitirmeli.
func TestCreateResumesAfterEveryInterruption(t *testing.T) {
	probe := newFixture(t)
	probe.mustCreate(t)
	total := probe.host.calls
	if total < 10 {
		t.Fatalf("yalnız %d çağrı görüldü; döngü bir şey sınamıyor", total)
	}
	for _, after := range []bool{false, true} {
		for n := 1; n <= total; n++ {
			t.Run(fmt.Sprintf("%s, etkiden sonra=%v", probe.host.log[n-1], after), func(t *testing.T) {
				f := newFixture(t)
				f.host.failAt, f.host.failAfter = n, after
				_, err := f.create(t.Context(), Limits{})
				if err != nil && f.env(t)[store.DatabaseURLKey] != "" {
					t.Error("yarım kurulum DATABASE_URL yazdı")
				}
				before, recordErr := f.store.Postgres().GetDatabase(t.Context(), "blog")

				if err != nil {
					f.host.failAt = 0
					f.mustCreate(t)
				}
				got, err := f.store.Postgres().GetDatabase(t.Context(), "blog")
				if err != nil || got.Status != store.DatabaseReady {
					t.Fatalf("durum %q (hata: %v)", got.Status, err)
				}
				if recordErr == nil && got.DataVolume != before.DataVolume {
					t.Error("yeniden deneme yeni bir disk açtı")
				}
				if len(f.host.volumes) != 1 {
					t.Errorf("%d veri diski kuruldu", len(f.host.volumes))
				}
			})
		}
	}
}

// Kullanıcı bağlantıyı keserse de iş konteyneri geride kalmaz.
func TestCancelledCreateCleansUpTheJob(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	f.host.onJobLogs = cancel
	if _, err := f.create(ctx, Limits{}); err == nil {
		t.Error("iptal edilen kurulum başarılı sayıldı")
	}
	if f.host.containers[appdb.JobReleaseID] != nil {
		t.Error("iş konteyneri kaldı")
	}
	f.host.onJobLogs = nil
	f.mustCreate(t)
}

// Sürdürme kayda uyar: Kadran arada yükseltilmiş olsa da imaj aynı kalır.
func TestResumeUsesTheRecordedVersionAndLimits(t *testing.T) {
	f := newFixture(t)
	f.host.brokenLogin = true
	if _, err := f.create(t.Context(), Limits{MemoryBytes: 512 << 20}); err == nil {
		t.Fatal("giriş başarısızken kurulum bitti")
	}
	f.host.brokenLogin = false
	f.m.commit = strings.Repeat("d", 40)

	_, err := f.create(t.Context(), Limits{MemoryBytes: 1 << 30})
	wantRefusal(t, err, "kadran db delete blog")

	f.free = 1 // bellek yalnız yeni kurulumda denetlenir
	db := f.mustCreate(t)
	if db.SourceCommit != testCommit || f.host.buildReq.GetSource().GetCommitSha() != testCommit || db.MemoryBytes != 512<<20 {
		t.Errorf("sürdürme kayıttan ayrıldı: %+v", db)
	}
}

func TestCreateRefusals(t *testing.T) {
	for _, tc := range []struct {
		name     string
		prepare  func(t *testing.T, f *fixture)
		limits   Limits
		mentions string
	}{
		{name: "geliştirme derlemesi", mentions: "release build",
			prepare: func(_ *testing.T, f *fixture) { f.m.commit = "" }},
		{name: "DATABASE_URL var", mentions: "-env-rm DATABASE_URL",
			prepare: func(t *testing.T, f *fixture) {
				if _, err := f.store.UpdateApp(t.Context(), "blog", store.AppUpdate{
					Env: map[string]string{store.DatabaseURLKey: "x"},
				}); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "kayıtsız konteyner", mentions: "kadran db delete blog",
			prepare: func(_ *testing.T, f *fixture) { f.host.containers[appdb.ReleaseID] = &fakeContainer{} }},
		{name: "zaten var", mentions: "already has a database",
			prepare: func(t *testing.T, f *fixture) { f.mustCreate(t); f.host.log = nil }},
		{name: "silme yarıda", mentions: "kadran db delete blog",
			prepare: func(t *testing.T, f *fixture) {
				f.mustCreate(t)
				f.host.log = nil
				if err := f.store.Postgres().BeginDatabaseDelete(t.Context(), "blog"); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "bellek yetmiyor", limits: Limits{MemoryBytes: 512 << 20}, mentions: "300 MB",
			prepare: func(_ *testing.T, f *fixture) { f.free = 300 << 20 }},
		{name: "bellek okunamıyor", mentions: "free memory",
			prepare: func(_ *testing.T, f *fixture) { f.free = 0 }},
		{name: "bellek çok küçük", limits: Limits{MemoryBytes: 64 << 20}, mentions: "256 MB"},
		{name: "CPU çok küçük", limits: Limits{CPUMillis: 100}, mentions: "500"},
		{name: "CPU sunucudan çok", limits: Limits{CPUMillis: 2001}, mentions: "2000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			if tc.prepare != nil {
				tc.prepare(t, f)
			}
			before, beforeErr := f.store.Postgres().GetDatabase(t.Context(), "blog")
			_, err := f.create(t.Context(), tc.limits)
			wantRefusal(t, err, tc.mentions)
			for _, call := range f.host.log {
				if call != "list" && call != "hostinfo" {
					t.Errorf("ret sırasında sunucuya dokunuldu: %s", call)
				}
			}
			after, afterErr := f.store.Postgres().GetDatabase(t.Context(), "blog")
			if errors.Is(beforeErr, store.ErrNoDatabase) != errors.Is(afterErr, store.ErrNoDatabase) || before.Status != after.Status {
				t.Error("ret kaydı değiştirdi")
			}
		})
	}
}

func TestCreateRefusesUnsafeApps(t *testing.T) {
	f := newFixture(t)
	// Çatalın commit'leri Kadran'ınkilerle aynıdır; depo adına bakmak yetmez.
	f.addApp(t, "panel", "someone", "catal")
	if _, err := f.store.StartRelease(t.Context(), "panel", testCommit); err != nil {
		t.Fatal(err)
	}
	f.addApp(t, "eski", "someone", "eski", store.VolumeMount{Name: "pgdump", MountPath: "/d"})
	for id, mentions := range map[string]string{"panel": "would get the same name", "eski": "pgdump"} {
		_, err := f.m.Create(t.Context(), id, Limits{}, Progress{})
		wantRefusal(t, err, mentions)
	}
	if _, err := f.m.Create(t.Context(), "yok", Limits{}, Progress{}); !errors.Is(err, store.ErrAppNotFound) {
		t.Errorf("hata %v, ErrAppNotFound bekleniyordu", err)
	}
	if f.host.buildReq != nil {
		t.Error("ret öncesi imaj derlendi")
	}
}

func TestBuildFailureLeavesNothingBehind(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		id   string
		hint bool
	}{
		{name: "depo izin listesinde değil", err: status.Error(codes.InvalidArgument, "not allowed"), hint: true},
		{name: "derleme hatası", err: status.Error(codes.Internal, "boom")},
		{name: "imaj kimliği yok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.host.buildErr, f.host.imageID = tc.err, tc.id
			_, err := f.create(t.Context(), Limits{})
			if err == nil || strings.Contains(err.Error(), "--allow-repo") != tc.hint {
				t.Errorf("hata %v; --allow-repo ipucu beklentisi: %v", err, tc.hint)
			}
			if _, err := f.store.Postgres().GetDatabase(t.Context(), "blog"); !errors.Is(err, store.ErrNoDatabase) {
				t.Errorf("kayıt kaldı: %v", err)
			}
			if len(f.host.containers) != 0 {
				t.Error("konteyner kaldı")
			}
		})
	}
}

// Başarı yalnız işe özel satırın stdout'ta birebir görülmesidir.
func TestLoginNeedsTheExactToken(t *testing.T) {
	long := strings.Repeat("x", 100_000)
	for _, tc := range []struct {
		name   string
		frames func(token string) []logFrame
		ok     bool
	}{
		{"parçalı ve gürültülü", func(k string) []logFrame {
			return []logFrame{{data: "a\n" + long}, {data: long + "\n" + k[:5]}, {data: "hata\n", isStderr: true}, {data: k[5:] + "\n"}}
		}, true},
		{"çıktı yok", func(string) []logFrame { return nil }, false},
		{"başka değer", func(string) []logFrame { return []logFrame{{data: "1\n"}} }, false},
		{"satırın içinde", func(k string) []logFrame { return []logFrame{{data: "x" + k + "\n"}} }, false},
		{"devamı var", func(k string) []logFrame { return []logFrame{{data: k + "x\n"}} }, false},
		{"stderr'de", func(k string) []logFrame { return []logFrame{{data: k + "\n", isStderr: true}} }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.host.jobOutput = tc.frames
			_, err := f.create(t.Context(), Limits{})
			if (err == nil) != tc.ok {
				t.Errorf("hata %v, başarı beklentisi %v", err, tc.ok)
			}
			if !tc.ok && !strings.Contains(f.out.String(), "veritabanı günlüğü") {
				t.Error("başarısız girişte veritabanının günlüğü gösterilmedi")
			}
			if f.host.containers[appdb.JobReleaseID] != nil {
				t.Error("iş konteyneri kaldı")
			}
		})
	}
}

func TestNewSecretsEveryTime(t *testing.T) {
	a, b := newFixture(t), newFixture(t)
	da, db := a.mustCreate(t), b.mustCreate(t)
	if da.DataVolume == db.DataVolume || a.host.volumes[da.DataVolume] == b.host.volumes[db.DataVolume] {
		t.Error("iki kurulum aynı diski ya da parolayı aldı")
	}
	c := a.host.containers[appdb.ReleaseID]
	if a.host.open(c, envAdminPassword) == a.host.open(c, envAppPassword) {
		t.Error("yönetici ve uygulama aynı parolayı aldı")
	}
}
