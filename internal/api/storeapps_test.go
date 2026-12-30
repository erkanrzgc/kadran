package api

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/catalog"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// Mağazadaki her tarif sunucunun kurallarından geçmeli: Elasticsearch noktalı
// bir değişken adı istediği için gerçek kurulumda reddediliyordu.
func TestEveryStoreAppIsAcceptedByTheServer(t *testing.T) {
	volumes := func(list []catalog.Volume) []*kadranv1.AppVolume {
		out := make([]*kadranv1.AppVolume, 0, len(list))
		for _, v := range list {
			out = append(out, &kadranv1.AppVolume{Name: v.Name, MountPath: v.Path})
		}
		return out
	}
	limits := func(mb uint64) *kadranv1.ResourceLimits {
		return &kadranv1.ResourceLimits{MemoryBytes: mb << 20, CpuMillis: 1000, BlkioWeight: 500}
	}
	for _, a := range catalog.All() {
		settings := a.Settings("app.example.com", nil)
		spec := &kadranv1.AppSpec{
			AppId: a.ID, GitHost: catalog.GitHost, GitOwner: catalog.GitOwner, GitRepo: catalog.GitRepo, GitBranch: catalog.GitBranch,
			DockerfilePath: a.DockerfilePath(), Env: settings.App, ContainerPort: a.Port, Replicas: 1, HealthPath: a.Health,
			Domain: "app.example.com", StartSeconds: proto.Uint32(a.StartSeconds), StopFirst: proto.Bool(a.StopFirst()),
			Limits: limits(a.Memory), Volumes: volumes(a.Volumes),
		}
		for i, p := range a.Parts {
			if spec.Parts == nil {
				spec.Parts = &kadranv1.AppParts{}
			}
			spec.Parts.Items = append(spec.Parts.Items, &kadranv1.AppPart{
				Name: p.Name, DockerfilePath: a.PartDockerfile(p), Port: p.Port, Env: settings.Parts[i],
				Volumes: volumes(p.Volumes), Limits: limits(p.Memory),
			})
		}
		if err := validateAppSpec(spec); err != nil {
			t.Errorf("%s: %v", a.ID, err)
		}
	}
}

// Hazır servis var olan uygulamaya parça olarak eklenir: aynı kurallar.
func TestEveryStoreServiceIsAcceptedByTheServer(t *testing.T) {
	for _, s := range catalog.Services() {
		env := map[string]string{}
		for k := range s.Env {
			env[k] = "x"
		}
		spec := &kadranv1.AppSpec{
			AppId: "blog", GitHost: "github.com", GitOwner: "octo", GitRepo: "blog", GitBranch: "main",
			ContainerPort: 8080, Replicas: 1, Limits: &kadranv1.ResourceLimits{MemoryBytes: 256 << 20, CpuMillis: 1000, BlkioWeight: 500},
			Parts: &kadranv1.AppParts{Items: []*kadranv1.AppPart{{
				Name: s.Name, DockerfilePath: "services/" + s.Name + "/Dockerfile", Port: s.Port, Env: env,
				Limits: &kadranv1.ResourceLimits{MemoryBytes: s.Memory << 20, CpuMillis: 1000, BlkioWeight: 500},
			}}},
		}
		for _, v := range s.Volumes {
			spec.Parts.Items[0].Volumes = append(spec.Parts.Items[0].Volumes, &kadranv1.AppVolume{Name: v.Name, MountPath: v.Path})
		}
		if err := validateAppSpec(spec); err != nil {
			t.Errorf("%s: %v", s.Name, err)
		}
	}
}
