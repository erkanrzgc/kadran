package client

import (
	"context"
	"errors"

	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc"
)

func (*stubService) ListAppFiles(context.Context, *v1.ListAppFilesRequest) (*v1.ListAppFilesResponse, error) {
	return nil, errors.New("stubService: ListAppFiles beklenmiyordu")
}

func (*stubService) ReadAppFile(*v1.ReadAppFileRequest, grpc.ServerStreamingServer[v1.ReadAppFileResponse]) error {
	return errors.New("stubService: ReadAppFile beklenmiyordu")
}
