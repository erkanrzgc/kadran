package dockerdrv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/appdb"
)

// Testler SAHTE bir Docker daemon'ına konuşur.
//
// Neden TCP üzerinden httptest: bu paketin testleri CI matrisinde
// Windows'ta da KOŞMALI. Unix soketine bağlı bir test yalnızca Linux'ta
// koşar ve "derleniyor ama koşmuyor" boşluğu bu projede daha önce gerçek
// hata sakladı (bkz. .github/workflows/ci.yml'deki arm64 notu).

type fakeDocker struct {
	*httptest.Server
	// requests, gelen her isteğin yolu ve gövdesi.
	requests []recorded
	// containers, /containers/json'ın döndüreceği kayıtlar.
	containers []listEntry
	// status, bir sonraki yanıtın HTTP kodu. 0 ise 200/201.
	status int
	// imageUser, /images/<ad>/json'ın bildireceği Config.User.
	// Boş dize "USER yok" demektir ve root anlamına gelir.
	imageUser string
	// networkCreateStatus, yalnız `POST /networks/create`'in kodu (0: 201).
	// status bütün isteklere uygulanıyor; ağ oluşturma 409 dönerken alt
	// ağ sorgusunun yanıt vermesi gerekiyor (K-150).
	networkCreateStatus int
	// networkSubnets, `GET /networks/<ad>`'ın bildireceği IPAM alt ağları.
	// nil ise gerçek bir varsayılan: 172.18.0.0/16.
	networkSubnets []string
	// stats, `GET /containers/<kimlik>/stats`'ın gövdesi. Kimlik yoksa
	// 404 (konteyner listeden sonra silinmiş gibi).
	stats map[string]string
}

type recorded struct {
	Method string
	Path   string
	Query  string
	Body   []byte
}

func newFakeDocker(t *testing.T) *fakeDocker {
	t.Helper()
	f := &fakeDocker{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, 0)
		if r.Body != nil {
			buf := make([]byte, 1<<16)
			n, _ := r.Body.Read(buf)
			body = buf[:n]
		}
		f.requests = append(f.requests, recorded{
			Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: body,
		})

		if f.status != 0 {
			w.WriteHeader(f.status)
			_, _ = w.Write([]byte(`{"message":"sahte hata"}`))
			return
		}
		if f.networkCreateStatus != 0 && strings.HasSuffix(r.URL.Path, "/networks/create") {
			w.WriteHeader(f.networkCreateStatus)
			_, _ = w.Write([]byte(`{"message":"sahte hata"}`))
			return
		}
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/networks/") {
			subnets := f.networkSubnets
			if subnets == nil {
				subnets = []string{"172.18.0.0/16"}
			}
			cfg := make([]map[string]string, 0, len(subnets))
			for _, s := range subnets {
				cfg = append(cfg, map[string]string{"Subnet": s})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"IPAM": map[string]any{"Config": cfg}})
			return
		}
		// Uzlaşma çağrısı: gerçek bir daemon gibi aralık bildir.
		if r.URL.Path == "/version" {
			_ = json.NewEncoder(w).Encode(map[string]string{
				"Version": "29.1.3", "ApiVersion": "1.48", "MinAPIVersion": "1.44",
			})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/stats") {
			id := path.Base(path.Dir(r.URL.Path))
			body, ok := f.stats[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"message":"No such container"}`))
				return
			}
			_, _ = w.Write([]byte(body))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/containers/json") {
			_ = json.NewEncoder(w).Encode(f.containers)
			return
		}
		// İmaj sorgusu: konteynerin hangi kullanıcıyla koşacağını
		// söyleyen tek kaynak. Hacim dizininin sahibi buradan türetiliyor.
		// ⚠ ÖNEK DEĞİL, İÇERİK araması: istemci API sürümünü yola
		// gömüyor (/v1.48/images/...). Önek kontrolü hiç eşleşmez ve
		// sahte daemon sessizce 201 döner — ilk yazımda tam bu oldu.
		if strings.Contains(r.URL.Path, "/images/") &&
			strings.HasSuffix(r.URL.Path, "/json") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Config": map[string]any{"User": f.imageUser},
			})
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"Id":"sahte"}`))
	}))
	t.Cleanup(f.Close)
	return f
}

// op, HAZIRLIK DIŞINDAKİ ilk isteği döndürür.
//
// İstemci her bağlantıda önce `/version` çağırıp API sürümünü uzlaşıyor;
// indeks 0'a bakan testler bu yüzden yanlış isteği inceler.
//
// İmaj sorgusu da hazırlıktır: hacimli bir konteyner oluşturulurken
// sürücü, sahipliği belirlemek için önce `/images/<etiket>/json`
// çağırıyor. O çağrının gövdesi BOŞ (GET) ve onu "ölçülen işlem" sanan
// test `unexpected end of JSON input` ile kırılır — hacim sahipliği
// eklenince tam bu oldu.
func (f *fakeDocker) op(t *testing.T) recorded {
	t.Helper()
	for _, r := range f.requests {
		if r.Path == "/version" {
			continue
		}
		if strings.Contains(r.Path, "/images/") && strings.HasSuffix(r.Path, "/json") {
			continue
		}
		return r
	}
	t.Fatal("hazırlık dışında hiç istek gitmedi — test bir şey ölçmüyor")
	return recorded{}
}

// client, sahte daemon'a konuşan bir istemci kurar.
func (f *fakeDocker) client(volumeRoot string) *Client {
	return &Client{http: f.Client(), base: f.URL, volumeRoot: volumeRoot}
}

// hardenedRoot, sertleştirme kontrolünü geçen sahte bir mountinfo kurar.
func hardenedRoot(t *testing.T, opts string) string {
	t.Helper()
	// ⚠ Kök GEÇİCİ dizin, üretim yolu DEĞİL.
	//
	// Eskiden burada "/var/lib/kadran/volumes" sabiti duruyordu ve
	// zararsızdı: sürücü yalnızca bir bind DİZESİ üretiyordu, diske
	// dokunmuyordu. Hacim sahipliği eklenince sürücü artık dizini
	// GERÇEKTEN oluşturuyor — sabit yol, testin geliştirme makinesinde
	// (ve Windows'ta C:ar\...) gerçek dizin yaratması demekti.
	dir := t.TempDir()
	root := filepath.ToSlash(filepath.Join(dir, "volumes"))
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, "mountinfo")
	line := "415 406 8:1 /vol " + root + " " + opts + " - ext4 /dev/sda1 rw\n"
	if err := os.WriteFile(f, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	old := mountinfoPath
	mountinfoPath = f
	t.Cleanup(func() { mountinfoPath = old })
	return root
}

func validSpec() CreateSpec {
	return CreateSpec{
		AppID: "blog", ReleaseID: "r1", Replica: 0,
		CommitSHA:   "7fd1a60b01f91b314f59955a4e4d4e80d8edf11d",
		Env:         map[string]string{"PORT": "8080"},
		MemoryBytes: 256 << 20, CPUMillis: 500, BlkioWeight: 500,
		ContainerPort: 8080,
	}
}

// ── Pozitif kontrol ──────────────────────────────────────────────────

// TestCreateSendsExpectedBody, geçerli bir isteğin GEÇTİĞİNİ doğrular.
//
// Aşağıdaki reddetme testlerinin anlamlı olması buna bağlı: her şeyi
// reddeden bir sürücü de o testleri geçerdi.
func TestCreateSendsExpectedBody(t *testing.T) {
	f := newFakeDocker(t)
	c := f.client(hardenedRoot(t, "rw,nosuid,nodev,relatime"))

	if err := c.ContainerCreate(context.Background(), validSpec()); err != nil {
		t.Fatalf("geçerli istek reddedildi: %v", err)
	}
	op := f.op(t)
	var body map[string]any
	if err := json.Unmarshal(op.Body, &body); err != nil {
		t.Fatalf("gövde çözümlenemedi: %v", err)
	}
	if got := body["Image"]; got != "kadran/blog:7fd1a60b01f91b314f59955a4e4d4e80d8edf11d" {
		t.Errorf("Image %v", got)
	}
	if !strings.Contains(op.Query, "kadran_blog_r1_0") {
		t.Errorf("konteyner adı beklenen biçimde değil: %s", op.Query)
	}
}

// Uygulama veritabanına "db" adıyla ulaşır (K-171). Takma ad istekten gelmez,
// yalnız ayrılmış sürüm adından türer: bir uygulama sürümü onu alabilseydi
// parolalı bağlantıyı kendine çekebilirdi.
func TestOnlyServersGetANetworkAlias(t *testing.T) {
	for _, tc := range []struct{ release, want string }{
		{appdb.ReleaseID, `{"EndpointsConfig":{"kadran-blog":{"Aliases":["db"]}}}`},
		{appdb.JobReleaseID, ""},
		{appdb.RedisReleaseID, `{"EndpointsConfig":{"kadran-blog":{"Aliases":["redis"]}}}`},
		{appdb.RedisJobReleaseID, ""},
		{"part-my-sql", `{"EndpointsConfig":{"kadran-blog":{"Aliases":["my-sql"]}}}`},
		{"part-", ""},
		{"part-db", ""},
		{"part-redis", ""},
		{"xpart-mysql", ""},
		{"part-1", ""},
		{"r1", ""},
	} {
		t.Run(tc.release, func(t *testing.T) {
			f := newFakeDocker(t)
			c := f.client(hardenedRoot(t, "rw,nosuid,nodev,relatime"))
			spec := validSpec()
			spec.ReleaseID = tc.release
			if err := c.ContainerCreate(t.Context(), spec); err != nil {
				t.Fatal(err)
			}
			var body struct{ NetworkingConfig json.RawMessage }
			if err := json.Unmarshal(f.op(t).Body, &body); err != nil {
				t.Fatal(err)
			}
			if got := string(body.NetworkingConfig); got != tc.want {
				t.Errorf("NetworkingConfig %q, %q bekleniyordu", got, tc.want)
			}
		})
	}
}

// ── Tehlikeli alanların YOKLUĞU ──────────────────────────────────────

// TestCreateBodyOmitsDangerousFields, tehlikeli seçeneklerin TELDE HİÇ
// GÖRÜNMEDİĞİNİ doğrular.
//
// "false gönderiliyor" yetmez: alan gövdede varsa ileride biri ona true
// atayabilir. Bu test, alanın TEMSİL EDİLEMEZ olduğunu — yani gövdede hiç
// bulunmadığını — zorlar. Şemadaki aynı kuralın sürücü katmanındaki
// karşılığı budur.
func TestCreateBodyOmitsDangerousFields(t *testing.T) {
	f := newFakeDocker(t)
	c := f.client(hardenedRoot(t, "rw,nosuid,nodev,relatime"))
	if err := c.ContainerCreate(context.Background(), validSpec()); err != nil {
		t.Fatal(err)
	}

	wire := string(f.op(t).Body)
	for _, forbidden := range []string{
		"Privileged", "CapAdd", "Devices", "PidMode", "UsernsMode",
		"IpcMode", "CgroupParent", "Sysctls", "DeviceCgroupRules",
		"PortBindings", "PublishAllPorts",
	} {
		if strings.Contains(wire, forbidden) {
			t.Errorf("gövdede %q alanı var — temsil edilemez olmalıydı:\n%s", forbidden, wire)
		}
	}
}

// TestCreatePinsSecurityOpt, no-new-privileges'ın gönderildiğini ve
// seccomp'a DOKUNULMADIĞINI doğrular.
//
// seccomp'u açıkça yazmamak kasıtlı: Docker varsayılan profili kendisi
// uygular, ama SecurityOpt'a bir seccomp girdisi yazmak onu DEĞİŞTİRMEK
// demektir ve ileride yanlış bir profilin yazılmasına kapı açar.
func TestCreatePinsSecurityOpt(t *testing.T) {
	f := newFakeDocker(t)
	c := f.client(hardenedRoot(t, "rw,nosuid,nodev,relatime"))
	if err := c.ContainerCreate(context.Background(), validSpec()); err != nil {
		t.Fatal(err)
	}

	var body struct {
		HostConfig struct {
			SecurityOpt   []string `json:"SecurityOpt"`
			NetworkMode   string   `json:"NetworkMode"`
			RestartPolicy struct {
				Name string `json:"Name"`
			} `json:"RestartPolicy"`
		} `json:"HostConfig"`
	}
	if err := json.Unmarshal(f.op(t).Body, &body); err != nil {
		t.Fatal(err)
	}

	hc := body.HostConfig
	if len(hc.SecurityOpt) != 1 || hc.SecurityOpt[0] != "no-new-privileges:true" {
		t.Errorf("SecurityOpt %v", hc.SecurityOpt)
	}
	if strings.Contains(strings.Join(hc.SecurityOpt, ","), "seccomp") {
		t.Error("SecurityOpt seccomp'a dokunuyor — varsayılan profil değiştirilmemeli")
	}
	if hc.NetworkMode != "kadran-blog" {
		t.Errorf("NetworkMode %q — app_id'den türetilmeli", hc.NetworkMode)
	}
	if hc.RestartPolicy.Name != "no" {
		t.Errorf("RestartPolicy %q — yeniden başlatma sağlık denetçisinin işi", hc.RestartPolicy.Name)
	}
}

// TestCreateDropsAllCapabilities, Docker'ın VARSAYILAN yetenek setinin
// kaldırıldığını doğrular.
//
// ── Bu testin koruduğu şey ──────────────────────────────────────────
//
// `no-new-privileges` yalnızca yetenek KAZANMAYI engeller; hâlihazırda
// verilmiş olanları düşürmez. Docker'ın varsayılanı boş değil ~14
// yetenektir. ÖLÇÜLDÜ: canlı sunucuda root olarak koşan bir uygulamanın
// CapEff'i 0xa80425fb'ydi — yani CHOWN, SETUID, SETGID, MKNOD ve NET_RAW
// dahil tam varsayılan set. NET_RAW tek başına ortak köprüde ARP/DNS
// sahteciliğine yeter.
//
// Bu yüzden düşürme POZİTİF olarak ifade edilmek zorunda: bir alanın
// yokluğu varsayılanı kaldırmaz.
func TestCreateDropsAllCapabilities(t *testing.T) {
	f := newFakeDocker(t)
	c := f.client(hardenedRoot(t, "rw,nosuid,nodev,relatime"))
	if err := c.ContainerCreate(context.Background(), validSpec()); err != nil {
		t.Fatal(err)
	}

	raw := f.op(t).Body

	var body struct {
		HostConfig struct {
			CapDrop   []string `json:"CapDrop"`
			PidsLimit int64    `json:"PidsLimit"`
		} `json:"HostConfig"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}

	hc := body.HostConfig
	if len(hc.CapDrop) != 1 || hc.CapDrop[0] != "ALL" {
		t.Errorf("CapDrop %v — varsayılan yetenek seti kaldırılmıyor; "+
			"no-new-privileges bunu YAPMAZ", hc.CapDrop)
	}

	// Sayı SABİTTEN okunmuyor: defaultPidsLimit'i 1'e çeksek bu iddia
	// yine de mekanizmayı sınar. Değerin makullüğü ayrı testte.
	if hc.PidsLimit != 512 {
		t.Errorf("PidsLimit %d, 512 bekleniyordu — çatallanma sınırsızsa "+
			"bir fork bombası host'un PID tablosunu tüketir", hc.PidsLimit)
	}

	// CapAdd HİÇ gönderilmemeli: yetenek geri ekleme yolu kapalı kalmalı.
	if bytes.Contains(raw, []byte("CapAdd")) {
		t.Errorf("gövdede CapAdd geçiyor — yetenek geri ekleme yolu "+
			"açılmış: %s", raw)
	}
}

// TestPidsLimitIsBounded, seçilen sınırın hem var hem makul olduğunu
// doğrular.
//
// Yukarıdaki test mekanizmayı sınıyor, bu test SEÇİMİ. İkisi ayrı: biri
// "sınır gönderiliyor mu", öteki "gönderilen sınır işe yarıyor mu".
// 0 Docker'da SINIRSIZ demektir ve sessizce korumasız bırakırdı.
func TestPidsLimitIsBounded(t *testing.T) {
	if defaultPidsLimit <= 0 {
		t.Fatalf("defaultPidsLimit %d — 0 ve negatif Docker'da SINIRSIZ demek",
			defaultPidsLimit)
	}
	if defaultPidsLimit > 4096 {
		t.Errorf("defaultPidsLimit %d — bu kadar yüksek bir tavan fork "+
			"bombasını durdurmaz", defaultPidsLimit)
	}
}

// ── Günlük rotasyonu ─────────────────────────────────────────────────

// TestCreatePinsLogRotation, oluşturma gövdesinin günlük tavanını
// TAŞIDIĞINI doğrular.
//
// ── Bu testin koruduğu şey ──────────────────────────────────────────
//
// Canlı sunucuda ölçüldü: `/var/lib/docker`ın %71'i (289/408 MB)
// döndürülmeyen JSON günlüğüydü ve tek bir ÇALIŞAN konteyner 110 MB
// biriktirmişti. Docker'ın varsayılanı sınırsız, yani alanı yazmamak
// tavanı koymaz — CapDrop ile aynı sınıf.
//
// `Type` ayrıca sınanıyor ve bu gereksiz değil: sürücü json-file
// olmazsa `max-size` geçersiz bir seçenek olur VE ContainerLogs okuyamaz.
// Yani tek bir eksik alan hem tavanı hem `kadran logs`'u düşürür.
func TestCreatePinsLogRotation(t *testing.T) {
	f := newFakeDocker(t)
	c := f.client(hardenedRoot(t, "rw,nosuid,nodev,relatime"))
	if err := c.ContainerCreate(context.Background(), validSpec()); err != nil {
		t.Fatal(err)
	}

	var body struct {
		HostConfig struct {
			LogConfig struct {
				Type   string            `json:"Type"`
				Config map[string]string `json:"Config"`
			} `json:"LogConfig"`
		} `json:"HostConfig"`
	}
	if err := json.Unmarshal(f.op(t).Body, &body); err != nil {
		t.Fatal(err)
	}

	lc := body.HostConfig.LogConfig
	if lc.Type != "json-file" {
		t.Errorf("LogConfig.Type %q — json-file değilse max-size geçersiz "+
			"bir seçenek olur ve ContainerLogs günlüğü okuyamaz", lc.Type)
	}
	// ⚠ Değerler SABİTLERLE KARŞILAŞTIRILIYOR, "boş değil" ile DEĞİL.
	//
	// Bu, PidsLimit testinden bilerek ayrılıyor. Orada sabit test içinde
	// tekrarlanıyor (512), çünkü tek bir sayı. Burada iki test var:
	// aşağıdaki TestLogRotationIsBounded SABİTLERİ doğruluyor, bu test
	// GÖVDEYİ. İkisi birbirine bağlanmazsa arada bir delik kalır —
	// gövdeye elle `"max-size": "0"` yazan bir değişiklik "boş değil"
	// iddiasını geçer, sabit denetimi de sabite hiç dokunulmadığı için
	// geçer, ve tavan sessizce kalkar.
	//
	// Bağ kurulunca zincir kapanıyor: gövde sabiti taşıyor + sabit
	// sınırlı ⇒ gövde sınırlı.
	if got := lc.Config["max-size"]; got != defaultLogMaxSize {
		t.Errorf("max-size %q, %q bekleniyordu — Docker'ın varsayılanı "+
			"SINIRSIZ, alanı yazmamak tavan koymaz", got, defaultLogMaxSize)
	}
	if got := lc.Config["max-file"]; got != defaultLogMaxFiles {
		t.Errorf("max-file %q, %q bekleniyordu — rotasyon dosya sayısı "+
			"sınırsız kalır", got, defaultLogMaxFiles)
	}
}

// TestLogRotationIsBounded, SEÇİLEN değerlerin gerçekten bir tavan
// ürettiğini doğrular.
//
// Yukarıdaki test mekanizmayı sınıyor, bu test seçimi. Ayrım taşıyıcı:
// `max-size: "0"` gönderilse gövde yine dolu görünür ama tavan YOKTUR.
func TestLogRotationIsBounded(t *testing.T) {
	n, err := strconv.Atoi(defaultLogMaxFiles)
	if err != nil || n < 1 {
		t.Fatalf("defaultLogMaxFiles %q — sayısal ve en az 1 olmalı",
			defaultLogMaxFiles)
	}
	if n > 10 {
		t.Errorf("defaultLogMaxFiles %q — tavan = dosya × boyut, "+
			"bu kadar çok dosya tavanı anlamsızlaştırır", defaultLogMaxFiles)
	}

	size := defaultLogMaxSize
	unit := size[len(size)-1]
	if unit != 'k' && unit != 'm' && unit != 'g' {
		t.Fatalf("defaultLogMaxSize %q — birimsiz değeri Docker BAYT sayar; "+
			"k/m/g bekleniyordu", size)
	}
	v, err := strconv.Atoi(size[:len(size)-1])
	if err != nil || v <= 0 {
		t.Fatalf("defaultLogMaxSize %q — 0 ve ayrıştırılamayan değer "+
			"tavanı kaldırır", size)
	}
	if unit == 'g' || (unit == 'm' && v > 100) {
		t.Errorf("defaultLogMaxSize %q — konteyner başına bu kadar günlük, "+
			"tavanın çözmek için var olduğu sorunun kendisi", size)
	}
}

// ── Hacim sertleştirmesi ─────────────────────────────────────────────

// TestCreateRefusesWhenVolumeRootNotHardened, sertleştirme yoksa hacimli
// konteynerin OLUŞTURULMADIĞINI doğrular.
//
// Bu testin var olma sebebi ölçülmüş bir sessiz arızadır: mount birimi bir
// yeniden başlatmayı geçemedi ve hiçbir hata üretmeden hacimler
// korumasız açıldı (docs/decisions.md K-039).
func TestCreateRefusesWhenVolumeRootNotHardened(t *testing.T) {
	spec := validSpec()
	spec.Mounts = []Mount{{VolumeName: "data", MountPath: "/data"}}

	cases := []struct{ name, opts string }{
		{"iki bayrak da yok", "rw,relatime"},
		{"yalnızca nosuid var", "rw,nosuid,relatime"},
		{"yalnızca nodev var", "rw,nodev,relatime"},
		{"benzer isimli bayrak", "rw,nodevfoo,nosuidbar,relatime"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeDocker(t)
			c := f.client(hardenedRoot(t, tc.opts))
			if err := c.ContainerCreate(context.Background(), spec); err == nil {
				t.Fatal("sertleştirilmemiş hacim kökünde konteyner oluşturuldu")
			}
			if len(f.requests) != 0 {
				t.Errorf("reddedilmesine rağmen %d istek Docker'a gitti", len(f.requests))
			}
		})
	}
}

// TestCreateAllowsHardenedVolumeRoot, POZİTİF KONTROL: bayraklar varken
// hacimli konteyner oluşturulabilmeli.
func TestCreateAllowsHardenedVolumeRoot(t *testing.T) {
	spec := validSpec()
	spec.Mounts = []Mount{{VolumeName: "data", MountPath: "/data"}}

	// chown dikişi: bu test Windows'ta da koşuyor ve os.Chown orada yok.
	captureChown(t)
	f := newFakeDocker(t)
	root := hardenedRoot(t, "rw,nosuid,nodev,relatime")
	c := f.client(root)
	if err := c.ContainerCreate(context.Background(), spec); err != nil {
		t.Fatalf("sertleştirilmiş kökte reddedildi: %v", err)
	}

	var body struct {
		HostConfig struct {
			Binds []string `json:"Binds"`
		} `json:"HostConfig"`
	}
	if err := json.Unmarshal(f.op(t).Body, &body); err != nil {
		t.Fatal(err)
	}
	// Beklenen dize KÖKTEN türetiliyor: kök artık geçici bir dizin.
	want := root + "/blog/data:/data"
	if len(body.HostConfig.Binds) != 1 || body.HostConfig.Binds[0] != want {
		t.Errorf("Binds %v, beklenen [%s]", body.HostConfig.Binds, want)
	}
}

// TestVolumeRootMustBeItsOwnMount, hacim kökünün ÜST mount'unun
// bayraklarına yaslanılmadığını doğrular.
//
// mountinfo'da yalnızca `/` varsa ve kontrol alt dizin eşleşmesi kabul
// etseydi, kök dosya sisteminin bayrakları hacim kökününmüş gibi okunur
// ve kontrol sistematik olarak yanlış cevap verirdi.
func TestVolumeRootMustBeItsOwnMount(t *testing.T) {
	f := filepath.Join(t.TempDir(), "mountinfo")
	// Yalnızca kök mount var, hacim kökü YOK.
	line := "1 0 8:1 / / rw,nosuid,nodev,relatime - ext4 /dev/sda1 rw\n"
	if err := os.WriteFile(f, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	old := mountinfoPath
	mountinfoPath = f
	t.Cleanup(func() { mountinfoPath = old })

	c := &Client{volumeRoot: "/var/lib/kadran/volumes"}
	err := c.checkVolumeRootHardened()
	if err == nil {
		t.Fatal("hacim kökü ayrı mount olmadığı hâlde kontrol geçti")
	}
	if !strings.Contains(err.Error(), "separate mount") {
		t.Errorf("hata sebebi belirsiz: %v", err)
	}
}

// TestLastMountWins, aynı yola yığılmış mount'larda SONUNCUSUNUN etkin
// sayıldığını doğrular.
//
// Sertleştirilmiş bir mount'un üzerine sertleştirilmemiş biri bağlanırsa
// etkin olan ikincisidir; ilkini okumak korumayı olduğundan iyi gösterir.
func TestLastMountWins(t *testing.T) {
	f := filepath.Join(t.TempDir(), "mountinfo")
	root := "/var/lib/kadran/volumes"
	data := "415 406 8:1 /a " + root + " rw,nosuid,nodev,relatime - ext4 /dev/sda1 rw\n" +
		"416 406 8:1 /b " + root + " rw,relatime - ext4 /dev/sda1 rw\n"
	if err := os.WriteFile(f, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	old := mountinfoPath
	mountinfoPath = f
	t.Cleanup(func() { mountinfoPath = old })

	c := &Client{volumeRoot: root}
	if err := c.checkVolumeRootHardened(); err == nil {
		t.Fatal("üste bağlanan sertleştirilmemiş mount fark edilmedi")
	}
}

// ── Etiket disiplini ─────────────────────────────────────────────────

// TestListIgnoresContainersWithoutKadranLabels, daemon'ın döndürdüğü ama
// Kadran etiketi TAŞIMAYAN kayıtların elendiğini doğrular.
//
// Filtreyi daemon uyguluyor. Bir güvenlik özelliğini uzak tarafın doğru
// davranmasına bağlamak ona güvenmek demektir; oysa bu sürücünün var olma
// sebebi güvenmemek. Burada daemon KASTEN yabancı kayıt döndürüyor.
func TestListIgnoresContainersWithoutKadranLabels(t *testing.T) {
	f := newFakeDocker(t)
	f.containers = []listEntry{
		{ID: "yabanci", State: "running", Labels: map[string]string{"com.example": "db"}},
		{ID: "etiketsiz", State: "running"},
		{ID: "eksik", State: "running", Labels: map[string]string{"kadran.app_id": "blog"}},
		{ID: "bizim", State: "running", Labels: map[string]string{
			"kadran.app_id": "blog", "kadran.release_id": "r1", "kadran.replica": "0",
		}},
	}
	c := f.client("/var/lib/kadran/volumes")

	got, err := c.ContainerList(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "bizim" {
		t.Fatalf("%d konteyner döndü (%v) — yalnızca tam etiketli olan geçmeliydi", len(got), got)
	}
}

// TestSelectorNeverTouchesForeignContainers, seçicinin yabancı bir
// konteynere ASLA ulaşmadığını doğrular.
//
// Yıkıcı uçların (stop/remove) kimliği yalnızca KENDİ listemizden alması
// bu yüzden önemli: dışarıdan kimlik alınsaydı ele geçirilmiş bir kadrand
// veritabanı konteynerini silebilirdi.
func TestSelectorNeverTouchesForeignContainers(t *testing.T) {
	f := newFakeDocker(t)
	f.containers = []listEntry{
		{ID: "veritabani", State: "running", Labels: map[string]string{"com.example": "postgres"}},
	}
	c := f.client("/var/lib/kadran/volumes")

	n, err := c.ContainerRemove(context.Background(), Selector{AppID: "blog", ReleaseID: "r1"})
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d konteyner silindi, 0 bekleniyordu", n)
	}
	for _, req := range f.requests {
		if req.Method == http.MethodDelete {
			t.Errorf("yabancı konteynere DELETE gitti: %s", req.Path)
		}
	}
}

// TestSelectorNarrowsToReplica, replika verildiğinde yalnızca onun
// seçildiğini doğrular.
func TestSelectorNarrowsToReplica(t *testing.T) {
	f := newFakeDocker(t)
	f.containers = []listEntry{
		{ID: "c0", State: "running", Labels: map[string]string{
			"kadran.app_id": "blog", "kadran.release_id": "r1", "kadran.replica": "0"}},
		{ID: "c1", State: "running", Labels: map[string]string{
			"kadran.app_id": "blog", "kadran.release_id": "r1", "kadran.replica": "1"}},
	}
	c := f.client("/var/lib/kadran/volumes")

	all, err := c.ContainerStart(context.Background(), Selector{AppID: "blog", ReleaseID: "r1"})
	if err != nil || all != 2 {
		t.Fatalf("sürüm düzeyi seçim: %d konteyner, hata %v — 2 bekleniyordu", all, err)
	}

	one := uint32(1)
	f.requests = nil
	n, err := c.ContainerStart(context.Background(), Selector{AppID: "blog", ReleaseID: "r1", Replica: &one})
	if err != nil || n != 1 {
		t.Fatalf("replika düzeyi seçim: %d konteyner, hata %v — 1 bekleniyordu", n, err)
	}
	for _, req := range f.requests {
		if strings.Contains(req.Path, "/c0/") {
			t.Error("replika 1 istendi ama replika 0'a dokunuldu")
		}
	}
}

// TestRemoveKeepsVolumes, silmenin hacimlere DOKUNMADIĞINI doğrular.
//
// Konteyner silmek geri alınabilir, hacim silmek değildir ve §1.3 gereği
// TOTP kapısına tabidir.
func TestRemoveKeepsVolumes(t *testing.T) {
	f := newFakeDocker(t)
	f.containers = []listEntry{
		{ID: "c0", State: "exited", Labels: map[string]string{
			"kadran.app_id": "blog", "kadran.release_id": "r1", "kadran.replica": "0"}},
	}
	c := f.client("/var/lib/kadran/volumes")

	if _, err := c.ContainerRemove(context.Background(), Selector{AppID: "blog", ReleaseID: "r1"}); err != nil {
		t.Fatal(err)
	}
	var seen bool
	for _, req := range f.requests {
		if req.Method != http.MethodDelete {
			continue
		}
		seen = true
		if strings.Contains(req.Query, "v=true") {
			t.Errorf("silme hacimleri de kaldırıyor: %s", req.Query)
		}
	}
	if !seen {
		t.Fatal("hiç DELETE gitmedi — test bir şey ölçmüyor")
	}
}

// ── Ağ ───────────────────────────────────────────────────────────────

// TestNetworkEnsureTreatsConflictAsSuccess, var olan ağın hata
// sayılmadığını doğrular ("ensure" semantiği).
func TestNetworkEnsureTreatsConflictAsSuccess(t *testing.T) {
	f := newFakeDocker(t)
	f.networkCreateStatus = http.StatusConflict
	c := f.client("/var/lib/kadran/volumes")

	name, err := c.NetworkEnsure(context.Background(), "blog")
	if err != nil {
		t.Fatalf("409 hata sayıldı: %v", err)
	}
	if name != "kadran-blog" {
		t.Errorf("ağ adı %q", name)
	}
}

// TestNetworkEnsurePropagatesRealErrors, 409 DIŞINDAKİ hataların
// yutulmadığını doğrular.
//
// Pozitif kontrolün tersi: yukarıdaki test 409'u başarı sayıyor, bu test
// o gevşemenin diğer hataları da kapsamadığını gösteriyor.
func TestNetworkEnsurePropagatesRealErrors(t *testing.T) {
	f := newFakeDocker(t)
	// Yalnız oluşturma düşüyor: alt ağ sorgusu da düşseydi, 409 kuralı
	// bozulduğunda hata yine dönerdi ve test yanlış sebeple yeşil kalırdı.
	f.networkCreateStatus = http.StatusInternalServerError
	c := f.client("/var/lib/kadran/volumes")

	if _, err := c.NetworkEnsure(context.Background(), "blog"); err == nil {
		t.Fatal("500 yutuldu")
	}
}

// ağSilindiMi, sürücünün ağı silmek için istek gönderip göndermediği.
func agSilindiMi(f *fakeDocker) bool {
	for _, r := range f.requests {
		if r.Method == http.MethodDelete && strings.Contains(r.Path, "/networks/kadran-blog") {
			return true
		}
	}
	return false
}

// TestNetworkEnsureRejectsSubnetOutsidePool: Docker'ın varsayılan havuzu
// 172.x tükenince 192.168'e geçer (K-070). O ağdaki uygulamaya kadrand
// yoklama yapamaz, aracı rotasını reddeder; dağıtım burada, açık bir
// hatayla durmalı ve bu çağrının oluşturduğu ağ geride kalmamalı (K-150).
func TestNetworkEnsureRejectsSubnetOutsidePool(t *testing.T) {
	f := newFakeDocker(t)
	f.networkSubnets = []string{"192.168.0.0/20"}
	c := f.client("/var/lib/kadran/volumes")

	_, err := c.NetworkEnsure(context.Background(), "blog")
	if err == nil || !strings.Contains(err.Error(), "default-address-pools") {
		t.Fatalf("havuz dışı alt ağ kabul edildi ya da hata çareyi söylemiyor: %v", err)
	}
	if !agSilindiMi(f) {
		t.Error("bu çağrının oluşturduğu ağ silinmedi — bir sonraki dağıtım onu 409 ile 'var' sayardı")
	}
}

// TestNetworkEnsureKeepsExistingNetworkOnBadSubnet: önceden var olan ağın
// üzerinde konteyner olabilir; reddedilir ama SİLİNMEZ.
func TestNetworkEnsureKeepsExistingNetworkOnBadSubnet(t *testing.T) {
	f := newFakeDocker(t)
	f.networkCreateStatus = http.StatusConflict
	f.networkSubnets = []string{"192.168.16.0/20"}
	c := f.client("/var/lib/kadran/volumes")

	if _, err := c.NetworkEnsure(context.Background(), "blog"); err == nil {
		t.Fatal("var olan havuz dışı ağ kabul edildi")
	}
	if agSilindiMi(f) {
		t.Error("var olan ağ silindi — üzerindeki konteynerler ağsız kalırdı")
	}
}

// TestNetworkEnsureSubnetRule, alt ağ kuralının iki yönünü de ölçer:
// havuz içindekiler geçer (kontrol grubu), sınırın hemen dışı ve bozuk
// yanıt düşer.
func TestNetworkEnsureSubnetRule(t *testing.T) {
	durumlar := []struct {
		ad      string
		subnets []string
		gecer   bool
	}{
		{"varsayılan /16", []string{"172.18.0.0/16"}, true},
		{"havuzun ilk bloğu", []string{"172.16.0.0/16"}, true},
		{"havuzun son bloğu", []string{"172.31.0.0/16"}, true},
		{"operatörün /24 havuzu", []string{"172.20.5.0/24"}, true},
		{"IPv6 yok sayılır", []string{"172.19.0.0/16", "fd00:1::/64"}, true},
		{"havuzun hemen üstü", []string{"172.32.0.0/16"}, false},
		{"havuzun hemen altı", []string{"172.15.0.0/16"}, false},
		{"havuzdan geniş", []string{"172.16.0.0/11"}, false},
		{"biri içeride biri dışarıda", []string{"172.18.0.0/16", "10.0.0.0/16"}, false},
		{"biri içeride biri bozuk", []string{"172.18.0.0/16", "bozuk"}, false},
		{"yalnız IPv6", []string{"fd00:1::/64"}, false},
		{"alt ağ yok", []string{}, false},
		{"ayrıştırılamayan", []string{"bozuk"}, false},
	}
	for _, d := range durumlar {
		f := newFakeDocker(t)
		f.networkSubnets = d.subnets
		c := f.client("/var/lib/kadran/volumes")
		_, err := c.NetworkEnsure(context.Background(), "blog")
		if (err == nil) != d.gecer {
			t.Errorf("%s %v: hata = %v, geçmesi bekleniyordu: %v", d.ad, d.subnets, err, d.gecer)
		}
	}
}

// TestNetworkNameIsDerived, ağ adının app_id'den türetildiğini doğrular.
func TestNetworkNameIsDerived(t *testing.T) {
	if got := NetworkName("blog"); got != "kadran-blog" {
		t.Errorf("NetworkName = %q", got)
	}
}

// Uygulamanın Postgres'i ile Redis'i aynı commit'ten derlenir: adları aynı
// olsaydı ikinci derleme birincinin yerine geçerdi (K-172). Ad üç yerde
// kuruluyor; biri ayrışsa konteyner yanlış imajla ya da yanlış sahiple kalkardı.
func TestImageNameFollowsTheRelease(t *testing.T) {
	captureChown(t)
	const sha = "7fd1a60b01f91b314f59955a4e4d4e80d8edf11d"
	for release, want := range map[string]string{
		"r1":                    "kadran/blog:" + sha,
		appdb.ReleaseID:         "kadran/blog:" + sha,
		appdb.JobReleaseID:      "kadran/blog:" + sha,
		appdb.RedisReleaseID:    "kadran/blog:redis-" + sha,
		appdb.RedisJobReleaseID: "kadran/blog:redis-" + sha,
		"part-my-sql":           "kadran/blog:part-my-sql-" + sha,
		"xpart-my-sql":          "kadran/blog:" + sha,
	} {
		f := newFakeDocker(t)
		f.imageUser = "999"
		c := f.client(hardenedRoot(t, "rw,nosuid,nodev,relatime"))

		// Sahte daemon aux karesi üretmiyor; derleme hatayla biter.
		_, _ = c.ImageBuild(t.Context(), BuildSpec{AppID: "blog", ReleaseID: release, CommitSHA: sha},
			func([]byte, bool) error { return nil })
		q, err := url.ParseQuery(f.op(t).Query)
		if err != nil {
			t.Fatal(err)
		}
		if got := q.Get("t"); got != want {
			t.Errorf("%s: derlenen ad %q, %q bekleniyordu", release, got, want)
		}

		f.requests = nil
		spec := validSpec()
		spec.ReleaseID, spec.CommitSHA = release, sha
		spec.Mounts = []Mount{{VolumeName: "veri", MountPath: "/data"}}
		if err := c.ContainerCreate(t.Context(), spec); err != nil {
			t.Fatal(err)
		}
		var body struct{ Image string }
		if err := json.Unmarshal(f.op(t).Body, &body); err != nil {
			t.Fatal(err)
		}
		if body.Image != want {
			t.Errorf("%s: konteynerin imajı %q, %q bekleniyordu", release, body.Image, want)
		}
		if !slices.ContainsFunc(f.requests, func(r recorded) bool { return strings.HasSuffix(r.Path, "/images/"+want+"/json") }) {
			t.Errorf("%s: disk sahibi %q imajından okunmadı", release, want)
		}
	}
}

// ── API sürümü uzlaşması ─────────────────────────────────────────────

// TestVersionNegotiationCoversMeasuredDaemons, bugün ÖLÇÜLEN iki
// daemon'ın da desteklendiğini doğrular.
//
// Sabit pin bu ikisini AYNI ANDA memnun edemiyordu ve bu teorik değil:
// v1.51 CI runner'ında "too new", v1.41 Docker 29.1.3'te "too old" hatası
// verdi. Uzlaşma tam olarak bu çatışmayı çözmek için var.
func TestVersionNegotiationCoversMeasuredDaemons(t *testing.T) {
	cases := []struct {
		name, dMin, dMax, want string
	}{
		{"CI runner (maks 1.48)", "1.24", "1.48", "v1.48"},
		{"Docker 29.1.3 (min 1.44)", "1.44", "1.52", "v1.48"},
		{"tam üst sınırımızda", "1.44", "1.44", "v1.44"},
		{"MinAPIVersion bildirmeyen eski daemon", "", "1.45", "v1.45"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := pickVersion(tc.dMin, tc.dMax)
			if err != nil {
				t.Fatalf("uzlaşma başarısız: %v", err)
			}
			if got != tc.want {
				t.Errorf("seçilen %q, beklenen %q", got, tc.want)
			}
		})
	}
}

// TestVersionNegotiationFailsClosed, ortak sürüm yoksa HATA verildiğini
// doğrular.
//
// Sessizce sürümsüz isteğe düşmek kabul edilemez: sürümsüz istek
// daemon'ın en yenisine düşer ve alan anlamları sınanmamış bir sürümde
// değişmiş olabilir. Belirsiz davranış ayrıcalıklı bir istemcide en kötü
// sonuçtur.
func TestVersionNegotiationFailsClosed(t *testing.T) {
	cases := []struct{ name, dMin, dMax string }{
		{"daemon bizden tamamen yeni", "1.60", "1.70"},
		{"daemon bizden tamamen eski", "1.20", "1.30"},
		{"daemon sürüm bildirmedi", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := pickVersion(tc.dMin, tc.dMax); err == nil {
				t.Errorf("örtüşme yokken %q seçildi", got)
			}
		})
	}
}

// TestVersionCompareIsNumeric, sürüm karşılaştırmasının SÖZLÜKSEL
// olmadığını doğrular.
//
// "1.9" > "1.48" sözlüksel olarak DOĞRUdur ve tam bu yüzden yanlıştır:
// sözlüksel karşılaştırma 1.9'u 1.48'den yeni sanar, uzlaşma sessizce
// yanlış sürüm seçer ve hata çok sonra ortaya çıkar.
func TestVersionCompareIsNumeric(t *testing.T) {
	if compareVersions("1.9", "1.48") >= 0 {
		t.Error("1.9, 1.48'den büyük sayıldı — sözlüksel karşılaştırma yapılıyor")
	}
	if compareVersions("1.48", "1.48") != 0 {
		t.Error("aynı sürümler eşit sayılmadı")
	}
	if compareVersions("2.0", "1.99") <= 0 {
		t.Error("ana sürüm karşılaştırması yanlış")
	}
}

// TestNegotiationHappensBeforeAnyRequest, uzlaşmanın gerçekten istek
// yoluna girdiğini doğrular.
//
// pickVersion'ı tek başına test etmek yetmez: uzlaşma çağrılmasaydı da o
// testler geçerdi. Burada sahte daemon'ın gördüğü YOL sınanıyor.
func TestNegotiationHappensBeforeAnyRequest(t *testing.T) {
	f := newFakeDocker(t)
	c := f.client(hardenedRoot(t, "rw,nosuid,nodev,relatime"))

	if err := c.ContainerCreate(context.Background(), validSpec()); err != nil {
		t.Fatal(err)
	}
	if len(f.requests) < 2 {
		t.Fatalf("%d istek gitti — uzlaşma çağrısı görünmüyor", len(f.requests))
	}
	if f.requests[0].Path != "/version" {
		t.Errorf("ilk istek %q, /version bekleniyordu", f.requests[0].Path)
	}
	// Uzlaşılan sürüm gerçekten yola giriyor mu?
	if !strings.Contains(f.requests[1].Path, "/v1.4") {
		t.Errorf("istek yolunda uzlaşılan sürüm yok: %s", f.requests[1].Path)
	}
	// İkinci çağrı yeniden uzlaşmamalı (sync.Once).
	f.requests = nil
	if err := c.ContainerCreate(context.Background(), validSpec()); err != nil {
		t.Fatal(err)
	}
	for _, r := range f.requests {
		if r.Path == "/version" {
			t.Error("her istekte yeniden uzlaşılıyor — sync.Once çalışmıyor")
		}
	}
}

// TestContainerNamesCannotCollide, iki farklı adres üçlüsünün aynı ada
// çözülemediğini doğrular.
//
// app_id ve release_id tire içerebildiği için tireyle ayırmak
// ("kadran-a-b-c") belirsizlik yaratırdı: (app "a-b", release "c") ile
// (app "a", release "b-c") aynı ada düşerdi. Belirsiz adresleme, bir
// sürümü durdururken başkasını durdurmak demektir.
func TestContainerNamesCannotCollide(t *testing.T) {
	a := containerName("a-b", "c", 0)
	b := containerName("a", "b-c", 0)
	if a == b {
		t.Errorf("iki farklı üçlü aynı ada çözüldü: %q", a)
	}
}

func TestBuildTransportErrorHidesArguments(t *testing.T) {
	c := newFakeDocker(t).client("")
	if _, err := c.negotiate(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := c.ImageBuild(ctx, BuildSpec{AppID: "blog", CommitSHA: strings.Repeat("a", 40), BuildArgs: map[string]string{"TOKEN": "private-build-value"}}, nil)
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "private-build-value") || strings.Contains(err.Error(), "buildargs") {
		t.Errorf("derleme hatası: %v", err)
	}
}
