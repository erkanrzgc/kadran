package main

import (
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/githost"
	"github.com/erkanrzgc/kadran/internal/github"
	"github.com/erkanrzgc/kadran/internal/gitlab"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// Site göndermeyen istek (eski kadrand, eski yürütücü) github.com içindir.
func TestRequestsGoToTheirOwnHost(t *testing.T) {
	for host, want := range map[string]string{"": githost.GitHub, githost.GitHub: githost.GitHub, githost.GitLab: githost.GitLab} {
		f := &fakeSvc{branchSHA: goodSHA, decision: github.DecisionNotCovered, archive: repoArchive(t, "Dockerfile", "FROM scratch")}
		a := &adminServer{svc: f}
		calls := map[string]func() error{
			"branch": func() error {
				_, err := a.ResolveBranch(t.Context(), &kadranv1.ResolveBranchRequest{Host: host, Owner: "o", Repo: "r", Branch: "main"})
				return err
			},
			"branches": func() error {
				_, err := a.ListBranches(t.Context(), &kadranv1.ListBranchesRequest{Host: host, Owner: "o", Repo: "r"})
				return err
			},
			"id": func() error {
				_, err := a.GetRepositoryID(t.Context(), &kadranv1.GetRepositoryIDRequest{Host: host, Owner: "o", Repo: "r"})
				return err
			},
			"stage": func() error {
				_, err := a.StageBuild(t.Context(), &kadranv1.StageBuildRequest{Host: host, Owner: "o", Repo: "r", CommitSha: goodSHA, Port: 80})
				return err
			},
			"archive": func() error {
				req := goodReq()
				req.Host = host
				_, err := fetch(t, f, req)
				return err
			},
		}
		for name, call := range calls {
			f.askedHost = ""
			if err := call(); err != nil || f.askedHost != want {
				t.Errorf("%s on %q asked %q: %v", name, host, f.askedHost, err)
			}
		}
	}
}

func TestUnknownHost(t *testing.T) {
	f := &fakeSvc{}
	_, err := (&adminServer{svc: f}).ResolveBranch(t.Context(), &kadranv1.ResolveBranchRequest{Host: "git.example.com", Owner: "o", Repo: "r", Branch: "main"})
	if status.Code(err) != codes.InvalidArgument {
		t.Errorf("admin: %v", err)
	}
	// Operatörün açtığı başka site bugünkü gibi Docker'ın git'iyle okunur.
	req := goodReq()
	req.Host = "git.example.com"
	st, err := fetch(t, f, req)
	if err != nil || len(st.sent) != 1 || st.sent[0].GetDecision() != kadranv1.FetchArchiveResponse_DECISION_NOT_CONNECTED {
		t.Errorf("fetch: %v %v", st.sent, err)
	}
}

// Aynı ad ve commit iki sitede: birinin hazırlığı ötekine verilmez.
func TestStagedBuildBelongsToItsHost(t *testing.T) {
	f := &fakeSvc{decision: github.DecisionNotCovered, archive: repoArchive(t, "package.json", `{"scripts":{"start":"node x"}}`)}
	req := &kadranv1.StageBuildRequest{Host: githost.GitLab, Owner: "octo", Repo: "app", CommitSha: goodSHA, Port: 3000}
	if resp, err := (&adminServer{svc: f}).StageBuild(t.Context(), req); err != nil || resp.GetProblem() != "" {
		t.Fatalf("%v %v", resp, err)
	}
	for host, want := range map[string]kadranv1.FetchArchiveResponse_Decision{
		githost.GitHub: kadranv1.FetchArchiveResponse_DECISION_NOT_COVERED,
		githost.GitLab: kadranv1.FetchArchiveResponse_DECISION_ARCHIVE,
	} {
		r := goodReq()
		r.Host = host
		if st, err := fetch(t, f, r); err != nil || st.sent[0].GetDecision() != want {
			t.Errorf("%s: %v %v", host, st.sent, err)
		}
	}
}

func TestBrokerHosts(t *testing.T) {
	b := broker{gitlab: gitlab.New(filepath.Join(t.TempDir(), "gitlab.json"))}
	if b.host(githost.GitLab) != repoHost(b.gitlab) || b.host(githost.GitHub) == nil || b.host("evil.com") != nil || b.host("") != nil {
		t.Fatal("hosts are mixed up")
	}
	if b.GitLabStatus().GetConnected() {
		t.Fatal("connected without a token")
	}
}

func TestConnectGitLabRefusesOtherText(t *testing.T) {
	lab := gitlab.New(filepath.Join(t.TempDir(), "gitlab.json"))
	var out bytes.Buffer
	for name, in := range map[string]io.Reader{
		"empty":      strings.NewReader(""),
		"two values": strings.NewReader("glpat-aaaaaaaaaaaaaaaaaaaa glpat-b"),
		"password":   strings.NewReader("parolam123\n"),
	} {
		if err := connectGitLab(t.Context(), lab, in, &out); !errors.Is(err, gitlab.ErrBadToken) || out.Len() != 0 || strings.Contains(err.Error(), "parolam") {
			t.Errorf("%s: %v %q", name, err, out.String())
		}
	}
}

func TestExitCodesDiffer(t *testing.T) {
	seen := map[int]bool{0: true, 2: true} // 2: eski sürüm bayrağı tanımaz (flag paketi)
	for _, err := range []error{errors.New("other"), gitlab.ErrBadToken, gitlab.ErrRejected, gitlab.ErrTooBroad} {
		if c := exitCode(err); seen[c] {
			t.Errorf("%v shares exit code %d", err, c)
		} else {
			seen[c] = true
		}
	}
}
