package fleet

import (
	"encoding/json"
	"regexp"
	"time"

	"github.com/erkanrzgc/kadran/desktop/internal/guard"
	"github.com/erkanrzgc/kadran/desktop/internal/site"
	"github.com/erkanrzgc/kadran/internal/githost"
	"github.com/erkanrzgc/kadran/internal/imageref"
)

type Snapshot struct {
	Apps      *List[App]      `json:"apps,omitempty"`
	Databases *List[Database] `json:"databases,omitempty"`
	Alarms    *List[Alarm]    `json:"alarms,omitempty"`
}

type List[T any] struct {
	Seen time.Time `json:"seen"`
	Rows []T       `json:"rows"`
}

type App struct {
	Name         string `json:"name"`
	Domain       string `json:"domain"`
	Branch       string `json:"branch"`
	Repository   string `json:"repository"`
	Replicas     uint32 `json:"replicas"`
	ReleaseCount uint32 `json:"releaseCount"`
	// Host yalnız gitlab.com için dolar: arayüz satıra doğru logoyu koyar (K-215).
	Host string `json:"host,omitempty"`
	// Uyuyabilen uygulama kayıtlı listede de denetlenmez (K-204).
	SleepAfter uint32 `json:"sleepAfter,omitempty"`
	// Asıl uygulama; doluysa satır bir dal önizlemesidir (K-202).
	PreviewOf string   `json:"previewOf,omitempty"`
	Last      *Release `json:"last,omitempty"`
}

type Release struct {
	Time   time.Time `json:"time"`
	State  string    `json:"state"`
	Commit string    `json:"commit"`
}

type Database struct {
	ID     string  `json:"id"`
	Engine string  `json:"engine"`
	State  string  `json:"state"`
	Memory uint64  `json:"memory,string"`
	Last   *Backup `json:"last,omitempty"`
}

type Backup struct {
	Name string `json:"name"`
	Size uint64 `json:"size,string"`
}

type Alarm struct {
	Kind     string `json:"kind"`
	Target   string `json:"target"`
	Severity string `json:"severity"`
	Since    int64  `json:"since_unix,string"`
}

var repo = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,99}$`)

// source, uygulamanın depo adı ya da hazır imajının tam adıdır (K-200).
func source(s string) bool {
	if repo.MatchString(s) {
		return true
	}
	ref, err := imageref.Parse(s)
	return err == nil && ref.String() == s
}

var commit = regexp.MustCompile(`^[0-9a-f]{7}$`)
var fingerprint = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)

func validID(id string) bool { v, e := guard.AppID(id); return e == nil && v == id }

func (a App) valid() bool {
	if !validID(a.Name) || a.PreviewOf != "" && !validID(a.PreviewOf) || a.Domain != "" && !site.Valid(a.Domain) || !guard.BranchPattern.MatchString(a.Branch) || !source(a.Repository) || a.Host != "" && a.Host != githost.GitLab || a.Replicas < 1 || a.Replicas > 64 {
		return false
	}
	r := a.Last
	if r == nil {
		return a.ReleaseCount == 0
	}
	return a.ReleaseCount > 0 && r.Time.Unix() > 0 && commit.MatchString(r.Commit) && (r.State == "built" || r.State == "building" || r.State == "failed")
}

func (d Database) valid() bool {
	if !validID(d.ID) || d.Engine != "db" && d.Engine != "redis" {
		return false
	}
	if d.Last != nil {
		v, e := time.Parse("20060102T150405Z", d.Last.Name)
		if e != nil || v.Unix() <= 0 || len(d.Last.Name) != 16 {
			return false
		}
	}
	switch d.State {
	case "running", "stopped", "creating", "deleting":
		return true
	}
	return false
}

func (a Alarm) valid() bool {
	if a.Since <= 0 || a.Since > 253402300799 || a.Severity != "ALARM_SEVERITY_WARNING" && a.Severity != "ALARM_SEVERITY_CRITICAL" {
		return false
	}
	switch a.Kind {
	case "login_lockout", "login_recovery":
		return fingerprint.MatchString(a.Target)
	case "auto_deploy_failed":
		return validID(a.Target)
	case "heal_exhausted", "app_crashing", "app_slow", "backup_failed", "proxy_unreconciled", "disk_low", "database_down", "database_backup", "redis_down", "redis_backup", "app_backup", "part_down":
		return validID(a.Target) || a.Target == "kadran.db"
	}
	return false
}

func validList[T interface{ valid() bool }](l *List[T], now time.Time) bool {
	if l == nil {
		return true
	}
	if l.Rows == nil || l.Seen.Unix() <= 0 || l.Seen.After(now) {
		return false
	}
	for _, r := range l.Rows {
		if !r.valid() {
			return false
		}
	}
	return true
}

func (s Snapshot) valid(now time.Time) bool {
	return validList(s.Apps, now) && validList(s.Databases, now) && validList(s.Alarms, now)
}

type engine struct {
	State  string  `json:"state"`
	Memory *uint64 `json:"memory,string"`
	Last   *Backup `json:"last"`
}

// Canlı yanıttan yalnız izinli alanları al. Eksik liste boş liste değildir.
func (s *Snapshot) project(method string, raw []byte, now time.Time) bool {
	var header struct{ Incomplete bool }
	if json.Unmarshal(raw, &header) != nil || header.Incomplete {
		return false
	}
	switch method {
	case "apps.overview":
		var v struct {
			Apps []struct {
				App
				State string
				Count *uint32 `json:"releaseCount"`
			}
		}
		if json.Unmarshal(raw, &v) != nil || v.Apps == nil {
			return false
		}
		rows := make([]App, 0, len(v.Apps))
		seen := map[string]bool{}
		for _, a := range v.Apps {
			if a.Count == nil || seen[a.Name] {
				return false
			}
			seen[a.Name] = true
			switch a.State {
			case "never":
				if *a.Count != 0 {
					return false
				}
			case "live", "inactive", "unknown", "outside_history":
				if a.Last == nil {
					return false
				}
			default:
				return false
			}
			row := App{Name: a.Name, Domain: a.Domain, Branch: a.Branch, Repository: a.Repository, Host: a.Host, Replicas: a.Replicas, ReleaseCount: *a.Count, SleepAfter: a.SleepAfter, PreviewOf: a.PreviewOf}
			if r := a.Last; r != nil {
				row.Last = &Release{Time: r.Time, State: r.State, Commit: r.Commit}
			}
			rows = append(rows, row)
		}
		s.Apps = &List[App]{now, rows}
	case "databases.list":
		var v struct {
			Apps []struct {
				ID        string
				DB, Redis engine
			}
		}
		if json.Unmarshal(raw, &v) != nil || v.Apps == nil {
			return false
		}
		rows := []Database{}
		for _, a := range v.Apps {
			if !validID(a.ID) {
				return false
			}
			for _, kind := range []string{"db", "redis"} {
				d := a.DB
				if kind == "redis" {
					d = a.Redis
				}
				if d.State == "absent" {
					continue
				}
				if d.Memory == nil {
					return false
				}
				row := Database{ID: a.ID, Engine: kind, State: d.State, Memory: *d.Memory}
				if l := d.Last; l != nil {
					row.Last = &Backup{Name: l.Name, Size: l.Size}
				}
				rows = append(rows, row)
			}
		}
		s.Databases = &List[Database]{now, rows}
	case "alarms.list":
		var v struct{ Alarms []Alarm }
		if json.Unmarshal(raw, &v) != nil || v.Alarms == nil {
			return false
		}
		rows := make([]Alarm, 0, len(v.Alarms))
		for _, a := range v.Alarms {
			rows = append(rows, Alarm{Kind: a.Kind, Target: a.Target, Severity: a.Severity, Since: a.Since})
		}
		s.Alarms = &List[Alarm]{now, rows}
	default:
		return false
	}
	return s.valid(now)
}
