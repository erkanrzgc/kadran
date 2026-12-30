package sidecar

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/erkanrzgc/kadran/internal/githost"
	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type overview struct {
	Apps []overviewRow `json:"apps"`
}

type overviewRow struct {
	Name         string `json:"name"`
	Domain       string `json:"domain"`
	Branch       string `json:"branch"`
	Repository   string `json:"repository"`
	Replicas     uint32 `json:"replicas"`
	ReleaseCount uint32 `json:"releaseCount"`
	// Host yalnız gitlab.com için dolar: arayüz satıra doğru logoyu koyar (K-215).
	Host string `json:"host,omitempty"`
	// Uyutma süresi (dakika) ve şimdi uyuyor mu (K-204). Site denetimi uyuyabilen
	// uygulamaya istek atmaz: her istek onu uyanık tutar.
	SleepAfter uint32 `json:"sleepAfter,omitempty"`
	Asleep     bool   `json:"asleep,omitempty"`
	// Dal önizlemesiyse asıl uygulama ve dalı (K-202).
	PreviewOf     string           `json:"previewOf,omitempty"`
	PreviewBranch string           `json:"previewBranch,omitempty"`
	State         string           `json:"state"`
	Live          *overviewRelease `json:"live,omitempty"`
	Last          *overviewRelease `json:"last,omitempty"`
}

type overviewRelease struct {
	Time   time.Time `json:"time"`
	State  string    `json:"state"`
	Commit string    `json:"commit"`
}

// overviewReleases, uygulama başına okunan yayın sayısı.
const overviewReleases = 50

func appsOverview(ctx context.Context, rpc pb.KadranServiceClient) (overview, error) {
	list, err := rpc.ListApps(ctx, &pb.ListAppsRequest{})
	if err != nil {
		return overview{}, err
	}
	rows := make([]overviewRow, len(list.GetApps()))
	seen := map[string]bool{}
	for i, a := range list.GetApps() {
		id := a.GetSpec().GetAppId()
		if !desktopAppID.MatchString(id) || seen[id] {
			return overview{}, errors.New("invalid app id")
		}
		seen[id] = true
		rows[i] = overviewRow{Name: id, State: "failed"}
	}
	slots := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := range rows {
		slots <- struct{}{}
		if ctx.Err() != nil {
			<-slots
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			id := rows[i].Name
			// Canlı sürüm bu kayıtlardan eskiyse satır "outside_history" der.
			r, e := rpc.GetApp(ctx, &pb.GetAppRequest{AppId: id, ReleaseLimit: overviewReleases})
			if e == nil && r.GetApp().GetSpec().GetAppId() == id {
				rows[i] = projectOverview(id, r)
			}
		})
	}
	wg.Wait()
	return overview{rows}, ctx.Err()
}

// shortSource, sürümün kısa kimliği: commit ya da imajın özeti (K-200).
func shortSource(v *pb.Release) string {
	if _, digest, ok := strings.Cut(v.GetImage(), "@sha256:"); ok && len(digest) == 64 {
		return digest[:7]
	}
	return v.CommitSha[:7]
}

func projectOverview(id string, r *pb.GetAppResponse) overviewRow {
	s := r.App.Spec
	a := overviewRow{Name: id, Domain: s.Domain, Branch: s.GitBranch, Repository: s.GitRepo, Replicas: s.Replicas, ReleaseCount: r.App.ReleaseCount, State: "failed",
		SleepAfter: s.GetSleepAfterMinutes(), Asleep: r.App.GetAsleepSinceUnix() > 0,
		PreviewOf: s.GetPreviewOf(), PreviewBranch: s.GetPreviewBranch()}
	if s.GetGitHost() == githost.GitLab {
		a.Host = githost.GitLab
	}
	if s.GetImage() != "" {
		a.Repository = s.GetImage()
	}
	if len(r.Releases) == 0 {
		if a.ReleaseCount == 0 && r.GetActiveReleaseId() == "" {
			a.State = "never"
		}
		return a
	}
	if a.ReleaseCount == 0 {
		return a
	}
	project := func(v *pb.Release) *overviewRelease {
		if v.GetAppId() != id || !fullSHA.MatchString(v.CommitSha) || v.StartedAt.CheckValid() != nil || v.Status < 1 || v.Status > 3 {
			return nil
		}
		return &overviewRelease{v.StartedAt.AsTime(), strings.ToLower(strings.TrimPrefix(v.Status.String(), "RELEASE_STATUS_")), shortSource(v)}
	}
	a.Last = project(r.Releases[0])
	if a.Last == nil {
		return a
	}
	switch {
	case r.ActiveReleaseId == nil:
		a.State = "unknown"
	case r.GetActiveReleaseId() == "":
		a.State = "inactive"
	default:
		a.State = "outside_history"
		for _, v := range r.Releases {
			if v.GetReleaseId() == r.GetActiveReleaseId() {
				a.Live = project(v)
				if a.Live == nil {
					a.State = "failed"
				} else {
					a.State = "live"
				}
				break
			}
		}
	}
	return a
}
