package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/apprun"
	"github.com/erkanrzgc/kadran/internal/catalog"
	"github.com/erkanrzgc/kadran/internal/deploy"
	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// fakeJobs, çalıştırılan işleri sırayla yazar; rollouts, o ana kadarki rollout
// çağrılarının sayısını verir.
type fakeJobs struct {
	rollout     *fakeRollout
	fail        map[string]error
	ran         []string
	postBounded bool
	onPost      func(context.Context) error
	files       []apprun.File
	data        []byte
	err         error
}

func (f *fakeJobs) Command(ctx context.Context, app store.App, commit, command string, output execclient.LogSink) error {
	f.ran = append(f.ran, fmt.Sprintf("%s %s@%s after %d", command, app.ID, commit[:4], len(f.rollout.calls)))
	if command == "sonra" {
		deadline, ok := ctx.Deadline()
		f.postBounded = ctx.Err() == nil && ok && time.Until(deadline) <= apprun.CommandTimeout
		if f.onPost != nil {
			return f.onPost(ctx)
		}
	}
	if err := output([]byte("çıktı "+command+"\n"), false); err != nil {
		return err
	}
	return f.fail[command]
}

func (f *fakeJobs) List(_ context.Context, app store.App, rel store.Release, part, path string) ([]apprun.File, uint32, error) {
	f.ran = append(f.ran, "list "+app.ID+"@"+rel.CommitSHA[:4]+" "+part+path)
	return f.files, 3, f.err
}

func (f *fakeJobs) Read(_ context.Context, app store.App, rel store.Release, part, path string) ([]byte, string, error) {
	f.ran = append(f.ran, "read "+app.ID+"@"+rel.CommitSHA[:4]+" "+part+path)
	return f.data, "ozet", f.err
}

func newJobServer(t *testing.T) (*Server, *store.Store, *fakeJobs) {
	t.Helper()
	srv, db := newDeployServer(t, &fakeExec{})
	roll := &fakeRollout{activations: db}
	jobs := &fakeJobs{rollout: roll, fail: map[string]error{}}
	srv.rollout, srv.jobs = roll, jobs
	spec := testSpec()
	spec.PreDeploy, spec.PostDeploy = "once", "sonra"
	mustCreateApp(t, srv, spec)
	return srv, db, jobs
}

func deployBlog(srv *Server) (*deployStream, error) {
	st := newDeployStream(context.Background())
	return st, srv.Deploy(&kadranv1.DeployRequest{AppId: "blog", CommitSha: apiSHA}, st)
}

func TestDeployCommandsRunAroundTheSwitch(t *testing.T) {
	srv, _, jobs := newJobServer(t)
	st, err := deployBlog(srv)
	if err != nil || st.succeeded() == nil {
		t.Fatal(err)
	}
	if want := []string{"once blog@0123 after 0", "sonra blog@0123 after 1"}; !slices.Equal(jobs.ran, want) {
		t.Errorf("sıra %q", jobs.ran)
	}
	for _, want := range []string{"Running the pre-deploy command", "çıktı once", "Running the post-deploy command", "çıktı sonra"} {
		if !strings.Contains(st.outputs(), want) {
			t.Errorf("akışta %q yok: %s", want, st.outputs())
		}
	}
}

func TestFailedPreDeployLeavesTheOldReleaseServing(t *testing.T) {
	srv, db, jobs := newJobServer(t)
	old := deployN(t, srv, 1)[0]
	jobs.ran = nil
	jobs.rollout.calls = nil
	jobs.fail["once"] = apprun.ExitError{Code: 7}
	st, err := deployBlog(srv)
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "was not started because its pre-deploy command failed") || !strings.Contains(err.Error(), "code 7") {
		t.Errorf("hata %v", err)
	}
	if len(jobs.rollout.calls) != 0 || len(jobs.ran) != 1 || st.succeeded() != nil {
		t.Errorf("dağıtım sürdü: %v %v", jobs.rollout.calls, jobs.ran)
	}
	if live, err := db.ActiveDeployment(t.Context(), "blog"); err != nil || live.ReleaseID != old {
		t.Errorf("eski sürüm yayında kalmadı: %q %v", live.ReleaseID, err)
	}
	rel, err := db.GetRelease(t.Context(), "blog", "r2")
	if err != nil || rel.Status != store.ReleaseBuilt || !strings.Contains(rel.Detail, "pre-deploy command failed") {
		t.Errorf("sürüm kaydı %+v, %v", rel, err)
	}
}

type afterActivation struct {
	*fakeRollout
	after func() error
}

func (r afterActivation) Run(ctx context.Context, app store.App, rel store.Release) error {
	if err := r.fakeRollout.Run(ctx, app, rel); err != nil {
		return err
	}
	return r.after()
}

func TestPostDeploySurvivesLiveFailures(t *testing.T) {
	for _, reason := range []string{"drain", "retired", "disconnect", "output"} {
		t.Run(reason, func(t *testing.T) {
			s, db, jobs := newJobServer(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			stream := newDeployStream(ctx)
			failure := errors.New("failure: " + reason)
			if reason == "retired" {
				if err := db.SetPartStates(ctx, "blog", map[string]store.PartState{"mysql": {CommitSHA: apiSHA, Hash: "old"}}); err != nil {
					t.Fatal(err)
				}
			}
			s.rollout = afterActivation{jobs.rollout, func() error {
				switch reason {
				case "drain":
					return deploy.DrainError{AppID: "blog", Err: failure}
				case "retired":
					fe, ok := s.exec.(*fakeExec)
					if !ok {
						t.Fatal("sahte yürütücü bekleniyordu")
					}
					fe.listErr = failure
				case "disconnect":
					cancel()
					stream.failFrom, stream.sendErr = len(stream.sent), failure
				case "output":
					stream.failFrom, stream.sendErr = len(stream.sent)+1, failure
				}
				return nil
			}}
			err := s.Deploy(&kadranv1.DeployRequest{AppId: "blog", CommitSha: apiSHA}, stream)
			if !errors.Is(err, failure) || stream.succeeded() != nil {
				t.Errorf("asıl hata korunmadı: %v", err)
			}
			if !jobs.postBounded || !slices.Equal(jobs.ran, []string{"once blog@0123 after 0", "sonra blog@0123 after 1"}) {
				t.Errorf("bağımsız ve süreli komut bekleniyordu: %q", jobs.ran)
			}
			if rel, err := db.GetRelease(t.Context(), "blog", "r1"); err != nil || rel.Detail != "" {
				t.Errorf("komut hatası olmamalı: %q %v", rel.Detail, err)
			}
		})
	}
}

func TestPostDeployStopsOnDaemonShutdown(t *testing.T) {
	s, db, jobs := newJobServer(t)
	daemon, shutdown := context.WithCancel(t.Context())
	defer shutdown()
	s.CancelPostDeployOn(daemon)
	client, disconnect := context.WithCancel(t.Context())
	defer disconnect()
	jobs.onPost = func(ctx context.Context) error {
		disconnect()
		if ctx.Err() != nil || !jobs.postBounded {
			t.Fatal("komut istemciden bağımsız ve süreli olmalı")
		}
		shutdown()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
			t.Fatal("kadrand kapanırken komut iptal edilmedi")
			return nil
		}
	}
	if err := s.Deploy(&kadranv1.DeployRequest{AppId: "blog", CommitSha: apiSHA}, newDeployStream(client)); err == nil {
		t.Fatal("yarım kalan komut başarılı sayıldı")
	}
	rel, err := db.GetRelease(t.Context(), "blog", "r1")
	if err != nil || rel.Status != store.ReleaseBuilt || !strings.Contains(rel.Detail, "post-deploy command did not finish") {
		t.Fatalf("kapanışta kesilen komut kaydedilmedi: %q %v", rel.Detail, err)
	}
}

func TestSkippedPostDeployIsRecorded(t *testing.T) {
	for _, reason := range []string{"proxy", "jobs"} {
		t.Run(reason, func(t *testing.T) {
			s, db, jobs := newJobServer(t)
			s.rollout = afterActivation{jobs.rollout, func() error {
				if reason == "proxy" {
					return deploy.ProxyError{Err: errors.New("proxy unavailable")}
				}
				s.jobs = nil
				return nil
			}}
			if _, err := deployBlog(s); err == nil || len(jobs.ran) != 1 {
				t.Fatal(err, jobs.ran)
			}
			rel, err := db.GetRelease(t.Context(), "blog", "r1")
			if err != nil || !strings.Contains(rel.Detail, "post-deploy") {
				t.Fatalf("atlanmış komut kayıtsız: %q %v", rel.Detail, err)
			}
		})
	}
}

func TestFailedPostDeployDoesNotRollBack(t *testing.T) {
	srv, db, jobs := newJobServer(t)
	jobs.fail["sonra"] = apprun.ExitError{Code: 2}
	st, err := deployBlog(srv)
	if err == nil || !strings.Contains(err.Error(), "IS live") || st.succeeded() == nil {
		t.Errorf("hata %v, başarı karesi %v", err, st.succeeded())
	}
	live, err := db.ActiveDeployment(t.Context(), "blog")
	if err != nil || live.ReleaseID != "r1" || len(jobs.rollout.rollbackCalls) != 0 {
		t.Errorf("sürüm geri alındı: %+v %v", live, err)
	}
	rel, err := db.GetRelease(t.Context(), "blog", "r1")
	if err != nil || !strings.Contains(rel.Detail, "post-deploy command failed") {
		t.Errorf("sürüm kaydı %+v, %v", rel, err)
	}
}

func TestAutoDeployNamesTheFailedCommand(t *testing.T) {
	for command, want := range map[string]string{"once": "pre_deploy_failed", "sonra": "post_deploy_failed"} {
		s, g := autoServer(t, okBuild(), "blog")
		roll := &fakeRollout{activations: s.store}
		s.rollout, s.jobs = roll, &fakeJobs{rollout: roll, fail: map[string]error{command: errors.New("x")}}
		if _, err := s.UpdateApp(t.Context(), &kadranv1.UpdateAppRequest{AppId: "blog", PreDeploy: proto.String("once"), PostDeploy: proto.String("sonra")}); err != nil {
			t.Fatal(err)
		}
		g.sha = strings.Repeat("f", 40)
		s.AutoDeployLoop().Pass(t.Context())
		if a := autoState(t, s); a.GetOutcome() != want {
			t.Errorf("%s: %v", command, a)
		}
	}
}

func TestDeployCommandsAreSavedAndNeverAudited(t *testing.T) {
	srv, db, _ := newJobServer(t)
	resp, err := srv.UpdateApp(t.Context(), &kadranv1.UpdateAppRequest{AppId: "blog", PreDeploy: proto.String("curl -H cok-gizli"), PostDeploy: proto.String("")})
	if err != nil {
		t.Fatal(err)
	}
	spec := resp.GetApp().GetSpec()
	if spec.GetPreDeploy() != "curl -H cok-gizli" || spec.GetPostDeploy() != "" {
		t.Errorf("kayıt %q %q", spec.GetPreDeploy(), spec.GetPostDeploy())
	}
	// Dokunulmayan alan kalır.
	resp, err = srv.UpdateApp(t.Context(), &kadranv1.UpdateAppRequest{AppId: "blog", HealthPath: proto.String("/")})
	if err != nil || resp.GetApp().GetSpec().GetPreDeploy() != "curl -H cok-gizli" {
		t.Errorf("dokunulmayan komut değişti: %v %v", resp, err)
	}
	all := fmt.Sprint(auditActions(t, db))
	if strings.Contains(all, "cok-gizli") || !strings.Contains(all, `"pre_deploy":"set"`) || !strings.Contains(all, `"post_deploy":"removed"`) {
		t.Errorf("denetim: %s", all)
	}
}

func TestDeployCommandEnvironmentBudget(t *testing.T) {
	spec := testSpec()
	spec.Env = map[string]string{}
	for i := range maxEnvEntries {
		spec.Env[fmt.Sprintf("KEY%d", i)] = "x"
	}
	if err := validateAppSpec(spec); err != nil {
		t.Fatal(err)
	}
	for n := 200; n >= 197; n-- {
		for _, c := range [][2]string{{"pre", ""}, {"", "post"}} {
			spec.PreDeploy, spec.PostDeploy = c[0], c[1]
			err := validateAppSpec(spec)
			if n > 197 && (err == nil || !strings.Contains(err.Error(), "env")) || n == 197 && err != nil {
				t.Errorf("%d değişken: %v", n, err)
			}
		}
		delete(spec.Env, fmt.Sprintf("KEY%d", n-1))
	}
	spec.Env = map[string]string{"BIG": strings.Repeat("x", maxEnvBytes-5)}
	if err := validateAppSpec(spec); err == nil || !strings.Contains(err.Error(), "env") {
		t.Errorf("komutun bayt sınırı: %v", err)
	}
}

func TestDeployCommandValidation(t *testing.T) {
	for _, bad := range []string{"a\nb", "a\x00b", "a\xffb", "  ", strings.Repeat("a", maxDeployCommand+1)} {
		spec := testSpec()
		spec.PostDeploy = bad
		if validateAppSpec(spec) == nil {
			t.Errorf("%.10q kabul edildi", bad)
		}
	}
	spec := testSpec()
	spec.PreDeploy = strings.Repeat("a", maxDeployCommand)
	if err := validateAppSpec(spec); err != nil {
		t.Error(err)
	}
	spec.GitHost, spec.GitOwner, spec.GitRepo, spec.GitBranch = catalog.GitHost, catalog.GitOwner, catalog.GitRepo, catalog.GitBranch
	if err := validateAppSpec(spec); err == nil || !strings.Contains(err.Error(), "store") {
		t.Errorf("mağaza uygulaması: %v", err)
	}
}

type fileStream struct {
	grpc.ServerStream
	sent []*kadranv1.ReadAppFileResponse
}

func (*fileStream) Context() context.Context { return context.Background() }
func (s *fileStream) Send(m *kadranv1.ReadAppFileResponse) error {
	s.sent = append(s.sent, m)
	return nil
}

func TestAppFilesRefuseMovedTag(t *testing.T) {
	srv, db, jobs := newJobServer(t)
	if _, err := deployBlog(srv); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := db.StartRelease(ctx, "blog", strings.Repeat("a", 40)); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.ListAppFiles(ctx, &kadranv1.ListAppFilesRequest{AppId: "blog"}); err != nil {
		t.Fatalf("başka commit engel olmamalı: %v", err)
	}
	candidate, err := db.StartRelease(ctx, "blog", apiSHA)
	if err != nil {
		t.Fatal(err)
	}
	jobs.ran = nil
	check := func(err error) {
		t.Helper()
		if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "live image") || len(jobs.ran) != 0 {
			t.Errorf("aday imaj kullanıldı: %v, %v", jobs.ran, err)
		}
	}
	req := &kadranv1.ListAppFilesRequest{AppId: "blog"}
	if _, err := srv.ListAppFiles(ctx, req); err != nil {
		t.Errorf("imaj kimliği boş deneme: %v", err)
	}
	if err := db.FinishRelease(ctx, "blog", candidate.ID, "sha256:candidate"); err != nil {
		t.Fatal(err)
	}
	if err := db.NoteRelease(ctx, "blog", candidate.ID, "health check failed"); err != nil {
		t.Fatal(err)
	}
	jobs.ran = nil
	_, err = srv.ListAppFiles(ctx, req)
	check(err)
	check(srv.ReadAppFile(&kadranv1.ReadAppFileRequest{AppId: "blog", Path: "/data"}, &fileStream{}))
	live, err := db.GetRelease(ctx, "blog", "r1")
	if err != nil {
		t.Fatal(err)
	}
	retry, err := db.StartRelease(ctx, "blog", apiSHA)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.FinishRelease(ctx, "blog", retry.ID, live.ImageID); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.ListAppFiles(ctx, req); err != nil {
		t.Errorf("son imaj yayındakiyle aynı: %v", err)
	}
}

func TestAppFilesLongHistory(t *testing.T) {
	srv, db, _ := newJobServer(t)
	if _, err := deployBlog(srv); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for range 501 {
		if _, err := db.StartRelease(ctx, "blog", apiSHA); err != nil {
			t.Fatal(err)
		}
	}
	req := &kadranv1.ListAppFilesRequest{AppId: "blog"}
	if _, err := srv.ListAppFiles(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishRelease(ctx, "blog", "r2", "sha256:candidate"); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.ListAppFiles(ctx, req); status.Code(err) != codes.FailedPrecondition {
		t.Errorf("son 500 denemenin gerisindeki imaj atlandı: %v", err)
	}
}

func TestAppFilesAfterPartRedeploy(t *testing.T) {
	for _, part := range []*kadranv1.AppPart{partSpec().Parts.Items[0], servicePart()} {
		srv, db, jobs := newJobServer(t)
		ctx := t.Context()
		p := partFromProto(part)
		sha := apiSHA
		if p.Source != nil {
			sha = part.Source.CommitSha
		}
		if _, err := db.UpdateApp(ctx, "blog", store.AppUpdate{AddPart: &p}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetPartStates(ctx, "blog", map[string]store.PartState{p.Name: {CommitSHA: sha}}); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/", "/ready"} {
			if _, err := db.UpdateApp(ctx, "blog", store.AppUpdate{HealthPath: &path}); err != nil {
				t.Fatal(err)
			}
			r, err := db.StartRelease(ctx, "blog", apiSHA)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.FinishRelease(ctx, "blog", r.ID, "image-"+r.ID); err != nil {
				t.Fatal(err)
			}
			if err := db.SetActiveRelease(ctx, "blog", r.ID); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range []string{"", p.Name} {
			if _, err := srv.ListAppFiles(ctx, &kadranv1.ListAppFilesRequest{AppId: "blog", Part: name}); err != nil {
				t.Errorf("servis commit %s, parça %q: %v", sha, name, err)
			}
		}
		if len(jobs.ran) != 2 {
			t.Errorf("dosya işleri: %v", jobs.ran)
		}
	}
}

func TestAppFiles(t *testing.T) {
	srv, db, jobs := newJobServer(t)
	if _, err := srv.ListAppFiles(t.Context(), &kadranv1.ListAppFilesRequest{AppId: "blog"}); status.Code(err) != codes.FailedPrecondition {
		t.Errorf("yayında olmayan uygulama: %v", err)
	}
	if _, err := deployBlog(srv); err != nil {
		t.Fatal(err)
	}
	jobs.ran = nil
	jobs.files = []apprun.File{{Name: "a\nb", Kind: "file", Size: 5, Modified: 9}}
	list, err := srv.ListAppFiles(t.Context(), &kadranv1.ListAppFilesRequest{AppId: "blog", Part: "cache"})
	if err != nil || list.GetHidden() != 3 || len(list.GetFiles()) != 1 || !proto.Equal(list.GetFiles()[0], &kadranv1.AppFile{Name: "a\nb", Kind: "file", SizeBytes: 5, ModifiedUnix: 9}) {
		t.Errorf("liste %v %v", list, err)
	}
	jobs.data = bytes.Repeat([]byte("x"), fileChunk+1)
	st := &fileStream{}
	if err := srv.ReadAppFile(&kadranv1.ReadAppFileRequest{AppId: "blog", Path: "/data/.env"}, st); err != nil {
		t.Fatal(err)
	}
	if len(st.sent) != 2 || st.sent[0].GetSha256() != "" || len(st.sent[0].GetData()) != fileChunk || len(st.sent[1].GetData()) != 1 || st.sent[1].GetSha256() != "ozet" {
		t.Errorf("%d parça", len(st.sent))
	}
	if want := []string{"list blog@0123 cache/", "read blog@0123 /data/.env"}; !slices.Equal(jobs.ran, want) {
		t.Errorf("işler %q", jobs.ran)
	}
	if all := fmt.Sprint(auditActions(t, db)); !strings.Contains(all, "app.files.read") || !strings.Contains(all, `"path":"/data/.env"`) {
		t.Errorf("dosya okuma kayda geçmedi: %s", all)
	}
	for _, bad := range []string{"/data/../etc/passwd", "data", "/a\x00"} {
		if err := srv.ReadAppFile(&kadranv1.ReadAppFileRequest{AppId: "blog", Path: bad}, st); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if len(jobs.ran) != 2 {
		t.Errorf("geçersiz yol için iş çalıştı: %q", jobs.ran)
	}
	jobs.err = status.Error(codes.NotFound, "yok")
	if _, err := srv.ListAppFiles(t.Context(), &kadranv1.ListAppFilesRequest{AppId: "blog"}); status.Code(err) != codes.NotFound {
		t.Errorf("hata kodu kayboldu: %v", err)
	}
	srv.jobs = nil
	if _, err := srv.ListAppFiles(t.Context(), &kadranv1.ListAppFilesRequest{AppId: "blog"}); status.Code(err) != codes.Unimplemented {
		t.Errorf("iş çalıştırıcısı yokken: %v", err)
	}
}
