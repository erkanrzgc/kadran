package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/autobuild"
	"github.com/erkanrzgc/kadran/internal/githost"
	"github.com/erkanrzgc/kadran/internal/github"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

const buildSHA = "7fd1a60b01f91b314f59955a4e4d4e80d8edf11d"

func (f *fakeSvc) BuildArchive(_ context.Context, owner, repo, sha string) (io.ReadCloser, error) {
	f.archiveRef = append(f.archiveRef, owner+"/"+repo+"@"+sha)
	if f.archiveErr != nil {
		return nil, f.archiveErr
	}
	return io.NopCloser(bytes.NewReader(f.archive)), nil
}

func benApp(sha string) source {
	return source{name: githost.GitHub, owner: "ben", repo: "app", sha: sha}
}

func repoArchive(t *testing.T, kv ...string) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	for i := 0; i < len(kv); i += 2 {
		if err := tw.WriteHeader(&tar.Header{Name: "ben-app-7fd/" + kv[i], Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(kv[i+1]))}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(kv[i+1]))
	}
	if tw.Close() != nil || gz.Close() != nil {
		t.Fatal("arşiv kapanmadı")
	}
	return out.Bytes()
}

func fetched(t *testing.T, svc *fakeSvc) (map[string]string, error) {
	t.Helper()
	st := &fakeStream{ctx: t.Context()}
	err := (&fetchServer{svc: svc}).FetchArchive(&kadranv1.FetchArchiveRequest{Owner: "Ben", Repo: "app", CommitSha: buildSHA}, st)
	if err != nil {
		return nil, err
	}
	if len(st.sent) == 0 || st.sent[0].GetDecision() != kadranv1.FetchArchiveResponse_DECISION_ARCHIVE {
		t.Fatalf("ilk ileti karar değil: %v", st.sent)
	}
	var raw []byte
	for _, m := range st.sent[1:] {
		raw = append(raw, m.GetChunk()...)
	}
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(tr)
		out[h.Name] = string(b)
	}
}

func TestStageBuildThenFetch(t *testing.T) {
	svc := &fakeSvc{archive: repoArchive(t, "package.json", `{"scripts":{"start":"node x"}}`, "x.js", "1")}
	a := &adminServer{svc: svc}
	resp, err := a.StageBuild(t.Context(), &kadranv1.StageBuildRequest{Port: 3000, Owner: "ben", Repo: "app", CommitSha: buildSHA})
	if err != nil || resp.GetKind() != autobuild.KindNode || resp.GetStart() != "npm start" || resp.GetDockerfilePath() == "" || resp.GetProblem() != "" {
		t.Fatalf("%v, %v", resp, err)
	}
	other, err := a.StageBuild(t.Context(), &kadranv1.StageBuildRequest{Port: 3000, Owner: "ben", Repo: "app", CommitSha: buildSHA, Start: "node y", BuildArgs: []string{"A"}})
	if err != nil || other.GetDockerfilePath() == resp.GetDockerfilePath() {
		t.Fatalf("%v, %v", other, err)
	}
	files, err := fetched(t, svc)
	if err != nil {
		t.Fatal(err)
	}
	first, second := files["ben-app-7fd/"+resp.GetDockerfilePath()], files["ben-app-7fd/"+other.GetDockerfilePath()]
	if !strings.HasPrefix(first, "FROM ") || !strings.Contains(second, "node y") || !strings.Contains(second, "ARG A\n") || files["ben-app-7fd/x.js"] != "1" {
		t.Errorf("arşiv: %q", files)
	}
	if svc.decideCalls.Load() != 0 || svc.tarCalls != 0 {
		t.Error("hazırlanmış derleme eski yoldan geçti")
	}
}

// Hazırlanmamış commit bugünkü yoldan geçer; arşive hiçbir şey eklenmez.
func TestUnstagedFetchIsUntouched(t *testing.T) {
	raw := repoArchive(t, "Dockerfile", "FROM x")
	svc := &fakeSvc{archive: raw, decision: github.DecisionNotCovered}
	a := &adminServer{svc: svc}
	resp, err := a.StageBuild(t.Context(), &kadranv1.StageBuildRequest{Port: 3000, Owner: "ben", Repo: "app", CommitSha: buildSHA})
	if err != nil || resp.GetKind() != autobuild.KindDockerfile || resp.GetDockerfilePath() != "" {
		t.Fatalf("%v, %v", resp, err)
	}
	st := &fakeStream{ctx: t.Context()}
	if err := (&fetchServer{svc: svc}).FetchArchive(&kadranv1.FetchArchiveRequest{Owner: "ben", Repo: "app", CommitSha: buildSHA}, st); err != nil {
		t.Fatal(err)
	}
	if len(st.sent) != 1 || st.sent[0].GetDecision() != kadranv1.FetchArchiveResponse_DECISION_NOT_COVERED {
		t.Errorf("gönderilenler: %v", st.sent)
	}
}

func TestStageBuildReportsProblemsAsCodes(t *testing.T) {
	svc := &fakeSvc{archive: repoArchive(t, "go.mod", "go 1.27", "cmd/a/main.go", "package main", "cmd/b/main.go", "package main")}
	resp, err := (&adminServer{svc: svc}).StageBuild(t.Context(), &kadranv1.StageBuildRequest{Port: 3000, Owner: "ben", Repo: "app", CommitSha: buildSHA})
	if err != nil || resp.GetProblem() != "go-many" || fmt.Sprint(resp.GetProblemPaths()) != "[cmd/a cmd/b]" || resp.GetKind() != "" {
		t.Fatalf("%v, %v", resp, err)
	}
	if svc.staged(benApp(buildSHA)) != nil {
		t.Error("hazırlanamayan derleme saklandı")
	}
}

func TestStageBuildErrors(t *testing.T) {
	good := &kadranv1.StageBuildRequest{Port: 3000, Owner: "ben", Repo: "app", CommitSha: buildSHA}
	for name, c := range map[string]struct {
		req  *kadranv1.StageBuildRequest
		err  error
		code codes.Code
	}{
		"depo adı": {&kadranv1.StageBuildRequest{Port: 3000, Owner: "../x", Repo: "app", CommitSha: buildSHA}, nil, codes.InvalidArgument},
		"commit":   {&kadranv1.StageBuildRequest{Port: 3000, Owner: "ben", Repo: "app", CommitSha: "main"}, nil, codes.InvalidArgument},
		"tür":      {&kadranv1.StageBuildRequest{Port: 3000, Owner: "ben", Repo: "app", CommitSha: buildSHA, Kind: "php"}, nil, codes.InvalidArgument},
		"komut":    {&kadranv1.StageBuildRequest{Port: 3000, Owner: "ben", Repo: "app", CommitSha: buildSHA, Start: "a\nb"}, nil, codes.InvalidArgument},
		"port":     {&kadranv1.StageBuildRequest{Owner: "ben", Repo: "app", CommitSha: buildSHA}, nil, codes.InvalidArgument},
		"yok":      {good, github.ErrNotFound, codes.NotFound},
		"sınır":    {good, github.ErrRateLimited, codes.ResourceExhausted},
		"gizli":    {good, fmt.Errorf("https://codeload.github.com/?token=GIZLI"), codes.Unknown},
	} {
		t.Run(name, func(t *testing.T) {
			svc := &fakeSvc{archiveErr: c.err}
			_, err := (&adminServer{svc: svc}).StageBuild(t.Context(), c.req)
			if status.Code(err) != c.code || strings.Contains(err.Error(), "GIZLI") {
				t.Errorf("%v, beklenen %s", err, c.code)
			}
			if c.err == nil && len(svc.archiveRef) != 0 {
				t.Error("geçersiz istekte arşiv indirildi")
			}
		})
	}
}

// Karar gittikten sonra açılamayan ya da bozuk gelen arşiv derlemeyi düşürür.
func TestStagedFetchFailsLoudly(t *testing.T) {
	for name, svc := range map[string]*fakeSvc{
		"açılamadı": {archiveErr: github.ErrNotFound},
		"yarım":     {archive: repoArchive(t, "a", strings.Repeat("b", 9000))[:40]},
	} {
		t.Run(name, func(t *testing.T) {
			svc.stage(benApp(buildSHA), autobuild.Plan{Dockerfile: "FROM x"})
			st := &fakeStream{ctx: t.Context()}
			err := (&fetchServer{svc: svc}).FetchArchive(&kadranv1.FetchArchiveRequest{Owner: "ben", Repo: "app", CommitSha: buildSHA}, st)
			if err == nil || len(st.sent) == 0 || st.sent[0].GetDecision() != kadranv1.FetchArchiveResponse_DECISION_ARCHIVE {
				t.Errorf("%v, %v", err, st.sent)
			}
		})
	}
}

func TestBuildStoreForgetsTheOldest(t *testing.T) {
	s := &buildStore{}
	sha := func(n int) string { return fmt.Sprintf("%040x", n) }
	plan := autobuild.Plan{Dockerfile: "FROM x"}
	for i := range maxStagedBuilds {
		s.stage(benApp(sha(i)), plan)
	}
	s.stage(benApp(sha(0)), plan) // yeniden hazırlanan en yeni sayılır
	s.stage(benApp(sha(maxStagedBuilds)), plan)
	if s.staged(benApp(sha(0))) == nil || s.staged(benApp(sha(1))) != nil || len(s.builds) != maxStagedBuilds {
		t.Errorf("%d kayıt", len(s.builds))
	}
	if s.staged(source{name: githost.GitHub, owner: "ben", repo: "baska", sha: sha(0)}) != nil {
		t.Error("başka deponun dosyası verildi")
	}
}
