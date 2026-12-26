package vercel

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

type ProjectList struct {
	Projects   []Project `json:"projects"`
	Incomplete bool      `json:"incomplete"`
}
type Project struct {
	AutoAssignCustomDomains *bool       `json:"autoAssignCustomDomains,omitempty"`
	ID                      string      `json:"id"`
	Name                    string      `json:"name"`
	Address                 string      `json:"address"`
	Production              *Deployment `json:"production"`
}
type Deployment struct {
	ID               string `json:"id"`
	State            string `json:"state"`
	CreatedAt        int64  `json:"createdAt"`
	CommitMessage    string `json:"commitMessage"`
	RollbackEligible bool   `json:"rollbackEligible"`
}

var namePattern = regexp.MustCompile("^[A-Za-z0-9_][A-Za-z0-9_-]{0,99}$")
var projectPattern = regexp.MustCompile("^[A-Za-z0-9_][A-Za-z0-9_.-]{0,99}$")
var hostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)+$`)

func validID(s, prefix string) bool {
	return strings.HasPrefix(s, prefix) && namePattern.MatchString(strings.TrimPrefix(s, prefix))
}

func Projects(ctx context.Context) (ProjectList, error) {
	b, e := run(ctx, "api", "/v9/projects?limit=100", "--raw", "--no-color", "--non-interactive")
	if e != nil {
		return ProjectList{}, e
	}
	return parseProjects(b)
}

type wireDeployment struct {
	ID, UID, ReadyState, State, Target string
	CreatedAt, Created                 int64
	Alias                              []json.RawMessage
	Meta                               struct{ GithubCommitMessage string }
}

type optionalBool struct{ value *bool }

func (f *optionalBool) UnmarshalJSON(raw []byte) error {
	if f.value != nil || string(raw) == "null" {
		return ErrResponse
	}
	return json.Unmarshal(raw, &f.value)
}

type wireProject struct {
	AutoAssignCustomDomains optionalBool
	ID, Name                string
	Targets                 struct{ Production *wireDeployment }
}

// encoding/json yinelenen anahtarda önceki listeyi boş bir diziyle ezebilir.
type singleList[T any] []T

func (l *singleList[T]) UnmarshalJSON(b []byte) error {
	if *l != nil || string(b) == "null" {
		return ErrResponse
	}
	return json.Unmarshal(b, (*[]T)(l))
}

func parseProjects(b []byte) (ProjectList, error) {
	var r struct {
		Projects   singleList[json.RawMessage]
		Pagination struct {
			Next  json.RawMessage
			Count *int
		}
	}
	if !utf8.Valid(b) || json.Unmarshal(b, &r) != nil || r.Projects == nil || len(r.Projects) > 100 || r.Pagination.Next == nil {
		return ProjectList{}, ErrResponse
	}
	var next *int64
	if json.Unmarshal(r.Pagination.Next, &next) != nil || r.Pagination.Count != nil && *r.Pagination.Count != len(r.Projects) {
		return ProjectList{}, ErrResponse
	}
	out := ProjectList{Projects: make([]Project, 0, len(r.Projects)), Incomplete: next != nil}
	seen := map[string]bool{}
	for _, raw := range r.Projects {
		var w wireProject
		if json.Unmarshal(raw, &w) != nil || !validID(w.ID, "prj_") || !projectPattern.MatchString(w.Name) || seen[w.Name] || seen["/"+w.ID] {
			out.Incomplete = true
			continue
		}
		p := Project{ID: w.ID, Name: w.Name, AutoAssignCustomDomains: w.AutoAssignCustomDomains.value}
		if v := w.Targets.Production; v != nil {
			d, ok := v.decode()
			if !ok {
				out.Incomplete = true
				continue
			}
			p.Production = &d
			for _, alias := range v.Alias {
				var a string
				if json.Unmarshal(alias, &a) != nil || !ValidHost(a) {
					continue
				}
				if p.Address == "" || strings.HasSuffix(strings.ToLower(p.Address), ".vercel.app") && !strings.HasSuffix(strings.ToLower(a), ".vercel.app") {
					p.Address = a
				}
			}
		}
		seen[w.Name], seen["/"+w.ID] = true, true
		out.Projects = append(out.Projects, p)
	}
	return out, nil
}

func ValidHost(a string) bool { return len(a) <= 253 && hostPattern.MatchString(a) }

func (v wireDeployment) decode() (Deployment, bool) {
	if v.ID != "" && v.UID != "" && v.ID != v.UID {
		return Deployment{}, false
	}
	if v.ID == "" {
		v.ID = v.UID
	}
	if v.CreatedAt == 0 {
		v.CreatedAt = v.Created
	}
	if v.ReadyState == "" {
		v.ReadyState = v.State
	}
	if !validID(v.ID, "dpl_") || v.CreatedAt <= 0 || !namePattern.MatchString(v.ReadyState) || v.Target != "" && v.Target != "production" {
		return Deployment{}, false
	}
	msg := v.Meta.GithubCommitMessage
	if i := strings.IndexAny(msg, "\r\n\u2028\u2029"); i >= 0 {
		msg = msg[:i]
	}
	return Deployment{ID: v.ID, CreatedAt: v.CreatedAt, State: v.ReadyState, CommitMessage: msg}, true
}

// Güncel kimlik arayüzden alınmaz. Liste okunduktan sonra canlı hedef yeniden sorgulanır.
func Deployments(ctx context.Context, projectName string) ([]Deployment, error) {
	rows, err := ProductionHistory(ctx, projectName)
	return rows[:min(20, len(rows))], err
}

// Canlıya alma için eşit zamanlı adaylar görünüm sınırında kesilmez.
func ProductionHistory(ctx context.Context, projectName string) ([]Deployment, error) {
	if !projectPattern.MatchString(projectName) {
		return nil, ErrInvalidName
	}
	b, e := run(ctx, "ls", projectName, "--environment", "production", "--format", "json", "--no-color", "--non-interactive")
	if e != nil {
		return nil, e
	}
	rows, e := parseHistory(b)
	if e != nil {
		return nil, e
	}
	p, e := Projects(ctx)
	if e != nil {
		return nil, e
	}
	for _, site := range p.Projects {
		if site.Name == projectName {
			if site.Production != nil {
				if len(rows) == 0 {
					return nil, ErrResponse
				}
				markPrevious(rows, *site.Production)
			}
			break
		}
	}
	return rows, nil
}

func parseHistory(b []byte) ([]Deployment, error) {
	var r struct{ Deployments singleList[wireDeployment] }
	if !utf8.Valid(b) || json.Unmarshal(b, &r) != nil || r.Deployments == nil {
		return nil, ErrResponse
	}
	rows := make([]Deployment, 0, len(r.Deployments))
	seen := map[string]bool{}
	for _, v := range r.Deployments {
		d, ok := v.decode()
		if !ok || seen[d.ID] || v.Target != "production" {
			return nil, ErrResponse
		}
		seen[d.ID] = true
		rows = append(rows, d)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].CreatedAt > rows[j].CreatedAt })
	return rows, nil
}

func markPrevious(rows []Deployment, current Deployment) {
	found := false
	for i, d := range rows {
		if d.ID == current.ID {
			found = d.State == "READY" && current.State == "READY" && d.CreatedAt == current.CreatedAt && uniqueTime(rows, i)
			continue
		}
		if found && d.State == "READY" {
			if d.CreatedAt < current.CreatedAt && uniqueTime(rows, i) {
				rows[i].RollbackEligible = true
			}
			return
		}
	}
}

func uniqueTime(rows []Deployment, i int) bool {
	return (i == 0 || rows[i-1].CreatedAt != rows[i].CreatedAt) && (i+1 == len(rows) || rows[i+1].CreatedAt != rows[i].CreatedAt)
}
