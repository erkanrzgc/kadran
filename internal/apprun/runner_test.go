package apprun

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/vault/vaulttest"
)

var (
	appSHA    = strings.Repeat("a", 40)
	sourceSHA = strings.Repeat("b", 40)

	liveRelease = store.Release{CommitSHA: appSHA, ImageID: "sha256:canli"}
)

// fakeHost, tek işlik bir yürütücüdür; output işin yazdıklarıdır ve değeri alır.
type fakeHost struct {
	open   func(string) string
	output func(token string) string
	stderr string
	hang   bool
	// noImage: imaj budanmış, bir sonraki derlemeye kadar iş kurulamaz.
	noImage bool
	created []execclient.CreateReplicaOptions
	built   []*kadranv1.ImageBuildRequest
	calls   []string
	opts    execclient.LogOptions
}

func (f *fakeHost) EnsureNetwork(context.Context, string) (string, error) { return "net", nil }

func (f *fakeHost) ImageBuild(_ context.Context, r *kadranv1.ImageBuildRequest, _ execclient.BuildSink) (string, error) {
	f.built, f.noImage = append(f.built, r), false
	return "sha256:is", nil
}

func (f *fakeHost) CreateReplica(_ context.Context, o execclient.CreateReplicaOptions) error {
	f.calls = append(f.calls, "create")
	f.created = append(f.created, o)
	if f.noImage {
		return errors.New("no such image")
	}
	return nil
}

func (f *fakeHost) StartReplica(_ context.Context, _, name string, index uint32) error {
	o := f.created[len(f.created)-1]
	if o.Index != index || o.ReleaseID != name {
		return errors.New("başka kopya başlatıldı")
	}
	return nil
}

func (f *fakeHost) StopReplica(ctx context.Context, _, name string, index uint32, _ time.Duration) (uint32, error) {
	if index != 2 {
		return 0, errors.New("servis durduruldu")
	}
	f.calls = append(f.calls, "stop "+name)
	return 1, ctx.Err()
}

func (f *fakeHost) RemoveReplica(ctx context.Context, _, name string, index uint32) error {
	if index != 2 {
		return errors.New("servis silindi")
	}
	f.calls = append(f.calls, "remove "+name)
	return ctx.Err()
}

func (f *fakeHost) ContainerLogs(ctx context.Context, o execclient.LogOptions, sink execclient.LogSink) error {
	f.opts = o
	if f.hang {
		<-ctx.Done()
		return nil
	}
	if f.stderr != "" {
		if err := sink([]byte(f.stderr), true); err != nil {
			return err
		}
	}
	out := f.output(f.env("KADRAN_TOKEN"))
	// Docker satırları istediği yerden böler.
	for chunk := range slices.Chunk([]byte(out), 7) {
		if err := sink(chunk, false); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeHost) env(name string) string { return f.open(f.created[len(f.created)-1].Env[name]) }

func newRunner(t *testing.T, output func(token string) string) (Runner, *fakeHost) {
	t.Helper()
	id := vaulttest.NewIdentity(t)
	h := &fakeHost{output: output, open: func(s string) string { _, _, v := vaulttest.Open(t, id, s); return v }}
	return Runner{Exec: h, Sealer: vaulttest.Sealer(t, id), SourceCommit: sourceSHA, Images: new(sync.Map)}, h
}

func testApp() store.App {
	return store.App{
		ID: "blog", ContainerPort: 3000, MemoryBytes: 256 << 20, CPUMillis: 500, BlkioWeight: 300,
		Env:     map[string]string{"DATABASE_URL": "muhurlu", "KADRAN_COMMAND": "kullanicinin"},
		Volumes: []store.VolumeMount{{Name: "data", MountPath: "/data"}},
		Parts: []store.AppPart{
			{Name: "cache", Volumes: []store.VolumeMount{{Name: "disk", MountPath: "/cache"}}}, {Name: "yeni"},
		},
		PartStates: map[string]store.PartState{"cache": {CommitSHA: strings.Repeat("c", 40)}},
	}
}

func TestCommandRunsWithTheAppsSettingsAndNoDisks(t *testing.T) {
	r, h := newRunner(t, func(token string) string { return "gectim\n\n" + token + " 0\n" })
	h.stderr = "uyari\n"
	var out, errOut strings.Builder
	err := r.Command(t.Context(), testApp(), appSHA, "npm run migrate", func(b []byte, isStderr bool) error {
		if isStderr {
			errOut.Write(b)
		} else {
			out.Write(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "gectim\n\n" || errOut.String() != "uyari\n" {
		t.Errorf("çıktı %q, hata çıktısı %q", out.String(), errOut.String())
	}
	o := h.created[0]
	if len(o.Volumes) != 0 {
		t.Errorf("komuta disk bağlandı: %+v", o.Volumes)
	}
	if o.ReleaseID != "part-kadran-run" || o.CommitSHA != sourceSHA || o.ContainerPort != 3000 ||
		o.Limits != (execclient.Limits{MemoryBytes: 256 << 20, CPUMillis: 500, BlkioWeight: 300}) {
		t.Errorf("iş yanlış kuruldu: %+v", o)
	}
	if o.Env["DATABASE_URL"] != "muhurlu" || h.env("KADRAN_COMMAND") != "npm run migrate" || h.env("KADRAN_MODE") != "run" {
		t.Errorf("ortam yanlış: %v", o.Env)
	}
	b := h.built[0]
	if b.GetBuildArgs()["BASE"] != "kadran/blog:"+appSHA || b.GetSource().GetCommitSha() != sourceSHA ||
		b.GetRelease().GetReleaseId() != "part-kadran-run" || b.GetDockerfilePath() != "deploy/apprun/Dockerfile" {
		t.Errorf("imaj yanlış derlendi: %v", b)
	}
	want := []string{"stop part-kadran-run", "remove part-kadran-run", "create", "stop part-kadran-run", "remove part-kadran-run"}
	if !slices.Equal(h.calls, want) {
		t.Errorf("çağrılar %v", h.calls)
	}
	if h.opts.TailLines != 0 || !h.opts.Follow {
		t.Errorf("çıktının başı kaybolabilir: %+v", h.opts)
	}
}

func TestLegacyJobPartCollision(t *testing.T) {
	r, h := newRunner(t, func(token string) string { return token + " 0 0\n" })
	app := testApp()
	app.Parts = append(app.Parts, store.AppPart{Name: "kadran-run"})
	app.PartStates["kadran-files"] = store.PartState{Index: 1}
	if err := r.Command(t.Context(), app, appSHA, "true", func([]byte, bool) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.List(t.Context(), app, liveRelease, "", "/"); err != nil {
		t.Fatal(err)
	}
	if h.created[0].Index != 2 || h.created[1].Index != 2 || h.opts.Replica != 2 {
		t.Fatal("iş, servis kopyasıyla çakıştı")
	}
	for _, b := range h.built {
		if name := b.Release.ReleaseId; name == commandJob || name == filesJob {
			t.Errorf("servis etiketi kullanıldı: %s", name)
		}
	}
	for _, call := range h.calls {
		if _, name, _ := strings.Cut(call, " "); name == commandJob || name == filesJob {
			t.Errorf("servise dokunuldu: %s", call)
		}
	}
}

func TestCommandFailure(t *testing.T) {
	quiet := func([]byte, bool) error { return nil }
	r, _ := newRunner(t, func(token string) string { return token + " 3\n" })
	var exit ExitError
	if err := r.Command(t.Context(), testApp(), appSHA, "x", quiet); !errors.As(err, &exit) || exit.Code != 3 {
		t.Errorf("çıkış kodu taşınmadı: %v", err)
	}
	// Komutun kendi çıktısı başarıyı taklit edemez.
	for name, out := range map[string]string{
		"başka değer":         strings.Repeat("0", 48) + " 0\n",
		"satır sonu yok":      "TOKEN 0",
		"satırın ortasında":   "x TOKEN 0\n",
		"kod sayı değil":      "TOKEN tamam\n",
		"değerin yalnız başı": "TOKE",
		"hiç çıktı yok":       "",
	} {
		r, _ := newRunner(t, func(token string) string {
			return strings.Replace(strings.Replace(out, "TOKEN", token, 1), "TOKE", token[:20], 1)
		})
		if err := r.Command(t.Context(), testApp(), appSHA, "x", quiet); !errors.Is(err, errNoProof) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Sonuç geldikten sonra arka plandaki süreç yazsa da ilk sonuç geçerlidir.
	r, _ = newRunner(t, func(token string) string { return token + " 5\nsonradan\n" + token + " 0\n" })
	if err := r.Command(t.Context(), testApp(), appSHA, "x", quiet); !errors.As(err, &exit) || exit.Code != 5 {
		t.Errorf("sonraki satır sonucu değiştirdi: %v", err)
	}
	r.SourceCommit = ""
	if err := r.Command(t.Context(), testApp(), appSHA, "x", quiet); !errors.Is(err, ErrNoSource) {
		t.Errorf("sürümsüz kadrand: %v", err)
	}
}

// Sahte saat: gerçek saatte yüklü makinede süre iş kurulmadan dolabiliyordu.
func TestCommandTimeoutStillRemovesTheJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, h := newRunner(t, nil)
		h.hang = true
		quiet := func([]byte, bool) error { return nil }
		err := r.command(t.Context(), testApp(), appSHA, "x", time.Minute, quiet)
		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "did not finish in 1m0s") {
			t.Fatalf("süre aşımı: %v", err)
		}
		if want := []string{"stop part-kadran-run", "remove part-kadran-run"}; len(h.calls) < 2 || !slices.Equal(h.calls[len(h.calls)-2:], want) {
			t.Errorf("iş kaldırılmadı: %v", h.calls)
		}
	})
}

func TestOutputIsLiveWithoutLineEnd(t *testing.T) {
	var got []string
	s := splitter{token: "TT", sink: func(b []byte, _ bool) error { got = append(got, string(b)); return nil }}
	for _, part := range []string{"%10", " %20", "\nT", "ablo\n", "TT", " 4 ek", "\n"} {
		if err := s.write([]byte(part)); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"%10", " %20", "\n", "Tablo\n"}; !slices.Equal(got, want) {
		t.Errorf("aktarılan %q", got)
	}
	if s.found == nil || *s.found != "4 ek" {
		t.Errorf("sonuç %v", s.found)
	}
	// Sonuç satırı gibi başlayıp uzayan satır bellekte birikmez, aktarılır.
	got = nil
	if err := s.write([]byte("TT " + strings.Repeat("x", maxResult+1))); err != nil || len(got) != 1 {
		t.Errorf("uzun satır bekletildi: %v", err)
	}
}

func encoded(data string) string {
	return base64.StdEncoding.EncodeToString([]byte(data)) + "\n"
}

func TestListFiles(t *testing.T) {
	r, h := newRunner(t, func(token string) string {
		return "81a4 12 1700000000\n41ed 4096 1700000001\na1ff 3 1700000002\n11a4 0 1700000003\n\n" +
			encoded("b\nc\x00a\x00d\x00e\x00") + "\n" + token + " 0 7\n"
	})
	files, hidden, err := r.List(t.Context(), testApp(), liveRelease, "", "/data")
	if err != nil {
		t.Fatal(err)
	}
	want := []File{{"a", "dir", 4096, 1700000001}, {"b\nc", "file", 12, 1700000000}, {"d", "link", 3, 1700000002}, {"e", "other", 0, 1700000003}}
	if !slices.Equal(files, want) || hidden != 7 {
		t.Errorf("liste %+v, gizli %d", files, hidden)
	}
	o := h.created[0]
	if want := []execclient.VolumeMount{{VolumeName: "data", MountPath: "/data", ReadOnly: true}}; !slices.Equal(o.Volumes, want) {
		t.Errorf("diskler %+v", o.Volumes)
	}
	if _, ok := o.Env["DATABASE_URL"]; ok {
		t.Error("dosya işine uygulamanın ortamı verildi")
	}
	if h.env("KADRAN_PATH") != "/data" || h.env("KADRAN_LIMIT") != "1000" {
		t.Errorf("ortam %v", o.Env)
	}
	// Yan servis: kendi imajı ve kendi diskleri.
	if _, _, err := r.List(t.Context(), testApp(), liveRelease, "cache", "/"); err != nil {
		t.Fatal(err)
	}
	if want := []execclient.VolumeMount{{VolumeName: "cache-disk", MountPath: "/cache", ReadOnly: true}}; !slices.Equal(h.created[1].Volumes, want) {
		t.Errorf("servis diskleri %+v", h.created[1].Volumes)
	}
	if got := h.built[1].GetBuildArgs()["BASE"]; got != "kadran/blog:part-cache-"+strings.Repeat("c", 40) {
		t.Errorf("servis imajı %s", got)
	}
	for part, code := range map[string]codes.Code{"yok": codes.NotFound, "yeni": codes.FailedPrecondition} {
		if _, _, err := r.List(t.Context(), testApp(), liveRelease, part, "/"); status.Code(err) != code {
			t.Errorf("servis %s: %v", part, err)
		}
	}
}

// İmajı her bakışta yeniden derletmek depoyu her seferinde GitHub'dan okutur.
func TestListFilesReusesTheImageOfTheSameRelease(t *testing.T) {
	r, h := newRunner(t, func(token string) string { return "\n\n" + token + " 0 0\n" })
	list := func(rel store.Release, part string, builds int) {
		t.Helper()
		if _, _, err := r.List(t.Context(), testApp(), rel, part, "/"); err != nil || len(h.built) != builds {
			t.Errorf("%d derleme, %d bekleniyordu; hata %v", len(h.built), builds, err)
		}
	}
	list(liveRelease, "", 1)
	list(liveRelease, "", 1)
	// Aynı commit yeniden derlenmiş olabilir; yan servisin imajı da başkadır.
	list(store.Release{CommitSHA: appSHA, ImageID: "sha256:yeni"}, "", 2)
	list(liveRelease, "cache", 3)
	list(liveRelease, "cache", 3)
	h.noImage = true
	list(liveRelease, "cache", 4)
}

func TestListEmptyAndChangedFolder(t *testing.T) {
	r, h := newRunner(t, func(token string) string { return "\n" + token + " 0 0\n" })
	if files, _, err := r.List(t.Context(), testApp(), liveRelease, "", "/bos"); err != nil || len(files) != 0 {
		t.Errorf("boş dizin: %v %v", files, err)
	}
	h.output = func(token string) string {
		return "81a4 12 1700000000\n\n" + encoded("a\x00b\x00") + "\n" + token + " 0 0\n"
	}
	if _, _, err := r.List(t.Context(), testApp(), liveRelease, "", "/x"); status.Code(err) != codes.Aborted {
		t.Errorf("adlar ve satırlar kayık: %v", err)
	}
}

func TestReadFile(t *testing.T) {
	content := strings.Repeat("içerik\x00", 900)
	sum := sha256.Sum256([]byte(content))
	r, h := newRunner(t, func(token string) string {
		return encoded(content) + "\n" + token + " 0 " + hex.EncodeToString(sum[:]) + "\n"
	})
	data, got, err := r.Read(t.Context(), testApp(), liveRelease, "", "/data/a")
	if err != nil || !bytes.Equal(data, []byte(content)) || got != hex.EncodeToString(sum[:]) {
		t.Fatalf("dosya bozuk geldi: %d bayt, %v", len(data), err)
	}
	h.output = func(token string) string {
		return encoded(content[1:]) + "\n" + token + " 0 " + hex.EncodeToString(sum[:]) + "\n"
	}
	if _, _, err := r.Read(t.Context(), testApp(), liveRelease, "", "/data/a"); err == nil || !strings.Contains(err.Error(), "did not arrive whole") {
		t.Errorf("eksik dosya kabul edildi: %v", err)
	}
	h.output = func(token string) string { return strings.Repeat("A", maxJobOutput+1) + "\n" + token + " 0 x\n" }
	if _, _, err := r.Read(t.Context(), testApp(), liveRelease, "", "/data/a"); err == nil || !strings.Contains(err.Error(), "wrote too much") {
		t.Errorf("sınırsız çıktı biriktirildi: %v", err)
	}
	for code, want := range fileErrors {
		h.output = func(token string) string { return fmt.Sprintf("\n%s %d\n", token, code) }
		if _, _, err := r.Read(t.Context(), testApp(), liveRelease, "", "/data/a"); !errors.Is(err, want) {
			t.Errorf("kod %d: %v", code, err)
		}
	}
}

func TestCheckPath(t *testing.T) {
	for _, bad := range []string{"", "data", "/data/../etc", "/..", "/a\x00b", "/" + strings.Repeat("a", maxPath)} {
		r, h := newRunner(t, nil)
		if _, _, err := r.List(t.Context(), testApp(), liveRelease, "", bad); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%.20q kabul edildi: %v", bad, err)
		}
		if len(h.built) != 0 {
			t.Errorf("%.20q için iş başladı", bad)
		}
	}
	for _, good := range []string{"/", "/data/..a", "/data/a..b/", "/data/sat\nir"} {
		if err := CheckPath(good); err != nil {
			t.Errorf("%q reddedildi: %v", good, err)
		}
	}
}
