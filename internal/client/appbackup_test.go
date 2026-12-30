package client

import (
	"context"
	"errors"

	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc"
)

func (*stubService) BackupApp(*v1.BackupAppRequest, grpc.ServerStreamingServer[v1.BackupAppResponse]) error {
	return errors.New("stubService: BackupApp beklenmiyordu")
}

func (*stubService) ListAppBackups(context.Context, *v1.ListAppBackupsRequest) (*v1.ListAppBackupsResponse, error) {
	return nil, errors.New("stubService: ListAppBackups beklenmiyordu")
}

func (*stubService) RestoreApp(*v1.RestoreAppRequest, grpc.ServerStreamingServer[v1.RestoreAppResponse]) error {
	return errors.New("stubService: RestoreApp beklenmiyordu")
}
