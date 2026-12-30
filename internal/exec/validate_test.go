package exec

import (
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// Bu dosya kaçış DENEMELERİNİ sınar. "Geçerli girdi geçiyor mu" sorusu
// ikincildir; asıl soru "şemanın izin verdiği en kötü girdi ne yapabilir".

func validCreateRequest() *kadranv1.ContainerCreateRequest {
	return &kadranv1.ContainerCreateRequest{
		Ref: &kadranv1.ContainerRef{
			Release: &kadranv1.ReleaseRef{AppId: "blog", ReleaseId: "01hx9k2m"},
			Replica: 0,
		},
		CommitSha: "a1b2c3d4e5f6",
		Env:       mustSealEnv("blog", map[string]string{"PORT": "3000"}),
		Limits: &kadranv1.ResourceLimits{
			MemoryBytes: 256 << 20,
			CpuMillis:   500,
			BlkioWeight: 500,
		},
		Volumes: []*kadranv1.VolumeMount{
			{VolumeName: "data", MountPath: "/var/lib/app", ReadOnly: false},
		},
		ContainerPort: 3000,
	}
}

// Kontrol: kurgunun kendisi geçerli olmalı. Bu olmadan aşağıdaki her
// negatif test BOŞ YERE geçebilirdi — kurgu zaten geçersizse hangi alanın
// reddi ölçtüğümüz belirsizleşir.
func TestValidCreateRequestIsAccepted(t *testing.T) {
	if err := validateCreate(validCreateRequest()); err != nil {
		t.Fatalf("geçerli istek reddedildi: %v", err)
	}
}

func TestMountPathRejectsEscapeAttempts(t *testing.T) {
	cases := map[string]string{
		"göreli yol":         "var/lib/app",
		"üst dizin":          "/var/lib/../../etc",
		"gizli üst dizin":    "/var/lib/app/..",
		"kök dizin":          "/",
		"çift eğik çizgi":    "//var/lib/app",
		"nokta bileşeni":     "/var/./lib",
		"sondaki eğik çizgi": "/var/lib/app/",
		"procfs":             "/proc",
		"procfs altı":        "/proc/self/environ",
		"sysfs altı":         "/sys/fs/cgroup",
		"devtmpfs":           "/dev",
		"devtmpfs altı":      "/dev/shm",
		"boş":                "",
		"tek nokta":          ".",
		"Windows tarzı":      `C:\data`,
	}
	if len(cases) == 0 {
		t.Fatal("test bir şey ölçmüyor")
	}
	for ad, yol := range cases {
		t.Run(ad, func(t *testing.T) {
			if err := validateMountPath(yol); err == nil {
				t.Errorf("kabul edildi ama reddedilmeliydi: %q", yol)
			}
		})
	}
}

func TestMountPathAcceptsCleanAbsolutePaths(t *testing.T) {
	// Reddin anlamlı olması için kabulün de ölçülmesi gerekir: her şeyi
	// reddeden bir doğrulayıcı yukarıdaki testi de geçerdi.
	for _, yol := range []string{"/data", "/var/lib/app", "/srv/uploads/img"} {
		if err := validateMountPath(yol); err != nil {
			t.Errorf("geçerli yol reddedildi %q: %v", yol, err)
		}
	}
}

func TestOverlappingMountsRejected(t *testing.T) {
	cases := [][2]string{
		{"/data", "/data"},       // birebir aynı
		{"/data", "/data/inner"}, // iç içe
		{"/data/inner", "/data"}, // ters sırada iç içe
	}
	for _, c := range cases {
		req := validCreateRequest()
		req.Volumes = []*kadranv1.VolumeMount{
			{VolumeName: "bir", MountPath: c[0]},
			{VolumeName: "iki", MountPath: c[1]},
		}
		if err := validateCreate(req); err == nil {
			t.Errorf("çakışan bağlama kabul edildi: %q + %q", c[0], c[1])
		}
	}

	// Komşu ama iç içe OLMAYAN yollar geçmeli. Bu kontrol olmadan
	// pathOverlaps saf `strings.HasPrefix` ile yazılabilir ve "/data"
	// ile "/database" yanlışlıkla çakışık sayılırdı.
	req := validCreateRequest()
	req.Volumes = []*kadranv1.VolumeMount{
		{VolumeName: "bir", MountPath: "/data"},
		{VolumeName: "iki", MountPath: "/database"},
	}
	if err := validateCreate(req); err != nil {
		t.Errorf("komşu yollar reddedildi: %v", err)
	}
}

func TestAppIDRejectsPathAndTagInjection(t *testing.T) {
	bad := []string{
		"", "../evil", "a/b", "a..b", "Blog", "1blog", "-blog",
		"blog:latest", "blog@sha256", "blog space",
		strings.Repeat("a", maxAppIDLen+1),
	}
	for _, id := range bad {
		if err := validateAppID(id); err == nil {
			t.Errorf("app_id kabul edildi ama reddedilmeliydi: %q", id)
		}
	}
	for _, id := range []string{"blog", "my-app", "a", strings.Repeat("a", maxAppIDLen)} {
		if err := validateAppID(id); err != nil {
			t.Errorf("geçerli app_id reddedildi %q: %v", id, err)
		}
	}
}

func TestCommitSHARejectsTagInjection(t *testing.T) {
	// commit_sha `kadran/<app>:<sha>` etiketine giriyor. Hex dışı bir
	// karakter, etiketi başka bir imaja ya da registry'ye kaydırabilirdi.
	bad := []string{
		"", "abc", "ABCDEF1", "a1b2c3d4e5f!", "a1b2c3d:latest",
		"a1b2c3d/evil", "a1b2c3d@sha256:x", strings.Repeat("a", 65),
	}
	for _, sha := range bad {
		req := validCreateRequest()
		req.CommitSha = sha
		if err := validateCreate(req); err == nil {
			t.Errorf("commit_sha kabul edildi ama reddedilmeliydi: %q", sha)
		}
	}
}

func TestLimitsMustBeExplicitAndBounded(t *testing.T) {
	cases := map[string]*kadranv1.ResourceLimits{
		"nil":           nil,
		"tamamen sıfır": {},
		"bellek sıfır":  {MemoryBytes: 0, CpuMillis: 500, BlkioWeight: 500},
		"bellek çok az": {MemoryBytes: 1024, CpuMillis: 500, BlkioWeight: 500},
		"cpu sıfır":     {MemoryBytes: 256 << 20, CpuMillis: 0, BlkioWeight: 500},
		"cpu aşırı":     {MemoryBytes: 256 << 20, CpuMillis: maxCPUMillis + 1, BlkioWeight: 500},
		"blkio sıfır":   {MemoryBytes: 256 << 20, CpuMillis: 500, BlkioWeight: 0},
		"blkio aşırı":   {MemoryBytes: 256 << 20, CpuMillis: 500, BlkioWeight: 1001},
	}
	for ad, l := range cases {
		t.Run(ad, func(t *testing.T) {
			if err := validateLimits(l); err == nil {
				t.Error("limitsiz/geçersiz konteyner kabul edildi")
			}
		})
	}
}

func TestEnvRejectsMalformedKeysAndNUL(t *testing.T) {
	cases := map[string]map[string]string{
		"boş anahtar":    {"": "x"},
		"rakamla başlar": {"1PORT": "x"},
		"tire içerir":    {"MY-VAR": "x"},
		"eşittir içerir": {"A=B": "x"},
		"boşluk içerir":  {"MY VAR": "x"},
		"değerde NUL":    {"PORT": "30\x0000"},
		"anahtarda NUL":  {"PO\x00RT": "x"},
	}
	for ad, env := range cases {
		t.Run(ad, func(t *testing.T) {
			if err := validateEnv(env, maxEnvBytes); err == nil {
				t.Error("bozuk env kabul edildi")
			}
		})
	}

	tooMany := make(map[string]string, maxEnvEntries+1)
	for i := 0; i <= maxEnvEntries; i++ {
		tooMany["K"+strings.Repeat("x", i%40)+string(rune('a'+i%26))] = "v"
	}
	if len(tooMany) > maxEnvEntries {
		if err := validateEnv(tooMany, maxEnvBytes); err == nil {
			t.Error("sınırsız env kabul edildi")
		}
	}

	big := map[string]string{"BIG": strings.Repeat("x", maxEnvBytes+1)}
	if err := validateEnv(big, maxEnvBytes); err == nil {
		t.Error("aşırı büyük env kabul edildi")
	}
}

func TestSelectorAllowsAbsentReplicaButBoundsPresentOne(t *testing.T) {
	rel := &kadranv1.ReleaseRef{AppId: "blog", ReleaseId: "01hx9k2m"}

	// Replika VERİLMEMİŞ: sürümün tamamı seçilir — geçerli olmalı.
	if err := validateSelector(&kadranv1.ContainerSelector{Release: rel}); err != nil {
		t.Fatalf("replikasız seçici reddedildi: %v", err)
	}

	// Verilmişse sınır içinde olmalı.
	asiri := uint32(maxReplica)
	if err := validateSelector(&kadranv1.ContainerSelector{
		Release: rel, Replica: &asiri,
	}); err == nil {
		t.Error("sınır dışı replika kabul edildi")
	}

	sifir := uint32(0)
	if err := validateSelector(&kadranv1.ContainerSelector{
		Release: rel, Replica: &sifir,
	}); err != nil {
		t.Errorf("geçerli replika reddedildi: %v", err)
	}
}

func TestContainerPortMustBeInRange(t *testing.T) {
	for _, port := range []uint32{0, 65536, 1 << 20} {
		req := validCreateRequest()
		req.ContainerPort = port
		if err := validateCreate(req); err == nil {
			t.Errorf("geçersiz port kabul edildi: %d", port)
		}
	}
}

// ── Doğrulama gerçekten UÇ NOKTADA koşuyor mu ────────────────────────
//
// Yukarıdaki testlerin hepsi doğrulayıcıları DOĞRUDAN çağırıyor. Hiçbiri,
// handler'ın onları çağırdığını kanıtlamaz — çağırmayan bir handler bu
// dosyayı olduğu gibi geçirirdi. Aşağıdaki test tam olarak o boşluğu
// kapatıyor: kötü istek InvalidArgument, iyi istek Unimplemented almalı.
// İki kodun FARKLI olması, doğrulamanın sürücüden önce koştuğunu gösterir.

// newTestServer, gerçek bir günlük ve ULAŞILAMAZ bir Docker soketi taşıyan
// sunucu kurar.
//
// Soketin ulaşılamaz olması testin ta kendisi: doğrulamayı GEÇEN bir istek
// sürücüye ulaşır ve orada bağlantı hatası alır (codes.Internal), REDDEDİLEN
// bir istek ise sürücüye hiç ulaşmadan codes.InvalidArgument alır. İki kodun
// ayrışması, doğrulamanın ayrıcalıklı işten ÖNCE koştuğunun kanıtıdır.
func newTestServer(t *testing.T) *Server {
	t.Helper()
	srv, err := NewServer(ServerOptions{
		Journal:      openTestJournal(t),
		DockerSocket: filepath.Join(t.TempDir(), "yok.sock"),
		VolumeRoot:   filepath.Join(t.TempDir(), "volumes"),
		Vault:        testVaultIdentity,
	})
	if err != nil {
		t.Fatalf("sunucu kurulamadı: %v", err)
	}
	return srv
}

func openTestJournal(t *testing.T) *Journal {
	t.Helper()
	j, err := OpenJournal(JournalOptions{Path: filepath.Join(t.TempDir(), "audit.log")})
	if err != nil {
		t.Fatalf("günlük açılamadı: %v", err)
	}
	t.Cleanup(func() { _ = j.Close() })
	return j
}

func TestHandlersValidateBeforeAnythingElse(t *testing.T) {
	srv := newTestServer(t)

	kotuRef := &kadranv1.ContainerRef{
		Release: &kadranv1.ReleaseRef{AppId: "../evil", ReleaseId: "x"},
	}
	iyiSel := &kadranv1.ContainerSelector{
		Release: &kadranv1.ReleaseRef{AppId: "blog", ReleaseId: "01hx9k2m"},
	}
	kotuSel := &kadranv1.ContainerSelector{
		Release: &kadranv1.ReleaseRef{AppId: "../evil", ReleaseId: "x"},
	}

	kotuCreate := validCreateRequest()
	kotuCreate.Volumes[0].MountPath = "/proc/self"

	cases := []struct {
		ad   string
		kotu func() error
		iyi  func() error
	}{
		{
			"NetworkEnsure",
			func() error {
				_, err := srv.NetworkEnsure(t.Context(), &kadranv1.NetworkEnsureRequest{AppId: "../evil"})
				return err
			},
			func() error {
				_, err := srv.NetworkEnsure(t.Context(), &kadranv1.NetworkEnsureRequest{AppId: "blog"})
				return err
			},
		},
		{
			"ContainerCreate",
			func() error {
				_, err := srv.ContainerCreate(t.Context(), kotuCreate)
				return err
			},
			func() error {
				_, err := srv.ContainerCreate(t.Context(), validCreateRequest())
				return err
			},
		},
		{
			"ContainerStart",
			func() error {
				_, err := srv.ContainerStart(t.Context(), &kadranv1.ContainerStartRequest{Selector: kotuSel})
				return err
			},
			func() error {
				_, err := srv.ContainerStart(t.Context(), &kadranv1.ContainerStartRequest{Selector: iyiSel})
				return err
			},
		},
		{
			"ContainerStop",
			func() error {
				_, err := srv.ContainerStop(t.Context(), &kadranv1.ContainerStopRequest{
					Selector: iyiSel, TimeoutSeconds: maxStopTimeoutSeconds + 1,
				})
				return err
			},
			func() error {
				_, err := srv.ContainerStop(t.Context(), &kadranv1.ContainerStopRequest{
					Selector: iyiSel, TimeoutSeconds: 10,
				})
				return err
			},
		},
		{
			"ContainerRemove",
			func() error {
				_, err := srv.ContainerRemove(t.Context(), &kadranv1.ContainerRemoveRequest{Selector: kotuSel})
				return err
			},
			func() error {
				_, err := srv.ContainerRemove(t.Context(), &kadranv1.ContainerRemoveRequest{Selector: iyiSel})
				return err
			},
		},
		{
			"ContainerList",
			func() error {
				_, err := srv.ContainerList(t.Context(), &kadranv1.ContainerListRequest{AppId: "../evil"})
				return err
			},
			func() error {
				// Boş app_id KASITLI olarak geçerlidir: öksüz konteyner
				// taraması bunu gerektiriyor.
				_, err := srv.ContainerList(t.Context(), &kadranv1.ContainerListRequest{})
				return err
			},
		},
		{
			"ContainerLogs",
			func() error {
				return srv.ContainerLogs(&kadranv1.ContainerLogsRequest{Ref: kotuRef}, newLogStream())
			},
			func() error {
				return srv.ContainerLogs(&kadranv1.ContainerLogsRequest{
					Ref: &kadranv1.ContainerRef{Release: iyiSel.GetRelease()},
				}, newLogStream())
			},
		},
	}

	if len(cases) == 0 {
		t.Fatal("test bir şey ölçmüyor")
	}

	for _, c := range cases {
		t.Run(c.ad, func(t *testing.T) {
			if got := status.Code(c.kotu()); got != codes.InvalidArgument {
				t.Errorf("kötü istek %s aldı, InvalidArgument bekleniyordu — "+
					"handler doğrulamayı atlıyor olabilir", got)
			}
			// Geçerli istek doğrulamayı GEÇMELİ. Sürücüye ulaşıp orada
			// başarısız olması (Docker soketi yok) beklenen sonuçtur;
			// önemli olan InvalidArgument ALMAMASI — aksi hâlde
			// doğrulayıcı geçerli girdiyi de reddediyor demektir ve
			// yukarıdaki reddetme kontrolü hiçbir şey kanıtlamazdı.
			if got := status.Code(c.iyi()); got == codes.InvalidArgument {
				t.Errorf("geçerli istek de InvalidArgument aldı — "+
					"doğrulayıcı fazla dar, reddetme testi anlamsızlaşıyor (%v)", c.iyi())
			}
		})
	}
}

// Yan servis kimliği tire taşır; başka hiçbir tireli kimlik geçmez (K-194).
func TestReleaseRefAcceptsOnlyPartIDsWithDashes(t *testing.T) {
	for id, want := range map[string]bool{
		"01hx9k2m": true, "db": true, "part-mysql": true, "part-my-sql": true,
		"part-": false, "part-db": false, "part-redis": false, "part-1x": false,
		"xpart-mysql": false, "my-release": false, "part-../x": false, "part-MySQL": false,
		"part-abcdefghijklmnopq": false,
	} {
		err := validateReleaseRef(&kadranv1.ReleaseRef{AppId: "blog", ReleaseId: id})
		if (err == nil) != want {
			t.Errorf("%q: %v, geçerli olmalı mı: %t", id, err, want)
		}
	}
}
