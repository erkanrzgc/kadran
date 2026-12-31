// Package gitlab, kadran-git'in gitlab.com ile konuşan kısmıdır (K-215).
//
// Kullanıcının ürettiği ince ayarlı anahtar yalnız burada durur. Karar, hata ve
// durum dosyası kuralları internal/github ile ortaktır.
package gitlab

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/erkanrzgc/kadran/internal/githost"
	"github.com/erkanrzgc/kadran/internal/github"
	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

const maxBranches = 100

var errBadRef = errors.New("gitlab: invalid repository, branch or commit")

// Service, kadran-git'in GitLab yüzü. Anahtar ve yanıt gövdeleri dışına çıkmaz.
type Service struct {
	path string
	base string
	http *http.Client
	now  func() time.Time

	mu sync.Mutex
	// rejected, GitLab'ın geri çevirdiği anahtar: yeniden gönderilmez. Diske
	// yazılmaz; hizmet yeniden başlarsa ilk istekte yeniden öğrenilir.
	rejected string
}

// New, bağlantıyı path'teki dosyada tutan hizmeti kurar.
func New(path string) *Service {
	return &Service{path: path, base: defaultBase, http: newHTTP(), now: time.Now}
}

// token, gönderilebilir anahtarı verir. reconnect, anahtar var ama GitLab onu
// kabul etmiyor demektir.
func (s *Service) token() (token string, reconnect bool) {
	st, ok := loadState(s.path)
	if !ok {
		return "", false
	}
	if s.dead(st) {
		return "", true
	}
	return st.Token, false
}

func (s *Service) dead(st state) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return st.Token == s.rejected || !st.ExpiresAt.IsZero() && !s.now().Before(st.ExpiresAt)
}

// Status bağlantı durumunu verir; GitLab'a sormaz.
func (s *Service) Status() *pb.GitLabConnection {
	st, ok := loadState(s.path)
	if !ok {
		return &pb.GitLabConnection{}
	}
	c := &pb.GitLabConnection{Connected: true, ConnectedAt: timestamppb.New(st.ConnectedAt), ReconnectRequired: s.dead(st)}
	if !st.ExpiresAt.IsZero() {
		c.ExpiresAt = timestamppb.New(st.ExpiresAt)
	}
	return c
}

// get isteği anahtarla atar; anahtar yoksa ya da reddedilirse anonim dener:
// herkese açık proje bağlantı bitince de okunabilir kalır. Başarıda gövdeyi
// çağıran kapatır.
func (s *Service) get(ctx context.Context, path string) (*http.Response, error) {
	token, reconnect := s.token()
	resp, err := s.try(ctx, path, token)
	if token != "" && errors.Is(err, github.ErrUnauthorized) {
		s.mu.Lock()
		s.rejected = token
		s.mu.Unlock()
		token, reconnect = "", true
		resp, err = s.try(ctx, path, "")
	}
	if token == "" && (errors.Is(err, github.ErrNotFound) || errors.Is(err, github.ErrUnauthorized) || errors.Is(err, github.ErrForbidden)) {
		// GitLab okunamayan projeye de "yok" der; anahtarsızken doğru cümle "bağlan"dır.
		if reconnect {
			return nil, github.ErrReconnect
		}
		return nil, github.ErrNotConnected
	}
	return resp, err
}

func (s *Service) try(ctx context.Context, path, token string) (*http.Response, error) {
	resp, err := s.send(ctx, path, token)
	if err != nil {
		return nil, err
	}
	if err := statusError(resp); err != nil {
		_ = resp.Body.Close()
		return nil, err
	}
	return resp, nil
}

func (s *Service) getJSON(ctx context.Context, path string, out any) (http.Header, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	resp, err := s.get(ctx, path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.Header, decode(resp.Body, out)
}

// ValidRepoRef, sahip ve depo adının yola güvenle girdiğini söyler.
func (s *Service) ValidRepoRef(owner, repo string) bool {
	return githost.Repo{Host: githost.GitLab, Owner: owner, Name: repo}.Valid()
}

// projectPath, "ad/depo"yu tek yol parçası olarak kaçırır: GitLab proje
// kimliği yerine bunu kabul eder.
func (s *Service) projectPath(owner, repo string) (string, error) {
	if !s.ValidRepoRef(owner, repo) {
		return "", errBadRef
	}
	return "/projects/" + url.PathEscape(owner+"/"+repo), nil
}

type project struct {
	ID         int64  `json:"id"`
	Visibility string `json:"visibility"`
	// CodeAccess yalnız üyenin yanıtında var: "private" ise herkese açık
	// projenin kodu yalnız üyelere açıktır.
	CodeAccess string `json:"repository_access_level"`
}

func (s *Service) project(ctx context.Context, owner, repo string) (project, error) {
	path, err := s.projectPath(owner, repo)
	if err != nil {
		return project{}, err
	}
	var p project
	if _, err := s.getJSON(ctx, path, &p); err != nil {
		return project{}, err
	}
	if p.ID <= 0 || p.Visibility == "" {
		return project{}, errResponse
	}
	return p, nil
}

// Decide, deponun derlemede hangi yoldan geleceğini söyler. Herkese açık olan
// Docker'ın git'iyle iner (NotConnected); okunamayan da o yola gider ama
// NotCovered ile, çünkü yürütücü başarısız derlemeye o zaman "Kadran'la paylaş"
// ipucunu ekler.
func (s *Service) Decide(ctx context.Context, owner, repo string) (github.Decision, error) {
	p, err := s.project(ctx, owner, repo)
	switch {
	case errors.Is(err, github.ErrNotFound), errors.Is(err, github.ErrForbidden), errors.Is(err, github.ErrNotConnected), errors.Is(err, github.ErrReconnect):
		return github.DecisionNotCovered, nil
	case err != nil:
		return github.DecisionNotConnected, err
	case p.Visibility == "public" && p.CodeAccess != "private":
		return github.DecisionNotConnected, nil
	}
	return github.DecisionArchive, nil
}

// RepositoryID, adın şu anda gösterdiği projenin kimliğini okur.
func (s *Service) RepositoryID(ctx context.Context, owner, repo string) (int64, error) {
	p, err := s.project(ctx, owner, repo)
	return p.ID, err
}

type branch struct {
	Name   string `json:"name"`
	Commit struct {
		ID   string    `json:"id"`
		Date time.Time `json:"committed_date"`
	} `json:"commit"`
}

func (b branch) valid() bool { return github.ValidBranch(b.Name) && github.ValidSHA(b.Commit.ID) }

// ResolveBranch, dalın ucundaki commit'i verir. Çağıran adın önüne
// her zaman "heads/" koyar (GitHub'da etiketle karışmasın diye); adı "heads/x"
// olan dal bu yüzden "heads/heads/x" gelir.
func (s *Service) ResolveBranch(ctx context.Context, owner, repo, name string) (string, error) {
	path, err := s.projectPath(owner, repo)
	if err != nil {
		return "", err
	}
	if !github.ValidBranch(name) {
		return "", errBadRef
	}
	name = strings.TrimPrefix(name, "heads/")
	var b branch
	if _, err := s.getJSON(ctx, path+"/repository/branches/"+url.PathEscape(name), &b); err != nil {
		return "", err
	}
	if b.Name != name || !b.valid() {
		return "", errResponse
	}
	return b.Commit.ID, nil
}

// ListBranches, dalları son commit'i en yeni olandan başlayarak verir; en çok 100.
func (s *Service) ListBranches(ctx context.Context, owner, repo string) (*pb.ListBranchesResponse, error) {
	path, err := s.projectPath(owner, repo)
	if err != nil {
		return nil, err
	}
	var list []branch
	header, err := s.getJSON(ctx, path+"/repository/branches?per_page=100", &list)
	if err != nil {
		return nil, err
	}
	if list == nil || len(list) > maxBranches {
		return nil, errResponse
	}
	slices.SortStableFunc(list, func(a, b branch) int { return b.Commit.Date.Compare(a.Commit.Date) })
	out := &pb.ListBranchesResponse{Truncated: header.Get("X-Next-Page") != ""}
	seen := map[string]bool{}
	for _, b := range list {
		if seen[b.Name] || !b.valid() || b.Commit.Date.IsZero() {
			return nil, errResponse
		}
		seen[b.Name] = true
		out.Branches = append(out.Branches, &pb.GitBranch{Name: b.Name, CommitSha: b.Commit.ID})
	}
	return out, nil
}

// Tarball, commit'in tar.gz arşivini açar.
func (s *Service) Tarball(ctx context.Context, owner, repo, sha string) (io.ReadCloser, error) {
	path, err := s.projectPath(owner, repo)
	if err != nil {
		return nil, err
	}
	if !github.ValidSHA(sha) {
		return nil, errBadRef
	}
	resp, err := s.get(ctx, path+"/repository/archive.tar.gz?sha="+sha)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// BuildArchive, Kadran'ın Dockerfile'ını yazdığı deponun arşivi (K-209). GitLab'da
// herkese açık ve özel depo aynı uç noktadan gelir.
func (s *Service) BuildArchive(ctx context.Context, owner, repo, sha string) (io.ReadCloser, error) {
	return s.Tarball(ctx, owner, repo, sha)
}
