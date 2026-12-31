package gitclient

import (
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/githost"
)

// Sizinti metni: hicbir sekilde cikisa girmemeli.
const leak = "ghu_SECRET https://objects.example/signed?sig=abc"

func TestMapErrorTable(t *testing.T) {
	cases := []struct {
		in       codes.Code
		wantCode codes.Code
		wantText string
	}{
		{codes.Unavailable, codes.FailedPrecondition, "the kadran-git service is not running"},
		{codes.DeadlineExceeded, codes.Unavailable, "the kadran-git service did not answer"},
		{codes.Unimplemented, codes.FailedPrecondition, "upgrade the server"},
		{codes.NotFound, codes.NotFound, "repository or branch not found (renamed or moved on GitHub? update the app's repository URL)"},
		{codes.PermissionDenied, codes.PermissionDenied, "lacks access"},
		{codes.FailedPrecondition, codes.FailedPrecondition, "needs attention"},
		{codes.ResourceExhausted, codes.ResourceExhausted, "rate limit"},
		{codes.InvalidArgument, codes.InvalidArgument, "invalid repository or branch"},
		{codes.Canceled, codes.Canceled, "canceled"},
		{codes.Internal, codes.Internal, "kadran-git failed"},
		{codes.Unknown, codes.Unavailable, "GitHub request failed, retry later"},
	}
	for _, c := range cases {
		got := mapError(status.Error(c.in, leak), githost.GitHub)
		if status.Code(got) != c.wantCode || !strings.Contains(got.Error(), c.wantText) {
			t.Errorf("%v -> %v", c.in, got)
		}
		if strings.Contains(got.Error(), "ghu_") || strings.Contains(got.Error(), "https://") {
			t.Errorf("%v: metin iletildi: %v", c.in, got)
		}
	}
	// Durum olmayan hata (baglanti kurulamadi): calismiyor sayilir.
	if got := mapError(errors.New(leak), githost.GitHub); status.Code(got) != codes.FailedPrecondition ||
		strings.Contains(got.Error(), "ghu_") {
		t.Errorf("durumsuz hata -> %v", got)
	}
}

// GitLab hatasi GitHub'i suclamaz ve dogru komutu soyler (K-215).
func TestGitLabErrorsNameGitLab(t *testing.T) {
	for code, want := range map[codes.Code]string{
		codes.NotFound:           "not among the projects your token covers",
		codes.PermissionDenied:   "Read for Project, Branch and Repository",
		codes.FailedPrecondition: "run kadran gitlab status",
		codes.ResourceExhausted:  "GitLab rate limit reached",
		codes.Unknown:            "GitLab request failed",
	} {
		got := mapError(status.Error(code, leak), githost.GitLab)
		if !strings.Contains(got.Error(), want) || strings.Contains(got.Error(), "GitHub") || strings.Contains(got.Error(), "ghu_") {
			t.Errorf("%v -> %v", code, got)
		}
	}
}

// kadran-git ayakta ama GitHub istegi basarisiz (ornek: gercek GitHub'in 422'si
// eskiden genel hataya dusuyordu): kod Unknown gelir ve kadrand "kadran-git
// calismiyor" DEMEMELI. Unavailable ise gercek arama/tasima hatasidir.
func TestUnknownFromKadranGitIsNotNotRunning(t *testing.T) {
	got := mapError(status.Error(codes.Unknown, "GitHub request failed"), githost.GitHub)
	if strings.Contains(got.Error(), MsgNotRunning) {
		t.Fatalf("Unknown -> %v: a running kadran-git reported as not running", got)
	}
	if status.Code(got) != codes.Unavailable || !strings.Contains(got.Error(), requestFailed(githost.GitHub)) {
		t.Fatalf("Unknown -> %v, want retryable Unavailable %q", got, requestFailed(githost.GitHub))
	}
	if got := mapError(status.Error(codes.Unavailable, "connection refused"), githost.GitHub); !strings.Contains(got.Error(), MsgNotRunning) {
		t.Fatalf("Unavailable -> %v, want %q", got, MsgNotRunning)
	}
}
