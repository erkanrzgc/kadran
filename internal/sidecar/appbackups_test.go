package sidecar

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type appBackupReader struct {
	pb.KadranServiceClient
	err   map[string]error
	asked []string
	name  string
}

func (r *appBackupReader) ListApps(context.Context, *pb.ListAppsRequest, ...grpc.CallOption) (*pb.ListAppsResponse, error) {
	disk := []*pb.AppVolume{{Name: "data", MountPath: "/data"}}
	daily := true
	return &pb.ListAppsResponse{Apps: []*pb.App{
		{Spec: &pb.AppSpec{AppId: "notes", Volumes: disk, DailyBackup: &daily}},
		{Spec: &pb.AppSpec{AppId: "plain"}},
		{Spec: &pb.AppSpec{AppId: "blog", Parts: &pb.AppParts{Items: []*pb.AppPart{{Name: "mysql", Volumes: disk}}}}},
	}}, nil
}

func (r *appBackupReader) ListAppBackups(_ context.Context, req *pb.ListAppBackupsRequest, _ ...grpc.CallOption) (*pb.ListAppBackupsResponse, error) {
	r.asked = append(r.asked, req.AppId)
	if err := r.err[req.AppId]; err != nil {
		return nil, err
	}
	if req.AppId != "notes" {
		return &pb.ListAppBackupsResponse{}, nil
	}
	return &pb.ListAppBackupsResponse{Backups: []*pb.AppBackup{{
		Name: r.name, SizeBytes: 99, Kind: "daily", TakenAt: timestamppb.Now(), Volumes: []string{"data"}, DatabaseBackup: "20261226T223000Z", CommitSha: "private",
	}}}, nil
}

func readAppBackups(t *testing.T, r *appBackupReader) string {
	t.Helper()
	v, err := listAppBackups(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestAppBackupsOnlyListAppsWithDisks(t *testing.T) {
	got := readAppBackups(t, &appBackupReader{name: "20261226T223000Z"})
	want := `{"apps":[{"id":"notes","daily":true,"state":"read","backups":[{"name":"20261226T223000Z","size":"99","kind":"daily","postgres":true,"redis":false}]},{"id":"blog","daily":false,"state":"read","backups":[]}],"supported":true}`
	if got != want {
		t.Fatalf("%s\nistenen %s", got, want)
	}
}

// Eski sunucuya bir kez sorulur; "yedek yok" demek yanlış olurdu.
func TestAppBackupsOfAnOldServer(t *testing.T) {
	old := status.Error(codes.Unimplemented, "unknown method")
	r := &appBackupReader{err: map[string]error{"notes": old, "blog": old}}
	if got := readAppBackups(t, r); got != `{"apps":[],"supported":false}` || len(r.asked) != 1 {
		t.Fatal(got, r.asked)
	}
}

// Bir uygulamanın okunamayan yedekleri diğerlerini gizlemez; bozuk ad komuta giremez.
func TestAppBackupsOneFailureStaysOnItsApp(t *testing.T) {
	r := &appBackupReader{name: "20261226T223000Z", err: map[string]error{"blog": status.Error(codes.Internal, "disk")}}
	if got := readAppBackups(t, r); !strings.Contains(got, `"id":"notes","daily":true,"state":"read"`) || !strings.Contains(got, `"id":"blog","daily":false,"state":"failed","backups":[]`) {
		t.Fatal(got)
	}
	if got := readAppBackups(t, &appBackupReader{name: "x; rm"}); !strings.Contains(got, `"id":"notes","daily":true,"state":"failed","backups":[]`) {
		t.Fatal(got)
	}
}
