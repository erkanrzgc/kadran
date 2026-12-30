package cli

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/catalog"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type diskStream[T any] struct {
	grpc.ClientStream
	msg *T
}

func (s *diskStream[T]) Recv() (*T, error) {
	if s.msg == nil {
		return nil, io.EOF
	}
	m := s.msg
	s.msg = nil
	return m, nil
}

type upgradeRPC struct {
	*installRPC
	old     string
	updated *v1.UpdateAppRequest
	healthy bool
	last    *v1.UpdateAppRequest
}

func (r *upgradeRPC) BackupApp(context.Context, *v1.BackupAppRequest, ...grpc.CallOption) (grpc.ServerStreamingClient[v1.BackupAppResponse], error) {
	r.calls = append(r.calls, "backup")
	return &diskStream[v1.BackupAppResponse]{msg: &v1.BackupAppResponse{Event: &v1.BackupAppResponse_Backup{Backup: &v1.AppBackup{Name: "copy", CommitSha: r.old}}}}, nil
}

func (r *upgradeRPC) RestoreApp(_ context.Context, req *v1.RestoreAppRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[v1.RestoreAppResponse], error) {
	r.calls = append(r.calls, "restore "+req.BackupName)
	return &diskStream[v1.RestoreAppResponse]{msg: &v1.RestoreAppResponse{Event: &v1.RestoreAppResponse_Restored{Restored: &v1.AppBackup{Name: req.BackupName}}}}, nil
}

func (r *upgradeRPC) UpdateApp(_ context.Context, req *v1.UpdateAppRequest, _ ...grpc.CallOption) (*v1.UpdateAppResponse, error) {
	if r.updated == nil {
		r.updated = req
	}
	r.last = req
	r.calls = append(r.calls, "update")
	return &v1.UpdateAppResponse{}, nil
}

func (r *upgradeRPC) Deploy(ctx context.Context, req *v1.DeployRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[v1.DeployResponse], error) {
	r.calls = append(r.calls, req.CommitSha)
	r.deployed = r.healthy || req.CommitSha == r.old
	return r.installRPC.Deploy(ctx, req)
}

func TestUpgradeUsesRecipeOnce(t *testing.T) {
	c, _, _ := dbCLI()
	r := &upgradeRPC{installRPC: roomyServer(), old: strings.Repeat("b", 40), healthy: true}
	s := notesSpec(t)
	if err := c.upgradeRecipe(t.Context(), r, s, notesRecipe, r.old); err != nil {
		t.Fatal(err)
	}
	if err := c.upgradeRecipe(t.Context(), r, s, notesRecipe, notesRecipe.Commit); err != nil {
		t.Fatal(err)
	}
	if r.updated.GetHealthPath() != notesRecipe.Health || len(r.updated.GetVolumes()) != 0 {
		t.Fatalf("tarifin ayarı: %v", r.updated)
	}
	if !slices.Equal(r.calls, []string{"backup", "update", notesRecipe.Commit, "deploy"}) {
		t.Fatal(r.calls)
	}
}

func TestUpgradeRecoversCommitAndBackup(t *testing.T) {
	c, _, _ := dbCLI()
	r := &upgradeRPC{installRPC: roomyServer(), old: strings.Repeat("b", 40)}
	s := notesSpec(t)
	s.Env = map[string]string{"ADMIN_PASSWORD": ""}
	s.Volumes = nil
	err := c.upgradeRecipe(t.Context(), r, s, notesRecipe, r.old)
	if err == nil || !slices.Contains(r.calls, notesRecipe.Commit) || r.commit != r.old || !slices.Contains(r.calls, "restore copy") || r.calls[0] != "backup" {
		t.Fatal(err, r.calls)
	}
	if len(r.updated.Volumes) != len(notesRecipe.Volumes) || len(r.last.VolumeRemove) != len(notesRecipe.Volumes) {
		t.Fatalf("yeni disk: %v, geri alma: %v", r.updated.Volumes, r.last.VolumeRemove)
	}
	if _, ok := r.updated.Env["ADMIN_PASSWORD"]; ok || r.updated.Env["BASE"] == "" {
		t.Fatal("ortam değişti")
	}
}

func TestBackupProofRequired(t *testing.T) {
	cause := status.Error(codes.Unimplemented, "old server")
	if !errors.Is(backupError(cause), cause) {
		t.Fatal("hata kayboldu")
	}
	c, _, _ := dbCLI()
	if _, err := c.readAppBackup((&diskStream[v1.BackupAppResponse]{}).Recv); err == nil {
		t.Fatal("kanıtsız yedek")
	}
	if !strings.Contains(backupError(status.Error(codes.Unimplemented, "old")).Error(), "upgrade") {
		t.Fatal("eski sunucu")
	}
	if _, ok := storeRecipe(&v1.AppSpec{Image: "nginx", GitHost: catalog.GitHost, GitOwner: catalog.GitOwner, GitRepo: catalog.GitRepo, GitBranch: catalog.GitBranch, DockerfilePath: catalog.All()[0].DockerfilePath()}); ok {
		t.Fatal("imaj uygulaması")
	}
}
