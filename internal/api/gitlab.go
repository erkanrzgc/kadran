package api

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// settingGitLabConnectedAt, denetime yazılmış son GitLab bağlantısının damgası.
const settingGitLabConnectedAt = "gitlab.connected_at"

// GetGitLabStatus, GitLab bağlantısını döner (K-215). Anahtarı kullanıcı kök
// SSH'ıyla kadran-git'e yazdığı için bağlanma buradan geçmez; yeni bağlantı ilk
// görüldüğünde denetime yazılır.
func (s *Server) GetGitLabStatus(ctx context.Context, _ *kadranv1.GetGitLabStatusRequest) (*kadranv1.GetGitLabStatusResponse, error) {
	git, err := s.gitAdmin()
	if err != nil {
		return nil, err
	}
	conn, err := git.GitLabStatus(ctx)
	if err != nil {
		return nil, err
	}
	if conn == nil || conn.GetConnected() && conn.GetConnectedAt().CheckValid() != nil {
		return nil, status.Error(codes.Internal, msgGitBadData)
	}
	if conn.GetConnected() {
		if err := s.recordConnection(ctx, settingGitLabConnectedAt, "gitlab", conn.GetConnectedAt().AsTime(), nil); err != nil {
			return nil, err
		}
	}
	return &kadranv1.GetGitLabStatusResponse{Connection: conn}, nil
}
