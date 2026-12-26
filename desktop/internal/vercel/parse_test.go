package vercel

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestProjectShape(t *testing.T) {
	for _, s := range []string{
		`{"projects":[],"pagination":{"count":1,"next":null}}`,
		`{"projects":[{}],"projects":[],"pagination":{"next":null}}`,
		`{"projects":{},"pagination":{"next":null}}`,
	} {
		if _, err := parseProjects([]byte(s)); !errors.Is(err, ErrResponse) {
			t.Errorf("accepted %s", s)
		}
	}
	p, e := parseProjects([]byte(`{"projects":[],"pagination":{"next":null}}`))
	if e != nil || p.Incomplete || p.Projects == nil {
		t.Fatal(p, e)
	}
	p, e = parseProjects([]byte(`{"projects":[],"pagination":{"next":42}}`))
	if e != nil || !p.Incomplete {
		t.Fatal(p, e)
	}
	s := strings.Replace(sites, `"example.org","other.org"`, `"y.vercel.app"`, 1)
	p, e = parseProjects([]byte(s))
	if e != nil || p.Projects[0].Address != "x.vercel.app" {
		t.Fatal(p, e)
	}
}

func TestHistoryShape(t *testing.T) {
	for _, s := range []string{
		"{}", `{"deployments":null}`, history[:len(history)-1],
		strings.Replace(history, "production", "preview", 1),
		strings.Replace(history, "dpl_new", "dpl_now", 1),
		strings.Replace(history, "dpl_old", "-flag", 1),
		strings.Replace(history, `"uid":"dpl_old"`, `"uid":"dpl_old","id":"dpl_other"`, 1),
	} {
		if _, e := parseHistory([]byte(s)); !errors.Is(e, ErrResponse) {
			t.Errorf("accepted %s", s)
		}
	}
	var parts []string
	for i := 1; i <= 25; i++ {
		parts = append(parts, fmt.Sprintf(`{"uid":"dpl_%d","state":"READY","created":%d,"target":"production"}`, i, i))
	}
	install(t)
	t.Setenv("HISTORY", `{"deployments":[`+strings.Join(parts, ",")+"]}")
	rows, e := Deployments(t.Context(), "my-site")
	if e != nil || len(rows) != 20 || rows[0].CreatedAt != 25 {
		t.Fatal(rows, e)
	}
}

func TestUncertainTarget(t *testing.T) {
	for _, s := range []string{
		strings.Replace(history, "dpl_now", "dpl_missing", 1),
		strings.Replace(history, "10,", "20,", 1),
		strings.Replace(history, "50,", "40,", 1),
		strings.Replace(history, `"created":20,"target":"production"`, `"created":20`, 1),
	} {
		rows, e := parseHistory([]byte(s))
		if errors.Is(e, ErrResponse) {
			continue
		}
		markPrevious(rows, Deployment{ID: "dpl_now", State: "READY", CreatedAt: 40})
		for _, d := range rows {
			if d.RollbackEligible {
				t.Errorf("ambiguous: %v", rows)
			}
		}
	}
}

func TestAssignment(t *testing.T) {
	if !errors.Is(writeError("To rollback further than the previous production deployment, upgrade to pro."), ErrPlan) {
		t.Fatal("plan")
	}
	for _, x := range []string{"", "true", "false", "null", "0", `"FALSE"`} {
		field := ""
		if x != "" {
			field = `,` + `"autoAssignCustomDomains":` + x
		}
		list, e := parseProjects([]byte(`{"projects":[{"name":"demo","id":"prj_x","lastRollbackTarget":{}` + field + `}],"pagination":{"next":null}}`))
		if e != nil {
			t.Fatal(e)
		}
		if x != "" && x != "true" && x != "false" {
			if !list.Incomplete || len(list.Projects) != 0 {
				t.Fatal(x)
			}
			continue
		}
		flag := list.Projects[0].AutoAssignCustomDomains
		if (flag == nil) != (x == "") || flag != nil && *flag != (x == "true") {
			t.Fatal(x)
		}
	}
}
