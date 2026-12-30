package gitref

import (
	"context"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/githost"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// InspectBuild, uygulama daha yokken deponun nasıl derleneceğini
// sunucuya sorar (K-209). Herkese açık deponun commit'ini istemci çözer;
// çözemezse (özel depo) dal adı gider, sunucu kendi bağlantısıyla çözer.
func InspectBuild(ctx context.Context, rpc kadranv1.KadranServiceClient, repo githost.Repo, branch string) (*kadranv1.InspectBuildResponse, error) {
	req := &kadranv1.InspectBuildRequest{GitHost: repo.Host, GitOwner: repo.Owner, GitRepo: repo.Name}
	sha, anonErr := resolveBranch(ctx, repo.Host, repo.Owner, repo.Name, branch)
	if anonErr == nil {
		req.CommitSha = sha
		return inspect(ctx, rpc, req)
	}
	req.GitBranch = branch
	resp, err := inspect(ctx, rpc, req)
	switch status.Code(err) {
	case codes.OK, codes.Unimplemented:
		return resp, err
	}
	// Kod korunur: çağıran "tanınmadı"yı öteki hatalardan ona bakarak ayırır.
	return nil, status.Error(status.Code(err), fmt.Sprintf("%s (without a connection: %v)", status.Convert(err).Message(), anonErr))
}

// inspect, eski sunucunun yanıtını eler: site alanını bilmez ve aynı adlı GitHub
// deposuna bakmış olur.
func inspect(ctx context.Context, rpc kadranv1.KadranServiceClient, req *kadranv1.InspectBuildRequest) (*kadranv1.InspectBuildResponse, error) {
	resp, err := rpc.InspectBuild(ctx, req)
	if err == nil && req.GetGitHost() != githost.GitHub && resp.GetGitHost() != req.GetGitHost() {
		return nil, status.Error(codes.Unimplemented, "this server runs an older Kadran that cannot read "+req.GetGitHost())
	}
	return resp, err
}
