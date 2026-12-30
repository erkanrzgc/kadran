package cli

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/erkanrzgc/kadran/internal/bootstrap"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type fakeGitLab struct {
	opts          bootstrap.KeyOptions
	token, action string
	expires       string
	err           error
}

func (f *fakeGitLab) Connect(_ context.Context, o bootstrap.KeyOptions, token string) (string, error) {
	f.opts, f.token, f.action = o, token, "connect"
	return f.expires, f.err
}

func (f *fakeGitLab) Disconnect(_ context.Context, o bootstrap.KeyOptions) error {
	f.opts, f.action = o, "disconnect"
	return f.err
}

func gitlabRun(t *testing.T, f *fakeGitLab, stdin string, args ...string) (int, string, string) {
	t.Helper()
	c, out, errOut := newTestCLI(stdin)
	c.gitlab = f
	code := c.run(context.Background(), append([]string{"gitlab"}, args...))
	return code, out.String(), errOut.String()
}

func TestGitLabConnectAsksForTheTokenHidden(t *testing.T) {
	for expires, want := range map[string]string{"2027-03-01": "expires on 2027-03-01", "": "note the date you chose"} {
		f := &fakeGitLab{expires: expires}
		code, out, errOut := gitlabRun(t, f, "glpat-GIZLI\n", "connect", "-sudo", "ops@srv:2222")
		if code != ExitOK || f.token != "glpat-GIZLI" || f.opts.Host != "ops@srv" || f.opts.Port != 2222 || !f.opts.Sudo {
			t.Fatalf("%d, %+v, %q", code, f, errOut)
		}
		if !strings.Contains(out, "GitLab is connected") || !strings.Contains(out, want) || strings.Contains(out+errOut, "GIZLI") {
			t.Errorf("%q / %q", out, errOut)
		}
		for _, step := range []string{gitlabTokenPage, "Project: Read", "Branch: Read", "Repository: Read", HiddenPrompt} {
			if !strings.Contains(errOut, step) {
				t.Errorf("%q not shown: %q", step, errOut)
			}
		}
	}
	f := &fakeGitLab{err: errors.New("sebep")}
	if code, out, errOut := gitlabRun(t, f, "glpat-x\n", "connect", "root@srv"); code != ExitError || out != "" || !strings.Contains(errOut, "sebep") {
		t.Errorf("%d, %q / %q", code, out, errOut)
	}
}

func TestGitLabDisconnectSaysTheTokenStillWorks(t *testing.T) {
	f := &fakeGitLab{}
	code, out, _ := gitlabRun(t, f, "", "disconnect", "root@srv")
	if code != ExitOK || f.action != "disconnect" || !strings.Contains(out, "until you revoke it: "+gitlabTokenPage) {
		t.Fatalf("%d, %+v, %q", code, f, out)
	}
}

// Kullanım hatasında anahtar sorulmaz; komuta yapıştırılan anahtar gösterilmez.
func TestGitLabUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{}, {"unknown"}, {"connect"}, {"connect", "a", "root@srv"}, {"disconnect"},
		{"connect", "glpat-GIZLI"}, {"connect", "-token=GLPAT-GIZLI", "root@srv"}, {"status", "glpat-GIZLI"},
	} {
		f := &fakeGitLab{}
		code, _, errOut := gitlabRun(t, f, "glpat-x\n", args...)
		if code != ExitUsage || f.action != "" || strings.Contains(errOut, HiddenPrompt) || strings.Contains(errOut, "GIZLI") {
			t.Errorf("%v: %d, %q, %q", args, code, f.action, errOut)
		}
	}
	f := &fakeGitLab{}
	if code, _, _ := gitlabRun(t, f, "glpat-x\n", "connect", "/run/kadran/api.sock"); code == ExitOK || f.action != "" {
		t.Errorf("local socket: %d, %q", code, f.action)
	}
}

type gitlabRPC struct {
	kadranv1.KadranServiceClient
	conn *kadranv1.GitLabConnection
	err  error
}

func (r gitlabRPC) GetGitLabStatus(context.Context, *kadranv1.GetGitLabStatusRequest, ...grpc.CallOption) (*kadranv1.GetGitLabStatusResponse, error) {
	return &kadranv1.GetGitLabStatusResponse{Connection: r.conn}, r.err
}

func TestGitLabStatus(t *testing.T) {
	since := timestamppb.New(time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC))
	end := timestamppb.New(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC))
	for name, tc := range map[string]struct {
		rpc       gitlabRPC
		code      int
		want, not string
	}{
		"off":      {gitlabRPC{conn: &kadranv1.GitLabConnection{}}, ExitOK, "not connected: run kadran gitlab connect", "since"},
		"on":       {gitlabRPC{conn: &kadranv1.GitLabConnection{Connected: true, ConnectedAt: since, ExpiresAt: end}}, ExitOK, "expires on 2027-03-01", "reconnect"},
		"unknown":  {gitlabRPC{conn: &kadranv1.GitLabConnection{Connected: true, ConnectedAt: since}}, ExitOK, "connected (since", "expires"},
		"rejected": {gitlabRPC{conn: &kadranv1.GitLabConnection{Connected: true, ConnectedAt: since, ReconnectRequired: true}}, ExitOK, "reconnect required", "not connected"},
		"old":      {gitlabRPC{err: status.Error(codes.Unimplemented, "x")}, ExitError, "upgrade the server", "GitHub"},
		"down":     {gitlabRPC{err: status.Error(codes.FailedPrecondition, "the kadran-git service is not running")}, ExitError, "is not running", "GitHub"},
	} {
		c, out, errOut := newTestCLI("")
		code := c.gitlabStatus(t.Context(), tc.rpc)
		if got := out.String() + errOut.String(); code != tc.code || !strings.Contains(got, tc.want) || strings.Contains(got, tc.not) {
			t.Errorf("%s: %d, %q", name, code, got)
		}
	}
}
