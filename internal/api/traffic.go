package api

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
)

// trafficTimeout: ekran iki saniyede bir soruyor; takılan okuma birikmesin.
const trafficTimeout = 5 * time.Second

const msgNoTraffic = "could not read traffic from the reverse proxy"

// GetTraffic, uygulamalara gelen isteklerin son dakikasını döner (K-180).
// Salt okunur; denetim zincirine yazılmaz. Yalnız yöneticiye açık: izin
// listesi varsayılan ret (K-131).
//
// Sayaçlar uygulamayı adıyla değil anahtarıyla tanır; eşleme burada. Kaydı
// olmayan anahtar (az önce silinen uygulama) yanıta girmez.
func (s *Server) GetTraffic(ctx context.Context, req *kadranv1.GetTrafficRequest) (*kadranv1.GetTrafficResponse, error) {
	if s.traffic == nil {
		return nil, status.Error(codes.Internal, msgNoTraffic)
	}
	apps, err := s.store.ListApps(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "could not read apps: %v", err)
	}
	names := make(map[string]string, len(apps))
	asked := ""
	for _, a := range apps {
		key := proxydrv.TrafficKey(a.ID, a.CreatedAt)
		names[key] = a.ID
		if a.ID == req.GetAppId() {
			asked = key
		}
	}
	if req.GetAppId() != "" && asked == "" {
		return nil, status.Error(codes.NotFound, "no such app")
	}

	ctx, cancel := context.WithTimeout(ctx, trafficTimeout)
	defer cancel()
	t, err := s.traffic.Traffic(ctx, asked, req.GetIncludeVisitors())
	if err != nil {
		slog.Warn("could not read traffic", "error", err)
		// Unavailable değil: masaüstü onu kopan bağlantı sayıp, süren bir yayının
		// da kullandığı SSH bağlantısını kapatıyor.
		return nil, status.Error(codes.Internal, msgNoTraffic)
	}
	return trafficToProto(t, names), nil
}

func trafficToProto(t *proxydrv.Traffic, names map[string]string) *kadranv1.GetTrafficResponse {
	resp := &kadranv1.GetTrafficResponse{
		AtUnixMs: t.At, Requests: t.Requests, Errors: t.Errors, OtherCodes: t.Other, Streams: t.Streams,
		AverageUs: t.AvgMicro, P95Us: t.P95Micro, ClientErrors: t.Client, Timed: t.Timed,
	}
	for _, c := range t.Codes {
		resp.Codes = append(resp.Codes, &kadranv1.TrafficCode{Code: uint32(c.Code), Count: c.Count}) //nolint:gosec // 100–999, decodeTraffic doğruladı
	}
	for _, p := range t.Pages {
		if app, ok := names[p.Key]; ok {
			resp.Pages = append(resp.Pages, &kadranv1.TrafficPage{AppId: app, Path: p.Path, Count: p.Count})
		}
	}
	for _, v := range t.Visitors {
		if app, ok := names[v.Key]; ok {
			resp.Visitors = append(resp.Visitors, &kadranv1.TrafficVisitor{AppId: app, Ip: v.IP, Count: v.Count, SeenUnix: v.Seen})
		}
	}
	for _, a := range t.Apps {
		if app, ok := names[a.Key]; ok {
			resp.Apps = append(resp.Apps, &kadranv1.TrafficApp{AppId: app, Count: a.Count, Errors: a.Errors})
		}
	}
	return resp
}
