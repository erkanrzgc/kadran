package execclient

import (
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/appdb"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// listExecutor, hostta duran konteynerleri olduğu gibi döndürür: süzgeç
// istemcide, yürütücüde değil.
type listExecutor struct {
	fakeExecutor
	containers []*kadranv1.ManagedContainer
}

func (f *listExecutor) ContainerList(
	_ context.Context, req *kadranv1.ContainerListRequest,
) (*kadranv1.ContainerListResponse, error) {
	resp := &kadranv1.ContainerListResponse{}
	for _, c := range f.containers {
		if c.GetRef().GetRelease().GetAppId() == req.GetAppId() {
			resp.Containers = append(resp.Containers, c)
		}
	}
	return resp, nil
}

func onHost(app, rel string, state kadranv1.ContainerState) *kadranv1.ManagedContainer {
	return &kadranv1.ManagedContainer{Ref: containerRef(app, rel, 0), State: state}
}

func releaseIDs(reps []Replica) []string {
	ids := make([]string, 0, len(reps))
	for _, r := range reps {
		ids = append(ids, r.ReleaseID)
	}
	slices.Sort(ids)
	return ids
}

// networkExecutor, ağ açma çağrısını verilen iletiyle düşürür.
type networkExecutor struct {
	fakeExecutor
	reason string
}

func (f *networkExecutor) NetworkEnsure(context.Context, *kadranv1.NetworkEnsureRequest) (*kadranv1.NetworkEnsureResponse, error) {
	return nil, status.Error(codes.Internal, f.reason)
}

// Docker'ın kendi iletisi ne yapılacağını söylemiyor (K-205).
func TestFullAddressRangeSaysWhatToDo(t *testing.T) {
	for reason, helps := range map[string]bool{
		"docker: HTTP 400: all predefined address pools have been fully subnetted": true,
		"docker: HTTP 500: something else":                                         false,
	} {
		c := newFakeClient(t, &networkExecutor{reason: reason})
		_, err := c.EnsureNetwork(t.Context(), "blog")
		if err == nil || !strings.Contains(err.Error(), reason) || strings.Contains(err.Error(), "kadran bootstrap") != helps {
			t.Errorf("%s: %v", reason, err)
		}
	}
}

// Dağıtım, budama, onarım ve silme, kaldıracağı konteyneri ListReplicas'tan
// öğreniyor. Veritabanı orada görünürse "etkin sürüm değil" diye kaldırılır.
func TestDatabaseContainersAreNotReplicas(t *testing.T) {
	const (
		running = kadranv1.ContainerState_CONTAINER_STATE_RUNNING
		exited  = kadranv1.ContainerState_CONTAINER_STATE_EXITED
	)
	cases := []struct {
		name            string
		app             string
		host            []*kadranv1.ManagedContainer
		wantApp, wantDB []string
	}{
		{
			name: "çalışan veritabanı",
			app:  "site",
			host: []*kadranv1.ManagedContainer{
				onHost("site", "part-mysql", running), onHost("site", "r1", exited), onHost("site", "r2", running),
				onHost("site", appdb.ReleaseID, running), onHost("site", appdb.JobReleaseID, exited),
			},
			wantApp: []string{"r1", "r2"},
			wantDB:  []string{"db", "dbjob"},
		},
		{
			name: "durmuş veritabanı da replika değil",
			app:  "site",
			host: []*kadranv1.ManagedContainer{
				onHost("site", "r1", running), onHost("site", appdb.ReleaseID, exited),
			},
			wantApp: []string{"r1"},
			wantDB:  []string{"db"},
		},
		{
			name:    "adı db olan uygulama",
			app:     "db",
			host:    []*kadranv1.ManagedContainer{onHost("db", "r1", running)},
			wantApp: []string{"r1"},
			wantDB:  []string{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newFakeClient(t, &listExecutor{containers: tc.host})

			reps, err := c.ListReplicas(t.Context(), tc.app)
			if err != nil {
				t.Fatal(err)
			}
			if got := releaseIDs(reps); !slices.Equal(got, tc.wantApp) {
				t.Errorf("ListReplicas = %v, %v bekleniyordu", got, tc.wantApp)
			}

			dbs, err := c.ListDatabase(t.Context(), tc.app)
			if err != nil {
				t.Fatal(err)
			}
			if got := releaseIDs(dbs); !slices.Equal(got, tc.wantDB) {
				t.Errorf("ListDatabase = %v, %v bekleniyordu", got, tc.wantDB)
			}
		})
	}
}
