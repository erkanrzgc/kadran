package sidecar

import (
	"cmp"
	"context"
	"errors"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/githost"
	"github.com/erkanrzgc/kadran/internal/github"
	"github.com/erkanrzgc/kadran/internal/gitref"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// inspectTimeout: dal çözümü ve sunucunun arşivi indirmesi (gitclient en çok 3 dk).
const inspectTimeout = 4 * time.Minute

const errBuildNotSaved = "the application was created, but this server runs an older Kadran that cannot build without a Dockerfile. Upgrade the server"

// buildInfo, deponun nasıl derleneceği. Problem, depo tanınmadığında sunucunun
// verdiği nedendir; Supported false ise sunucu bu işi bilmiyordur.
type buildInfo struct {
	Supported bool   `json:"supported"`
	Kind      string `json:"kind"`
	Start     string `json:"start"`
	Problem   string `json:"problem"`
}

// repository, sorulan depo; site yazılmamışsa github.com.
func (p managementParams) repository() githost.Repo {
	return githost.Repo{Host: cmp.Or(p.GitHost, githost.GitHub), Owner: p.GitOwner, Name: p.GitRepo}
}

func validRepository(p managementParams) error {
	if !p.repository().Valid() || !github.ValidBranch(p.GitBranch) {
		return errors.New("invalid repository or branch")
	}
	return nil
}

func inspectBuild(ctx context.Context, rpc kadranv1.KadranServiceClient, p managementParams) (any, error) {
	resp, err := gitref.InspectBuild(ctx, rpc, p.repository(), p.GitBranch)
	switch status.Code(err) {
	case codes.OK:
		return buildInfo{Supported: true, Kind: resp.GetKind(), Start: resp.GetStart()}, nil
	case codes.Unimplemented:
		return buildInfo{}, nil
	case codes.FailedPrecondition:
		return buildInfo{Supported: true, Problem: status.Convert(err).Message()}, nil
	}
	return nil, err
}
