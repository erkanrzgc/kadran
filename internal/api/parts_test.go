package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/execclient"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

const partSecret = "hidden-password-987"

func TestLegacyJobPartUpdate(t *testing.T) {
	srv, db := newDeployServer(t, &fakeExec{})
	spec := partSpec()
	spec.Parts.Items[0].Name = "kadran-files"
	if _, err := srv.CreateApp(t.Context(), &v1.CreateAppRequest{Spec: spec}); err == nil {
		t.Fatal("yeni uygulamada ayrılmış ad kabul edildi")
	}
	if _, err := db.CreateApp(t.Context(), appFromProto(spec)); err != nil {
		t.Fatal(err)
	}
	path := "/ok"
	got, err := srv.UpdateApp(t.Context(), &v1.UpdateAppRequest{AppId: spec.AppId, HealthPath: &path})
	if err != nil || got.GetApp().GetSpec().GetHealthPath() != path || got.App.Spec.Parts.Items[0].Name != "kadran-files" {
		t.Fatalf("eski servis ayar değişikliğini engelledi: %v", err)
	}
	p := partSpec().Parts.Items[0]
	p.Name = "kadran-other"
	if _, err := srv.UpdateApp(t.Context(), &v1.UpdateAppRequest{AppId: spec.AppId, AddPart: p}); err == nil {
		t.Fatal("yeni serviste ayrılmış ad kabul edildi")
	}
	bad := "bad\ncommand"
	if _, err := srv.UpdateApp(t.Context(), &v1.UpdateAppRequest{AppId: spec.AppId, PreDeploy: &bad}); err == nil {
		t.Fatal("eski ad komut hatasını gizledi")
	}
}

func partSpec() *v1.AppSpec {
	s := testSpec()
	s.Parts = &v1.AppParts{Items: []*v1.AppPart{{
		Name: "mysql", DockerfilePath: "mysql/Dockerfile", Limits: testSpec().Limits, Port: 3306,
		Env:     map[string]string{"PASS": partSecret},
		Volumes: []*v1.AppVolume{{Name: "data", MountPath: "/data"}},
	}}}
	return s
}

func TestPartValidation(t *testing.T) {
	if err := validateAppSpec(partSpec()); err != nil {
		t.Fatal(err)
	}
	cases := []func(*v1.AppPart){
		func(p *v1.AppPart) { p.Limits.MemoryBytes = 1 },
		func(p *v1.AppPart) { p.Limits.CpuMillis = 64001 },
		func(p *v1.AppPart) { p.Port = 0 },
		func(p *v1.AppPart) { p.Port = 65536 },
		func(p *v1.AppPart) { p.Limits = nil },
		func(p *v1.AppPart) { p.Limits.CpuMillis = 0 },
		func(p *v1.AppPart) { p.DockerfilePath = "../file" },
		func(p *v1.AppPart) { p.Env["bad-key"] = partSecret },
		func(p *v1.AppPart) { p.Volumes[0].MountPath = "/proc" },
		func(p *v1.AppPart) { p.Volumes[0].Name = strings.Repeat("a", 63) },
	}
	for _, name := range []string{"db", "redis", "1a", "a_b", "A", "", strings.Repeat("x", 17)} {
		cases = append(cases, func(p *v1.AppPart) { p.Name = name })
	}
	for i, change := range cases {
		s := partSpec()
		change(s.Parts.Items[0])
		if err := validateAppSpec(s); err == nil || strings.Contains(err.Error(), partSecret) {
			t.Errorf("case %d: %v", i, err)
		}
	}
	s := partSpec()
	s.Volumes = []*v1.AppVolume{{Name: "mysql-data", MountPath: "/var/data"}}
	if validateAppSpec(s) == nil {
		t.Error("volume collision")
	}
	s = partSpec()
	twin := partSpec().Parts.Items[0]
	twin.Volumes = nil // disk adı çakışması yerine adın kendisi sınansın
	s.Parts.Items = append(s.Parts.Items, twin)
	if validateAppSpec(s) == nil {
		t.Error("duplicate")
	}
	for i := range 9 {
		p := partSpec().Parts.Items[0]
		p.Name = fmt.Sprintf("p%d", i)
		if i == 0 {
			s.Parts.Items = nil
		}
		s.Parts.Items = append(s.Parts.Items, p)
	}
	if validateAppSpec(s) == nil {
		t.Error("too many")
	}
}

func TestPartRoundTrip(t *testing.T) {
	fe := &fakeExec{replicas: []execclient.Replica{{AppID: "blog", ReleaseID: "part-mysql", State: v1.ContainerState_CONTAINER_STATE_RUNNING}}}
	srv, db := newDeployServer(t, fe)
	s := partSpec()
	mustCreateApp(t, srv, s)
	got, err := srv.GetApp(t.Context(), &v1.GetAppRequest{AppId: "blog"})
	if err != nil {
		t.Fatal(err)
	}
	parts := got.App.Spec.GetParts().GetItems()
	if len(parts) != 1 || len(parts[0].Env) != 1 || strings.Contains(got.String(), partSecret) || len(got.Parts) != 1 || !got.Parts[0].Running {
		t.Errorf("missing part or unsafe response")
	}
	if s.Parts.Items[0].Env["PASS"] != partSecret {
		t.Error("mutated request")
	}
	audit := fmt.Sprint(auditActions(t, db))
	if strings.Contains(audit, partSecret) || !strings.Contains(audit, "PASS") {
		t.Error("audit")
	}
	resp, err := srv.DeleteApp(t.Context(), &v1.DeleteAppRequest{AppId: "blog"})
	if err != nil || !slices.Equal(resp.GetVolumesKept(), []string{"mysql-data"}) || !slices.Contains(fe.rmCalls, "blog/part-mysql") {
		t.Errorf("delete %v %v", resp, err)
	}
}

func TestPartBuildFailure(t *testing.T) {
	fe := okBuild()
	fe.build = func(_ context.Context, r *v1.ImageBuildRequest, _ execclient.BuildSink) (string, error) {
		if r.Release.ReleaseId == "part-mysql" {
			if r.Source.CommitSha != apiSHA || r.DockerfilePath != "mysql/Dockerfile" || len(r.BuildArgs) != 0 {
				t.Error("wrong build")
			}
			return "", errors.New(partSecret)
		}
		return "app", nil
	}
	ro := &fakeRollout{}
	srv, db := newDeployServerWith(t, fe, ro)
	mustCreateApp(t, srv, partSpec())
	err := srv.Deploy(&v1.DeployRequest{AppId: "blog", CommitSha: apiSHA}, newDeployStream(t.Context()))
	// Derleme hatası kullanıcıya gider (parçanın env'i derlemeye verilmez), denetime girmez.
	if err == nil || len(ro.calls) != 0 || fe.buildCalls != 2 || strings.Contains(fmt.Sprint(auditActions(t, db)), partSecret) {
		t.Error("build failure ignored or written to the audit log")
	}
}

func TestPartResourceAggregation(t *testing.T) {
	list := aggregateApps([]*v1.ContainerUsage{usage("blog", "r1", 0, 1), usage("blog", "part-mysql", 0, 2)})
	if len(list) != 1 || list[0].Containers != 2 || list[0].CpuUsageNs != 3 {
		t.Fatal("missing part usage")
	}
}
