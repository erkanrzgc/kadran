package exec

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/audit"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// fakeStream, akış uçlarını test etmek için asgari bir sunucu akışı.
//
// grpc.ServerStream gömülü ve NIL: yalnızca Context ve Send çağrılıyor.
// Başka bir metoda dokunan bir değişiklik burada panikler ve bu iyidir —
// sessizce farklı bir şey test etmektense gürültülü kırılsın.
type fakeStream[T any] struct {
	grpc.ServerStream
	ctx  context.Context
	sent []*T
	// fail, dolu ise Send bu hatayı döndürür (istemcinin kopması).
	fail error
}

func (f *fakeStream[T]) Context() context.Context { return f.ctx }

func (f *fakeStream[T]) Send(m *T) error {
	if f.fail != nil {
		return f.fail
	}
	f.sent = append(f.sent, m)
	return nil
}

func newBuildStream() *fakeStream[kadranv1.ImageBuildResponse] {
	return &fakeStream[kadranv1.ImageBuildResponse]{ctx: context.Background()}
}

func newLogStream() *fakeStream[kadranv1.ContainerLogsResponse] {
	return &fakeStream[kadranv1.ContainerLogsResponse]{ctx: context.Background()}
}

const testSHA = "7fd1a60b01f91b314f59955a4e4d4e80d8edf11d"

func validGitSource() *kadranv1.GitSource {
	return &kadranv1.GitSource{
		Host:      "github.com",
		Owner:     "octocat",
		Repo:      "Hello-World",
		CommitSha: testSHA,
	}
}

func validBuildRequest() *kadranv1.ImageBuildRequest {
	return &kadranv1.ImageBuildRequest{
		Release: &kadranv1.ReleaseRef{AppId: "blog", ReleaseId: "r1"},
		Source:  validGitSource(),
	}
}

// TestValidBuildRequestIsAccepted, POZİTİF KONTROLDÜR.
//
// Aşağıdaki reddetme testlerinin hepsi, her şeyi reddeden bir
// doğrulayıcıyla da geçerdi. Bu test onu reddediyor.
func TestValidBuildRequestIsAccepted(t *testing.T) {
	if err := validateImageBuild(validBuildRequest(), []string{"github.com"}, nil); err != nil {
		t.Fatalf("geçerli istek reddedildi: %v", err)
	}
}

// TestGitHostWhitelistIsEnforced, beyaz listenin gerçekten uygulandığını
// doğrular. Liste executor'ın bayrağından gelir; ele geçirilmiş bir
// kadrand ona ekleme yapamamalı.
func TestGitHostWhitelistIsEnforced(t *testing.T) {
	src := validGitSource()
	src.Host = "evil.example.com"

	if err := validateGitSource(src, []string{"github.com"}, nil); err == nil {
		t.Error("beyaz listede olmayan host kabul edildi")
	}

	// Aynı istek, host izinliyken geçmeli — yoksa test host'u değil
	// başka bir şeyi ölçüyor olurdu.
	if err := validateGitSource(src, []string{"github.com", "evil.example.com"}, nil); err != nil {
		t.Errorf("izinli host reddedildi: %v", err)
	}
}

// TestEmptyWhitelistDoesNotMeanAllowAll, boş listenin "kısıt yok" olarak
// yorumlanmadığını doğrular.
//
// NewServer boş listeyi varsayılana çevirir. Bunu yapmasaydı, bir
// yapılandırma hatası sessizce güvenlik açığına dönerdi.
func TestEmptyWhitelistDoesNotMeanAllowAll(t *testing.T) {
	srv, err := NewServer(ServerOptions{Journal: &Journal{}, Vault: testVaultIdentity})
	if err != nil {
		t.Fatal(err)
	}
	if len(srv.allowedGitHosts) == 0 {
		t.Fatal("boş beyaz liste boş kaldı — her host kabul edilirdi")
	}

	src := validGitSource()
	src.Host = "evil.example.com"
	if err := validateGitSource(src, srv.allowedGitHosts, nil); err == nil {
		t.Error("varsayılan yapılandırmada rastgele host kabul edildi")
	}
}

// TestHostRejectsURLSyntax, host alanının bir URL parçası olamayacağını
// doğrular.
//
// Buradaki her girdi, serbest bir URL alanı olsaydı gerçek bir saldırı
// olurdu: ext:: komut çalıştırır, ssh:// executor'ın anahtarlarını
// kullanır, user:token@ kimlik bilgisini provenance'a sızdırır.
func TestHostRejectsURLSyntax(t *testing.T) {
	bad := []string{
		"ext::sh -c 'id'",
		"https://github.com",
		"ssh://git@github.com",
		"git://github.com",
		"github.com:22",
		"user:token@github.com",
		"github.com/evil",
		"github.com/../etc",
		"-oProxyCommand=id",
		"localhost",            // tek etiket, nokta yok
		"192.168.1.1",          // beyaz listede olmadığı için de düşer
		"github.com\nevil.com", // satır sonu enjeksiyonu
		"github.com evil.com",  // boşluk
		"GitHub.com",           // büyük harf — normalize edilmiyor, reddediliyor
		"",
	}
	for _, h := range bad {
		src := validGitSource()
		src.Host = h
		if err := validateGitSource(src, []string{"github.com"}, nil); err == nil {
			t.Errorf("geçersiz host kabul edildi: %q", h)
		}
	}
}

// TestOwnerRepoRejectPathInjection, yol bileşenlerinin ek segment
// enjekte edemeyeceğini doğrular.
func TestOwnerRepoRejectPathInjection(t *testing.T) {
	bad := []string{
		"..", ".", "a/b", "../etc", "a\\b", "a:b", "a b", "",
		"-repo", ".hidden", "a#frag", "a?q=1", strings.Repeat("a", 101),
	}
	for _, v := range bad {
		src := validGitSource()
		src.Owner = v
		if err := validateGitSource(src, []string{"github.com"}, nil); err == nil {
			t.Errorf("geçersiz owner kabul edildi: %q", v)
		}
		src = validGitSource()
		src.Repo = v
		if err := validateGitSource(src, []string{"github.com"}, nil); err == nil {
			t.Errorf("geçersiz repo kabul edildi: %q", v)
		}
	}
}

// TestCommitSHAMustBeFullHex, referansın tam 40 haneli hex olmasını
// doğrular.
//
// ── Bu test neyi kapatıyor? ──
//
// CVE-2026-33748: BuildKit'in git fragment'i `<ref>:<subdir>` biçiminde
// ayrıştırılıyor ve subdir bileşeni depo kökünün dışına erişebiliyordu.
// Referans 40 haneli hex olmak ZORUNDAYSA iki nokta üst üste temsil
// edilemez, dolayısıyla subdir bileşeni oluşturulamaz.
//
// Ayrıca dal adı reddedilir: dal hareket eder, geri alma (§2.1)
// tekrarlanabilirliğe dayanır.
func TestCommitSHAMustBeFullHex(t *testing.T) {
	bad := []string{
		"main", "HEAD", "v1.2.3", "refs/heads/main",
		"7fd1a60",                    // kısa sha
		testSHA + "0",                // 41 hane
		testSHA[:39],                 // 39 hane
		strings.ToUpper(testSHA),     // büyük harf
		testSHA + ":etc/passwd",      // subdir bileşeni — CVE-2026-33748
		testSHA + ":../../../../etc", //
		testSHA + "#" + testSHA,      // ikinci fragment
		"main:/etc",                  //
		"",
	}
	for _, sha := range bad {
		src := validGitSource()
		src.CommitSha = sha
		if err := validateGitSource(src, []string{"github.com"}, nil); err == nil {
			t.Errorf("geçersiz commit_sha kabul edildi: %q", sha)
		}
	}
}

// TestBuildContextURLCannotBePoisoned, kurulan URL'in doğrulanmış
// girdilerden beklenen biçimde çıktığını ve tehlikeli sözdizimi
// içermediğini doğrular.
func TestBuildContextURLCannotBePoisoned(t *testing.T) {
	got := BuildContextURL(validGitSource())
	want := "https://github.com/octocat/Hello-World.git#" + testSHA

	if got != want {
		t.Fatalf("URL beklenenden farklı:\n  gelen:    %s\n  beklenen: %s", got, want)
	}
	if !strings.HasPrefix(got, "https://") {
		t.Error("URL https ile başlamıyor")
	}
	// Fragment'te yalnızca bir tane olmalı ve içinde iki nokta olmamalı.
	_, frag, _ := strings.Cut(got, "#")
	if strings.ContainsAny(frag, ":#/") {
		t.Errorf("fragment tehlikeli karakter taşıyor: %q", frag)
	}
}

// ImageTag'in testi BURADA DEĞİL, dockerdrv paketindedir — tanımı da
// oradadır. Etiketi kuran tek bir yer var; testi de tek yerde duruyor.

// TestDockerfilePathStaysInsideRepo, Dockerfile yolunun depo kökünden
// çıkamayacağını doğrular.
func TestDockerfilePathStaysInsideRepo(t *testing.T) {
	bad := []string{
		"/etc/passwd", "../Dockerfile", "../../x", "a/../../b",
		"./Dockerfile", "a//b", "a/", ".", `C:\evil`, `a\b`,
	}
	for _, p := range bad {
		if err := validateDockerfilePath(p); err == nil {
			t.Errorf("geçersiz dockerfile_path kabul edildi: %q", p)
		}
	}

	good := []string{"", "Dockerfile", "docker/prod.Dockerfile", "a/b/c/Dockerfile"}
	for _, p := range good {
		if err := validateDockerfilePath(p); err != nil {
			t.Errorf("geçerli dockerfile_path reddedildi: %q (%v)", p, err)
		}
	}
}

// TestImageBuildHandlerValidatesFirst, handler'ın doğrulamayı GERÇEKTEN
// çağırdığını doğrular.
//
// Yukarıdaki testlerin tamamı doğrulayıcıları DOĞRUDAN çağırıyor;
// hiçbiri handler'ın onları çağırdığını kanıtlamaz. Doğrulamayı hiç
// çağırmayan bir handler bu dosyayı olduğu gibi geçirirdi.
//
// Ayırt edici sinyal iki kodun FARKLI olması: bozuk istek
// InvalidArgument almalı, geçerli istek ALMAMALI. Geçerli istek burada
// yine de başarısız olur (Docker soketi kasten ulaşılamaz) ama başka bir
// kodla — doğrulamanın çağrıldığını gösteren şey bu fark.
func TestImageBuildHandlerValidatesFirst(t *testing.T) {
	srv := newTestServer(t)

	bad := validBuildRequest()
	bad.Source.CommitSha = "main" // dal adı — reddedilmeli

	if got := status.Code(srv.ImageBuild(bad, newBuildStream())); got != codes.InvalidArgument {
		t.Errorf("bozuk istek %q döndü, InvalidArgument bekleniyordu — "+
			"handler doğrulamayı çağırmıyor olabilir", got)
	}

	if got := status.Code(srv.ImageBuild(validBuildRequest(), newBuildStream())); got == codes.InvalidArgument {
		t.Error("geçerli istek InvalidArgument döndü — doğrulama fazla reddediyor")
	}
}

// TestImageBuildWritesAuditWithoutBuildArgValues, derleme kaydının
// zincire girdiğini VE argüman değerlerinin girmediğini doğrular.
//
// Zincir ekle-sadece'dir: bir kez yazılan sır geri alınamaz (silmek
// zinciri koparır). Ölçüldü ki derleme argümanları imaj geçmişinde zaten
// düz metin görünüyor — o sızıntıyı bir de denetim zincirine kopyalamanın
// anlamı yok.
func TestImageBuildWritesAuditWithoutBuildArgValues(t *testing.T) {
	srv := newTestServer(t)
	req := validBuildRequest()
	req.BuildArgs = map[string]string{"NPM_TOKEN": "cok-gizli-deger-42"}

	// Docker ulaşılamaz olduğu için işlem başarısız olacak; ölçtüğümüz şey
	// KAYDIN yazılıp yazılmadığı ve İÇİNDE NE OLDUĞU.
	_ = srv.ImageBuild(req, newBuildStream())

	records, err := srv.journal.Read(0, 100)
	if err != nil {
		t.Fatalf("günlük okunamadı: %v", err)
	}
	if len(records) == 0 {
		t.Fatal("derleme denetim zincirine hiç yazılmadı")
	}
	last := records[len(records)-1]
	if last.Action != "image.build" {
		t.Errorf("eylem %q, image.build bekleniyordu", last.Action)
	}
	if strings.Contains(last.ParamsJSON, "cok-gizli-deger-42") {
		t.Errorf("derleme argümanının DEĞERİ zincire yazıldı: %s", last.ParamsJSON)
	}
	// Anahtar adı kalmalı: hangi argümanın verildiği denetlenebilir olmalı.
	if !strings.Contains(last.ParamsJSON, "NPM_TOKEN") {
		t.Errorf("argüman adı kayda girmedi: %s", last.ParamsJSON)
	}
	// Kaynak üçlüsü kaydın asıl bilgisi.
	if !strings.Contains(last.ParamsJSON, testSHA) {
		t.Errorf("commit_sha kayda girmedi: %s", last.ParamsJSON)
	}
}

// TestImageBuildRecordsDeniedRequests, reddedilen derlemenin de zincire
// girdiğini doğrular — reddetme, güvenlik modelinin devreye girdiği andır.
func TestImageBuildRecordsDeniedRequests(t *testing.T) {
	srv := newTestServer(t)
	bad := validBuildRequest()
	bad.Source.Host = "kotu-sunucu.example.com" // beyaz listede değil

	_ = srv.ImageBuild(bad, newBuildStream())

	records, err := srv.journal.Read(0, 100)
	if err != nil {
		t.Fatalf("günlük okunamadı: %v", err)
	}
	if len(records) == 0 {
		t.Fatal("reddedilen derleme kaydedilmedi — beyaz listeyi zorlama denemesi görünmez olurdu")
	}
	if got := records[len(records)-1].Outcome; got != audit.OutcomeDenied {
		t.Errorf("sonuç %q, DENIED bekleniyordu", got)
	}
}

// ── Depo beyaz listesi ───────────────────────────────────────────────

// TestRepoAllowlistBlocksTheCredentialFromReachingOtherRepos, hostta
// duran git kimlik bilgisinin ERİŞİMİNİN sınırlandığını doğrular.
//
// ── Kapatılan saldırı ───────────────────────────────────────────────
//
// Özel depo derlemek için hostta bir git kimlik bilgisi duruyor ve
// dockerd onu kullanıyor. Beyaz liste olmasaydı, ImageBuild çağırabilen
// biri owner/repo'yu KURBANIN özel deposuna çevirebilirdi.
//
// Kurban deposunda Dockerfile OLMASI GEREKMEZ: `dockerfile_path` de
// istekten geliyor ve derleme çıktısı istemciye AYNEN akıyor. Yani
// kaynak, hiçbir konteyner çalışmadan sızardı.
func TestRepoAllowlistBlocksTheCredentialFromReachingOtherRepos(t *testing.T) {
	allowed := []string{"erkanrzgc/portfolio", "erkanrzgc/retain-io"}

	src := &kadranv1.GitSource{
		Host:      "github.com",
		Owner:     "baskasi",
		Repo:      "ozel-depo",
		CommitSha: strings.Repeat("a", 40),
	}
	err := validateGitSource(src, []string{"github.com"}, allowed)
	if err == nil {
		t.Fatal("beyaz listede olmayan depo kabul edildi — kimlik bilgisi sınırsız")
	}
	if !strings.Contains(err.Error(), "not on the allowlist") {
		t.Errorf("hata sebebi açık değil: %v", err)
	}

	// İzin verilen depo GEÇMELİ; aksi hâlde test hiçbir şey kanıtlamaz,
	// yalnızca "her şey reddediliyor" der.
	src.Owner, src.Repo = "erkanrzgc", "portfolio"
	if err := validateGitSource(src, []string{"github.com"}, allowed); err != nil {
		t.Fatalf("izin verilen depo reddedildi: %v", err)
	}
}

// TestRepoAllowlistIgnoresLetterCase, kısıtın harf değiştirerek
// atlanamadığını doğrular.
//
// GitHub ve GitLab owner/repo adlarında harf ayrımı yapmıyor: `Owner/Repo`
// ile `owner/repo` AYNI depodur. Karşılaştırma harfe duyarlı olsaydı,
// beyaz listedeki `erkanrzgc/portfolio` girdisi `ErkanRzgc/Portfolio`
// isteğini engellemez ve kısıt tek harfle aşılırdı.
func TestRepoAllowlistIgnoresLetterCase(t *testing.T) {
	allowed := []string{"erkanrzgc/portfolio"}

	for _, tc := range []struct{ owner, repo string }{
		{"ErkanRzgc", "Portfolio"},
		{"ERKANRZGC", "PORTFOLIO"},
		{"erkanrzgc", "PortFolio"},
	} {
		if !repoAllowed("github.com", tc.owner, tc.repo, allowed) {
			t.Errorf("%s/%s reddedildi — aynı depo", tc.owner, tc.repo)
		}
	}
}

// Aynı ad başka sitede bir yabancının olabilir: sitesi yazılmamış girdi yalnız
// GitHub deposuna uyar (K-215).
func TestRepoAllowlistKeepsHostsApart(t *testing.T) {
	for _, tc := range []struct {
		host, entry string
		want        bool
	}{
		{"github.com", "ben/app", true},
		{"gitlab.com", "ben/app", false},
		{"gitlab.com", "gitlab.com/ben/app", true},
		{"gitlab.com", "GitLab.com/Ben/App", true},
		{"github.com", "gitlab.com/ben/app", false},
		{"git.example.com", "ben/app", false},
	} {
		if got := repoAllowed(tc.host, "ben", "app", []string{tc.entry}); got != tc.want {
			t.Errorf("%s, entry %q: allowed=%v, want %v", tc.host, tc.entry, got, tc.want)
		}
	}
}

// TestMalformedAllowlistEntryFailsClosed, bozuk bir girdinin FAZLA izin
// vermediğini doğrular.
//
// Yazım hatası olan bir girdi hiçbir depoyla eşleşmemeli. Ters yön
// (bozuk girdinin her şeye izin vermesi) sessizce kapanmış bir kısıt
// demekti — hiç olmayan bir kısıttan daha kötüsü, VAR SANILAN bir
// kısıttır.
func TestMalformedAllowlistEntryFailsClosed(t *testing.T) {
	for _, bozuk := range []string{"eğik-çizgi-yok", "/repo", "owner/", "", "  "} {
		if repoAllowed("github.com", "erkanrzgc", "portfolio", []string{bozuk}) {
			t.Errorf("bozuk girdi %q her şeye izin verdi", bozuk)
		}
	}
}

// TestEmptyAllowlistMeansNoRestriction, boş listenin kısıt uygulamadığını
// doğrular.
//
// Bu, hostta git kimlik bilgisi YOKKEN doğru davranış: herkese açık
// depolar zaten herkese açık ve kısıt kimseyi korumaz. Kimlik bilgisi
// varken tehlikeli olurdu — o birleşimi kurulum betiği engelliyor.
func TestEmptyAllowlistMeansNoRestriction(t *testing.T) {
	if !repoAllowed("github.com", "herhangi", "depo", nil) {
		t.Error("boş liste kısıt uyguladı")
	}
	if !repoAllowed("github.com", "herhangi", "depo", []string{}) {
		t.Error("boş dilim kısıt uyguladı")
	}
}
