package api

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

const (
	defaultHistoryHours = 24
	maxHistoryHours     = 30 * 24
)

// historyStep, aralığın ölçüm adımı: yanıt en çok 360 nokta taşır.
func historyStep(hours uint32) int64 {
	switch {
	case hours <= 24:
		return 300
	case hours <= 7*24:
		return 1800
	}
	return 7200
}

// GetHistory, saatlik trafiği ve sunucu kaynaklarının geçmişini döner (K-218).
// Salt okunur; denetim zincirine yazılmaz.
func (s *Server) GetHistory(ctx context.Context, req *kadranv1.GetHistoryRequest) (*kadranv1.GetHistoryResponse, error) {
	hours := req.GetHours()
	if hours == 0 {
		hours = defaultHistoryHours
	}
	if hours > maxHistoryHours {
		return nil, status.Errorf(codes.InvalidArgument, "hours must be between 1 and %d", maxHistoryHours)
	}
	if id := req.GetAppId(); id != "" {
		if _, err := s.store.GetApp(ctx, id); err != nil {
			return nil, appError(err)
		}
	}
	now := time.Now()
	step := historyStep(hours)
	resp := &kadranv1.GetHistoryResponse{AtUnix: now.Unix(), StepSeconds: step}

	// İçinde bulunulan saat de sayılır: 24 saat, 24 çubuktur.
	from := now.Truncate(time.Hour).Add(-time.Duration(hours-1) * time.Hour)
	traffic, err := s.store.TrafficHours(ctx, req.GetAppId(), from.Unix())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "could not read history: %v", err)
	}
	for _, h := range traffic {
		resp.Traffic = append(resp.Traffic, &kadranv1.HistoryHour{
			HourUnix: h.Hour, Requests: h.Requests, Errors: h.Errors, CoveredSeconds: uint32(h.Covered), //nolint:gosec // şema 3600'le sınırlı
		})
	}
	samples, err := s.store.HostSamples(ctx, now.Add(-time.Duration(hours)*time.Hour).Unix(), step)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "could not read history: %v", err)
	}
	for _, h := range samples {
		point := &kadranv1.HistoryPoint{
			AtUnix: h.At, MemoryUsedBytes: h.MemoryUsed, MemoryTotalBytes: h.MemoryTotal,
			DiskUsedBytes: h.DiskUsed, DiskTotalBytes: h.DiskTotal, NetRxPerSecond: h.RxRate, NetTxPerSecond: h.TxRate,
		}
		if h.CPUPermille != nil {
			cpu := uint32(*h.CPUPermille) //nolint:gosec // şema 1000'le sınırlı
			point.CpuPermille = &cpu
		}
		resp.Host = append(resp.Host, point)
	}
	return resp, nil
}
