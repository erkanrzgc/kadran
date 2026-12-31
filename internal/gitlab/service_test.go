package gitlab

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/github"
)

const (
	testToken = "glpat-abcdefghijklmnopqrst"
	testSHA   = "0123456789abcdef0123456789abcdef01234567"
	testRepo  = "/api/v4/projects/ben%2Fapp"
)

type reply struct {
	code   int
	body   string
	header map[string]string
}

// fakeLab, gitlab.com'un yerine geçer: yanıtlar "anahtarlı yol" ya da "yol" ile
// aranır, bulunamayan 404'tür (GitLab gizli projeyi de böyle söyler).
type fakeLab struct {
	s       *Service
	replies map[string]reply // "token /yol" ya da "/yol"
	seen    []string
}

func newLab(t *testing.T, connected bool) *fakeLab {
	t.Helper()
	f := &fakeLab{replies: map[string]reply{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// EscapedPath: r.URL.Path'te %2F çözülmüş olur, kaçışın yokluğu görünmezdi.
		key := r.URL.EscapedPath()
		if r.URL.RawQuery != "" {
			key += "?" + r.URL.RawQuery
		}
		if r.Header.Get("Authorization") == "Bearer "+testToken {
			key = "token " + key
		} else if r.Header.Get("Authorization") != "" { // tanınmayan anahtar
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.seen = append(f.seen, key)
		re, ok := f.replies[key]
		if !ok {
			re = reply{code: 404, body: `{"message":"404 Project Not Found"}`}
		}
		for k, v := range re.header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(re.code)
		_, _ = io.WriteString(w, re.body)
	}))
	t.Cleanup(srv.Close)
	f.s = New(filepath.Join(t.TempDir(), "gitlab.json"))
	f.s.base = srv.URL
	if connected {
		if err := saveState(f.s.path, state{Version: stateVersion, Token: testToken, ConnectedAt: time.Unix(1, 0)}); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *fakeLab) on(key string, code int, body string) *fakeLab {
	f.replies[key] = reply{code: code, body: body}
	return f
}

func TestDecide(t *testing.T) {
	const private = `{"id":7,"visibility":"private"}`
	for name, tc := range map[string]struct {
		connected bool
		replies   map[string]reply
		want      github.Decision
		wantErr   error
	}{
		"public without a token": {false, map[string]reply{testRepo: {code: 200, body: `{"id":7,"visibility":"public"}`}}, github.DecisionNotConnected, nil},
		"public with a token":    {true, map[string]reply{"token " + testRepo: {code: 200, body: `{"id":7,"visibility":"public","repository_access_level":"enabled"}`}}, github.DecisionNotConnected, nil},
		// Proje herkese açık ama kodu yalnız üyelere: Docker'ın anahtarsız git'i okuyamaz.
		"public project, members-only code": {true, map[string]reply{"token " + testRepo: {code: 200, body: `{"id":7,"visibility":"public","repository_access_level":"private"}`}}, github.DecisionArchive, nil},
		"private":                           {true, map[string]reply{"token " + testRepo: {code: 200, body: private}}, github.DecisionArchive, nil},
		"internal":                          {true, map[string]reply{"token " + testRepo: {code: 200, body: `{"id":7,"visibility":"internal"}`}}, github.DecisionArchive, nil},
		"unreadable without a token":        {false, nil, github.DecisionNotCovered, nil},
		"unreadable with a token":           {true, nil, github.DecisionNotCovered, nil},
		"token not shared with the project": {true, map[string]reply{"token " + testRepo: {code: 403, body: "{}"}}, github.DecisionNotCovered, nil},
		"expired token, public repository":  {true, map[string]reply{"token " + testRepo: {code: 401}, testRepo: {code: 200, body: `{"id":7,"visibility":"public"}`}}, github.DecisionNotConnected, nil},
		"expired token, private repository": {true, map[string]reply{"token " + testRepo: {code: 401}}, github.DecisionNotCovered, nil},
		"GitLab is down":                    {true, map[string]reply{"token " + testRepo: {code: 502}}, github.DecisionNotConnected, errFailed},
		"no visibility in the answer":       {true, map[string]reply{"token " + testRepo: {code: 200, body: `{"id":7}`}}, github.DecisionNotConnected, errResponse},
	} {
		t.Run(name, func(t *testing.T) {
			f := newLab(t, tc.connected)
			if tc.replies != nil {
				f.replies = tc.replies
			}
			got, err := f.s.Decide(t.Context(), "ben", "app")
			if got != tc.want || !errors.Is(err, tc.wantErr) {
				t.Fatalf("decision=%v err=%v, want %v %v (%v)", got, err, tc.want, tc.wantErr, f.seen)
			}
		})
	}
}

// Reddedilen anahtar bir daha gönderilmez; yeni anahtar bağlanınca kendiliğinden kullanılır.
func TestRejectedTokenIsReportedAndNotResent(t *testing.T) {
	f := newLab(t, true).on("token "+testRepo, 401, "")
	if _, err := f.s.RepositoryID(t.Context(), "ben", "app"); !errors.Is(err, github.ErrReconnect) {
		t.Fatalf("err=%v, want reconnect", err)
	}
	if c := f.s.Status(); !c.Connected || !c.ReconnectRequired {
		t.Fatalf("status=%v", c)
	}
	f.seen = nil
	_, _ = f.s.RepositoryID(t.Context(), "ben", "app")
	if strings.Contains(strings.Join(f.seen, " "), "token") {
		t.Fatalf("rejected token sent again: %v", f.seen)
	}
	f.s.now = func() time.Time { return time.Unix(9, 0) }
	if err := saveState(f.s.path, state{Version: stateVersion, Token: testToken + "yeni", ConnectedAt: time.Unix(9, 0)}); err != nil {
		t.Fatal(err)
	}
	if c := f.s.Status(); !c.Connected || c.ReconnectRequired {
		t.Fatalf("a new token must clear the warning: %v", c)
	}
}

func TestExpiredTokenIsNotSent(t *testing.T) {
	f := newLab(t, false)
	end := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	if err := saveState(f.s.path, state{Version: stateVersion, Token: testToken, ExpiresAt: end}); err != nil {
		t.Fatal(err)
	}
	f.s.now = func() time.Time { return end }
	if _, err := f.s.RepositoryID(t.Context(), "ben", "app"); !errors.Is(err, github.ErrReconnect) {
		t.Fatalf("err=%v", err)
	}
	if len(f.seen) != 1 || strings.HasPrefix(f.seen[0], "token") {
		t.Fatalf("expired token sent: %v", f.seen)
	}
	if c := f.s.Status(); !c.ReconnectRequired || !c.ExpiresAt.AsTime().Equal(end) {
		t.Fatalf("status=%v", c)
	}
}

func TestResolveBranch(t *testing.T) {
	branch := "token " + testRepo + "/repository/branches/feature%2Fx"
	f := newLab(t, true).on(branch, 200, `{"name":"feature/x","commit":{"id":"`+testSHA+`"}}`)
	for _, name := range []string{"feature/x", "heads/feature/x"} {
		if got, err := f.s.ResolveBranch(t.Context(), "ben", "app", name); err != nil || got != testSHA {
			t.Fatalf("%s: %q %v (%v)", name, got, err, f.seen)
		}
	}
	for _, bad := range []string{`{"name":"other","commit":{"id":"` + testSHA + `"}}`, `{"name":"feature/x","commit":{"id":"main"}}`, `[]`} {
		if _, err := f.on(branch, 200, bad).s.ResolveBranch(t.Context(), "ben", "app", "feature/x"); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if _, err := f.s.ResolveBranch(t.Context(), "ben", "app", "yok"); !errors.Is(err, github.ErrNotFound) {
		t.Errorf("missing branch: %v", err)
	}
	if _, err := f.s.ResolveBranch(t.Context(), "ben", "app", "a..b"); err == nil {
		t.Error("unsafe branch name accepted")
	}
}

func TestErrorsSayWhatToDo(t *testing.T) {
	if _, err := newLab(t, false).s.ResolveBranch(t.Context(), "ben", "app", "main"); !errors.Is(err, github.ErrNotConnected) {
		t.Errorf("no token, unreadable repository: %v", err)
	}
	f := newLab(t, true).on("token "+testRepo, 403, `{"error":"insufficient_granular_scope"}`)
	if _, err := f.s.RepositoryID(t.Context(), "ben", "app"); !errors.Is(err, github.ErrForbidden) {
		t.Errorf("missing permission: %v", err)
	}
	f.replies["token "+testRepo] = reply{code: 301, header: map[string]string{"Location": "https://gitlab.com/api/v4/projects/9"}}
	if _, err := f.s.RepositoryID(t.Context(), "ben", "app"); !errors.Is(err, github.ErrMoved) {
		t.Errorf("moved: %v", err)
	}
	f.replies["token "+testRepo] = reply{code: 429, header: map[string]string{"Retry-After": "42"}}
	_, err := f.s.RepositoryID(t.Context(), "ben", "app")
	var limit *github.RateLimitError
	if !errors.As(err, &limit) || limit.Delay != 42*time.Second {
		t.Errorf("rate limit: %v", err)
	}
	if _, err := f.on("token "+testRepo, 200, `{"id":0,"visibility":"private"}`).s.RepositoryID(t.Context(), "ben", "app"); err == nil {
		t.Error("project id 0 accepted")
	}
}

func TestListBranches(t *testing.T) {
	key := "token " + testRepo + "/repository/branches?per_page=100"
	one := func(name, date string) string {
		return `{"name":"` + name + `","commit":{"id":"` + testSHA + `","committed_date":"` + date + `"}}`
	}
	f := newLab(t, true)
	f.replies[key] = reply{code: 200, body: "[" + one("old", "2025-01-01T00:00:00.000+03:00") + "," + one("new", "2026-01-01T00:00:00.000+03:00") + "]"}
	got, err := f.s.ListBranches(t.Context(), "ben", "app")
	if err != nil || len(got.Branches) != 2 || got.Branches[0].Name != "new" || got.Branches[0].CommitSha != testSHA || got.Truncated {
		t.Fatalf("%v %v", got, err)
	}
	f.replies[key] = reply{code: 200, body: "[" + one("a", "2026-01-01T00:00:00Z") + "]", header: map[string]string{"X-Next-Page": "2"}}
	// Eksik liste önizleme sildirmemeli.
	if got, err = f.s.ListBranches(t.Context(), "ben", "app"); err != nil || !got.Truncated {
		t.Fatalf("second page not reported: %v %v", got, err)
	}
	for _, bad := range []string{"{}", "null", "[" + one("a", "2026-01-01T00:00:00Z") + "," + one("a", "2026-01-01T00:00:00Z") + "]", "[" + one("a..b", "2026-01-01T00:00:00Z") + "]"} {
		f.replies[key] = reply{code: 200, body: bad}
		if _, err := f.s.ListBranches(t.Context(), "ben", "app"); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestArchive(t *testing.T) {
	key := testRepo + "/repository/archive.tar.gz?sha=" + testSHA
	f := newLab(t, true).on("token "+key, 200, "gz")
	body, err := f.s.Tarball(t.Context(), "ben", "app", testSHA)
	if err != nil {
		t.Fatal(err, f.seen)
	}
	defer func() { _ = body.Close() }()
	if b, _ := io.ReadAll(body); string(b) != "gz" {
		t.Fatalf("body %q", b)
	}
	if _, err := f.s.Tarball(t.Context(), "ben", "app", "main"); err == nil {
		t.Error("branch name accepted as a commit")
	}
	// Herkese açık depo anahtarsız iner (K-209 derlemesi).
	pub, err := newLab(t, false).on(key, 200, "gz").s.BuildArchive(t.Context(), "ben", "app", testSHA)
	if err != nil {
		t.Fatal(err)
	}
	_ = pub.Close()
}

// Yönlendirme izlenmez: anahtar başka adrese taşınmaz.
func TestRedirectIsNotFollowed(t *testing.T) {
	hit := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer other.Close()
	f := newLab(t, true)
	f.replies["token "+testRepo+"/repository/archive.tar.gz?sha="+testSHA] = reply{code: 302, header: map[string]string{"Location": other.URL}}
	if _, err := f.s.Tarball(t.Context(), "ben", "app", testSHA); err == nil || hit {
		t.Fatalf("err=%v followed=%v", err, hit)
	}
}

func TestValidRepoRef(t *testing.T) {
	s := &Service{}
	for _, ok := range [][2]string{{"ben", "app"}, {"my.group-1", "a_b.c"}, {strings.Repeat("g", 100), "app"}} {
		if !s.ValidRepoRef(ok[0], ok[1]) {
			t.Errorf("rejected %v", ok)
		}
	}
	for _, bad := range [][2]string{{"", "app"}, {"ben", ""}, {"a/b", "app"}, {"..", "app"}, {"ben", ".."}, {"ben", "a%2Fb"}, {"-x", "app"}, {"ben", "a b"}, {strings.Repeat("g", 101), "app"}} {
		if s.ValidRepoRef(bad[0], bad[1]) {
			t.Errorf("accepted %v", bad)
		}
		if _, err := s.Decide(context.Background(), bad[0], bad[1]); err == nil {
			t.Errorf("asked about %v", bad)
		}
	}
}

func TestConnect(t *testing.T) {
	const self = "token /api/v4/personal_access_tokens/self"
	for name, tc := range map[string]struct {
		token string
		reply reply
		want  error
		ends  string
	}{
		"fine-grained, details not readable": {testToken, reply{code: 403, body: `{"error":"insufficient_granular_scope","error_description":"x"}`}, nil, ""},
		"fine-grained, details readable":     {testToken, reply{code: 200, body: `{"scopes":["granular"],"expires_at":"2027-06-01"}`}, nil, "2027-06-01"},
		"rejected":                           {testToken, reply{code: 401}, ErrRejected, ""},
		"reads every project":                {testToken, reply{code: 200, body: `{"scopes":["read_api"],"expires_at":"2027-06-01"}`}, ErrTooBroad, ""},
		"can write":                          {testToken, reply{code: 200, body: `{"scopes":["granular","api"]}`}, ErrTooBroad, ""},
		"scopes missing":                     {testToken, reply{code: 200, body: `{}`}, ErrTooBroad, ""},
		"another 403":                        {testToken, reply{code: 403, body: `{"message":"blocked"}`}, errFailed, ""},
		"GitLab is down":                     {testToken, reply{code: 502}, errFailed, ""},
		"not a token":                        {"parolam", reply{code: 200}, ErrBadToken, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newLab(t, false)
			f.replies[self] = tc.reply
			f.s.now = func() time.Time { return time.Unix(5, 0) }
			err := f.s.Connect(t.Context(), tc.token)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err=%v want %v", err, tc.want)
			}
			c := f.s.Status()
			if c.Connected != (tc.want == nil) {
				t.Fatalf("connected=%v", c.Connected)
			}
			if err != nil && strings.Contains(err.Error(), tc.token) {
				t.Fatal("the error repeats the token")
			}
			if tc.want == nil && (c.ConnectedAt.AsTime().Unix() != 5 || (c.ExpiresAt != nil) != (tc.ends != "") || tc.ends != "" && c.ExpiresAt.AsTime().Format(time.DateOnly) != tc.ends) {
				t.Fatalf("status=%v", c)
			}
		})
	}
}

// Başarısız bağlanma çalışan bağlantıyı bozmaz.
func TestFailedConnectKeepsTheOldToken(t *testing.T) {
	f := newLab(t, true)
	if err := f.s.Connect(t.Context(), testToken+"x"); err == nil {
		t.Fatal("expected failure")
	}
	f.on("token "+testRepo, 200, `{"id":7,"visibility":"private"}`)
	if id, err := f.s.RepositoryID(t.Context(), "ben", "app"); err != nil || id != 7 {
		t.Fatalf("%d %v", id, err)
	}
}

func TestDisconnect(t *testing.T) {
	f := newLab(t, true)
	for range 2 {
		if err := f.s.Disconnect(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(f.s.path); !os.IsNotExist(err) || f.s.Status().Connected {
			t.Fatal("token left behind")
		}
	}
}

func TestBrokenStateIsNotAConnection(t *testing.T) {
	f := newLab(t, false)
	for _, raw := range []string{"{", `{"version":2,"token":"` + testToken + `"}`, `{"version":1,"token":"x y"}`} {
		if err := os.WriteFile(f.s.path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if f.s.Status().Connected {
			t.Errorf("connected with %s", raw)
		}
	}
}
