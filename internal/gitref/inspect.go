package gitref

import (
	"context"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// InspectBuild, uygulama daha yokken github.com deposunun nasıl derleneceğini
// sunucuya sorar (K-209). Herkese açık deponun commit'ini istemci çözer;
// çözemezse (özel depo) dal adı gider, sunucu GitHub uygulamasıyla çözer.
func InspectBuild(ctx context.Context, rpc kadranv1.KadranServiceClient, owner, repo, branch string) (*kadranv1.InspectBuildResponse, error) {
	req := &kadranv1.InspectBuildRequest{GitOwner: owner, GitRepo: repo}
	sha, anonErr := resolveBranch(ctx, githubHost, owner, repo, branch)
	if anonErr == nil {
		req.CommitSha = sha
		return rpc.InspectBuild(ctx, req)
	}
	req.GitBranch = branch
	resp, err := rpc.InspectBuild(ctx, req)
	switch status.Code(err) {
	case codes.OK, codes.Unimplemented:
		return resp, err
	}
	// Kod korunur: çağıran "tanınmadı"yı öteki hatalardan ona bakarak ayırır.
	return nil, status.Error(status.Code(err), fmt.Sprintf("%s (without the GitHub app: %v)", status.Convert(err).Message(), anonErr))
}
