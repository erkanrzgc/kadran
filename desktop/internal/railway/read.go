package railway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/erkanrzgc/kadran/desktop/internal/toolrun"
)

// Ref, bir servisi bir ortamda tanımlar. Üçü de her çağrıda verilir: eksik olanı araç
// klasöre bağlı projeden tamamlar ve başka bir uygulamaya dokunabilir.
type Ref struct{ Project, Environment, Service string }

type ServiceList struct {
	Services   []Service `json:"services"`
	Incomplete bool      `json:"incomplete"`
}

type Service struct {
	Key          string `json:"key"`
	Name         string `json:"name"`
	Project      string `json:"project"`
	Environment  string `json:"environment"`
	Address      string `json:"address"`
	State        string `json:"state"`
	Stopped      bool   `json:"stopped"`
	DeployedAt   int64  `json:"deployedAt"`
	DeploymentID string `json:"-"`
	Ref          Ref    `json:"-"`
}

type Deployment struct {
	ID            string `json:"id"`
	State         string `json:"state"`
	CreatedAt     int64  `json:"createdAt"`
	CommitMessage string `json:"commitMessage"`
}

type LogLine struct {
	At      int64  `json:"at"`
	Message string `json:"message"`
}

const (
	maxPlaces      = 40
	parallelReads  = 4
	maxName        = 100
	maxLogMessage  = 4000
	deploymentRows = "20"
	logRows        = "200"
)

var idPattern = regexp.MustCompile("^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$")
var statePattern = regexp.MustCompile("^[A-Z][A-Z_]{0,39}$")

func (r Ref) valid() bool {
	return idPattern.MatchString(r.Project) && idPattern.MatchString(r.Environment) && idPattern.MatchString(r.Service)
}

func (r Ref) key() string { return r.Project + "/" + r.Environment + "/" + r.Service }

func (r Ref) flags() []string {
	return []string{"--project", r.Project, "--environment", r.Environment, "--service", r.Service}
}

type place struct{ projectID, project, environmentID, environment string }

// Services, hesabın bütün projelerindeki servisleri okur. Bir ortam okunamazsa ötekiler
// yine gösterilir ve liste eksik işaretlenir.
func Services(ctx context.Context) (ServiceList, error) {
	b, e := read(ctx, "list", "--json")
	if e != nil {
		return ServiceList{}, e
	}
	places, incomplete, e := parsePlaces(b)
	if e != nil {
		return ServiceList{}, e
	}
	parts := make([]ServiceList, len(places))
	errs := make([]error, len(places))
	slots := make(chan struct{}, parallelReads)
	var wait sync.WaitGroup
	for i, at := range places {
		wait.Add(1)
		go func() {
			defer wait.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			parts[i], errs[i] = servicesAt(ctx, at)
		}()
	}
	wait.Wait()
	out := ServiceList{Services: []Service{}, Incomplete: incomplete}
	failed := 0
	for i := range places {
		if errors.Is(errs[i], ErrNotSignedIn) || errors.Is(errs[i], ErrCancelled) {
			return ServiceList{}, errs[i]
		}
		if errs[i] != nil {
			failed++
			out.Incomplete = true
			continue
		}
		out.Services = append(out.Services, parts[i].Services...)
		out.Incomplete = out.Incomplete || parts[i].Incomplete
	}
	if failed > 0 && failed == len(places) {
		return ServiceList{}, errs[0]
	}
	return out, nil
}

// Current, işlemden hemen önce servisin son halini okur. Proje ve ortam adları da yeniden
// okunur: onay kutusu eski adı göstermemeli.
func Current(ctx context.Context, known Service) (Service, error) {
	if !known.Ref.valid() {
		return Service{}, ErrInvalid
	}
	b, e := read(ctx, "list", "--json")
	if e != nil {
		return Service{}, e
	}
	places, _, e := parsePlaces(b)
	if e != nil {
		return Service{}, e
	}
	i := slices.IndexFunc(places, func(p place) bool {
		return p.projectID == known.Ref.Project && p.environmentID == known.Ref.Environment
	})
	if i < 0 {
		return Service{}, ErrStale
	}
	list, e := servicesAt(ctx, places[i])
	if e != nil {
		return Service{}, e
	}
	for _, s := range list.Services {
		if s.Ref == known.Ref {
			return s, nil
		}
	}
	return Service{}, ErrStale
}

func servicesAt(ctx context.Context, at place) (ServiceList, error) {
	b, e := read(ctx, "service", "list", "--project", at.projectID, "--environment", at.environmentID, "--json")
	if e != nil {
		return ServiceList{}, e
	}
	return parseServices(b, at)
}

type edges[T any] struct{ Edges []struct{ Node T } }

func parsePlaces(b []byte) ([]place, bool, error) {
	var rows []struct {
		ID, Name     string
		DeletedAt    *string
		Environments edges[struct {
			ID, Name  string
			CanAccess *bool
		}]
	}
	if !utf8.Valid(b) || json.Unmarshal(b, &rows) != nil || rows == nil {
		return nil, false, ErrResponse
	}
	var out []place
	incomplete := false
	for _, p := range rows {
		if p.DeletedAt != nil {
			continue
		}
		if !idPattern.MatchString(p.ID) || !validName(p.Name) {
			incomplete = true
			continue
		}
		for _, env := range p.Environments.Edges {
			n := env.Node
			if !idPattern.MatchString(n.ID) || !validName(n.Name) || n.CanAccess != nil && !*n.CanAccess || len(out) == maxPlaces {
				incomplete = true
				continue
			}
			out = append(out, place{p.ID, p.Name, n.ID, n.Name})
		}
	}
	return out, incomplete, nil
}

func parseServices(b []byte, at place) (ServiceList, error) {
	var rows []struct {
		ID, Name, Status, URL string
		DeploymentStopped     bool
		LatestDeployment      *struct{ ID, CreatedAt string }
	}
	if !utf8.Valid(b) || json.Unmarshal(b, &rows) != nil || rows == nil {
		return ServiceList{}, ErrResponse
	}
	out := ServiceList{Services: make([]Service, 0, len(rows))}
	seen := map[string]bool{}
	for _, row := range rows {
		ref := Ref{at.projectID, at.environmentID, row.ID}
		if !ref.valid() || !validName(row.Name) || seen[row.ID] || row.Status != "" && !statePattern.MatchString(row.Status) {
			out.Incomplete = true
			continue
		}
		s := Service{Key: ref.key(), Ref: ref, Name: row.Name, Project: at.project, Environment: at.environment,
			Address: host(row.URL), State: row.Status, Stopped: row.DeploymentStopped}
		if d := row.LatestDeployment; d != nil {
			created, ok := millis(d.CreatedAt)
			if !ok || !idPattern.MatchString(d.ID) {
				out.Incomplete = true
				continue
			}
			s.DeploymentID, s.DeployedAt = d.ID, created
		}
		seen[row.ID] = true
		out.Services = append(out.Services, s)
	}
	return out, nil
}

// Deployments, son yayınları yeniden eskiye verir. Yanıttaki commit yazarı alınmaz.
func Deployments(ctx context.Context, ref Ref) ([]Deployment, error) {
	if !ref.valid() {
		return nil, ErrInvalid
	}
	b, e := read(ctx, append(append([]string{"deployment", "list"}, ref.flags()...), "--limit", deploymentRows, "--json")...)
	if e != nil {
		return nil, e
	}
	return parseDeployments(b)
}

func parseDeployments(b []byte) ([]Deployment, error) {
	var rows []struct {
		ID, Status, CreatedAt string
		Meta                  struct{ CommitMessage string }
	}
	if !utf8.Valid(b) || json.Unmarshal(b, &rows) != nil || rows == nil {
		return nil, ErrResponse
	}
	out := make([]Deployment, 0, len(rows))
	seen := map[string]bool{}
	for _, row := range rows {
		created, ok := millis(row.CreatedAt)
		if !ok || !idPattern.MatchString(row.ID) || !statePattern.MatchString(row.Status) || seen[row.ID] {
			return nil, ErrResponse
		}
		seen[row.ID] = true
		message, _, _ := strings.Cut(strings.NewReplacer("\r", "\n", "\u2028", "\n", "\u2029", "\n").Replace(row.Meta.CommitMessage), "\n")
		out = append(out, Deployment{ID: row.ID, State: row.Status, CreatedAt: created, CommitMessage: message})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out, nil
}

// Logs, çalışan yayının son satırlarını okur; izlemez ve diske yazmaz.
func Logs(ctx context.Context, ref Ref) ([]LogLine, error) {
	if !ref.valid() {
		return nil, ErrInvalid
	}
	b, e := read(ctx, append(append([]string{"logs"}, ref.flags()...), "--deployment", "--lines", logRows, "--json")...)
	if e != nil {
		return nil, e
	}
	return parseLogs(b)
}

func parseLogs(b []byte) ([]LogLine, error) {
	out := []LogLine{}
	for _, line := range bytes.Split(b, []byte("\n")) {
		if line = bytes.TrimSpace(line); len(line) == 0 {
			continue
		}
		var row struct{ Timestamp, Message string }
		if !utf8.Valid(line) || json.Unmarshal(line, &row) != nil {
			return nil, ErrResponse
		}
		at, ok := millis(row.Timestamp)
		if !ok {
			return nil, ErrResponse
		}
		out = append(out, LogLine{At: at, Message: plain(row.Message)})
	}
	return out, nil
}

// DeployLatest, bağlı kaynağın son halini derleyip yayınlar. --from-source olmadan araç
// eski derlemeyi yeniden başlatırdı.
func DeployLatest(ctx context.Context, ref Ref) error {
	return change(ctx, ref, "redeploy", "--from-source")
}

func Restart(ctx context.Context, ref Ref) error { return change(ctx, ref, "restart") }

func change(ctx context.Context, ref Ref, action string, extra ...string) error {
	if !ref.valid() {
		return ErrInvalid
	}
	args := append(append([]string{action}, ref.flags()...), extra...)
	return write(ctx, append(args, "--yes", "--json")...)
}

func validName(s string) bool {
	return s != "" && utf8.RuneCountInString(s) <= maxName && strings.IndexFunc(s, unprintable) < 0
}

func unprintable(r rune) bool { return !unicode.IsPrint(r) }

func plain(s string) string {
	s = strings.Map(func(r rune) rune {
		if r != '\t' && r != '\n' && unprintable(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > maxLogMessage {
		return string(r[:maxLogMessage]) + "…"
	}
	return s
}

func millis(s string) (int64, bool) {
	t, e := time.Parse(time.RFC3339, s)
	return t.UnixMilli(), e == nil && t.UnixMilli() > 0
}

func host(raw string) string {
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.User != nil || !toolrun.ValidHost(u.Host) {
		return ""
	}
	return u.Host
}
