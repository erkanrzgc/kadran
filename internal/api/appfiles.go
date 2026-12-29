package api

import (
	"context"
	"errors"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/apprun"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// fileChunk, bir dosya iletisinin en çok baytı.
const fileChunk = 256 << 10

// ListAppFiles, yayındaki sürümün dosyalarını listeler (K-203).
func (s *Server) ListAppFiles(ctx context.Context, req *kadranv1.ListAppFilesRequest) (*kadranv1.ListAppFilesResponse, error) {
	path := req.GetPath()
	if path == "" {
		path = "/"
	}
	resp := &kadranv1.ListAppFilesResponse{}
	err := s.lookInside(ctx, "app.files.list", req.GetAppId(), req.GetPart(), path, func(app store.App, rel store.Release) error {
		files, hidden, err := s.jobs.List(ctx, app, rel, req.GetPart(), path)
		resp.Hidden = hidden
		for _, f := range files {
			resp.Files = append(resp.Files, &kadranv1.AppFile{Name: f.Name, Kind: f.Kind, SizeBytes: f.Size, ModifiedUnix: f.Modified})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// ReadAppFile, dosyayı parça parça gönderir; özet yalnız son parçadadır.
func (s *Server) ReadAppFile(req *kadranv1.ReadAppFileRequest, stream grpc.ServerStreamingServer[kadranv1.ReadAppFileResponse]) error {
	ctx := stream.Context()
	var data []byte
	var sum string
	err := s.lookInside(ctx, "app.files.read", req.GetAppId(), req.GetPart(), req.GetPath(), func(app store.App, rel store.Release) (err error) {
		data, sum, err = s.jobs.Read(ctx, app, rel, req.GetPart(), req.GetPath())
		return err
	})
	if err != nil {
		return err
	}
	for len(data) > fileChunk {
		if err := stream.Send(&kadranv1.ReadAppFileResponse{Data: data[:fileChunk]}); err != nil {
			return err
		}
		data = data[fileChunk:]
	}
	return stream.Send(&kadranv1.ReadAppFileResponse{Data: data, Sha256: sum})
}

// lookInside, işi uygulamanın sırasında çalıştırır ve kaydeder. Günlük okumadan
// farklı olarak zincire yazılır: dosyalar parola taşıyabilir.
func (s *Server) lookInside(ctx context.Context, action, appID, part, path string, look func(store.App, store.Release) error) error {
	tgt := appTarget(appID)
	params := map[string]string{"path": path}
	if part != "" {
		params["part"] = part
	}
	if err := apprun.CheckPath(path); err != nil {
		return s.denied(ctx, action, tgt, map[string]string{}, err)
	}
	if s.jobs == nil {
		return errNoAppJobs
	}
	release, err := s.acquireApp(ctx, appID)
	if err != nil {
		return s.completed(ctx, action, tgt, params, err)
	}
	defer release()

	app, rel, err := s.liveRelease(ctx, appID)
	if err == nil {
		err = look(app, rel)
	}
	return s.completed(ctx, action, tgt, params, err)
}

// liveRelease, uygulamayı ve yayındaki sürümünü okur.
func (s *Server) liveRelease(ctx context.Context, appID string) (store.App, store.Release, error) {
	app, err := s.store.GetApp(ctx, appID)
	if err != nil {
		return store.App{}, store.Release{}, appError(err)
	}
	live, err := s.store.ActiveDeployment(ctx, appID)
	if errors.Is(err, store.ErrNoDeployment) {
		return store.App{}, store.Release{}, status.Errorf(codes.FailedPrecondition, "%s has no live release yet — deploy it first", appID)
	}
	if err != nil {
		return store.App{}, store.Release{}, appError(err)
	}
	rel, err := s.store.GetRelease(ctx, appID, live.ReleaseID)
	if err != nil {
		return store.App{}, store.Release{}, appError(err)
	}
	return app, rel, nil
}
