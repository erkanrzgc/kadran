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
