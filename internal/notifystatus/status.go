// Package notifystatus, göndericinin anahtarsız durum satırını okur (K-185).
package notifystatus

import (
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// Status, GetSystemInfo'nun bildirim alanıdır.
type Status = *pb.NotifyStatus

const (
	recordSize = 512
	maxAge     = 5 * time.Minute
	clockSkew  = 30 * time.Second
)

var states = map[string]pb.NotifyState{
	"ok":      pb.NotifyState_NOTIFY_STATE_OK,
	"config":  pb.NotifyState_NOTIFY_STATE_CONFIG,
	"auth":    pb.NotifyState_NOTIFY_STATE_AUTH,
	"network": pb.NotifyState_NOTIFY_STATE_NETWORK,
	"other":   pb.NotifyState_NOTIFY_STATE_OTHER,
}

// Read, eksik dosyayı okunamayan ya da geçersiz kayıttan ayırır.
// kosu tam 512 bayt yazar. Eksik kaydı ve sondaki fazlalığı kabul etmeyiz.
func Read(path string, now time.Time) Status {
	bad := &pb.NotifyStatus{Report: pb.NotifyReport_NOTIFY_REPORT_UNREADABLE}
	f, err := openStatus(path)
	if errors.Is(err, os.ErrNotExist) {
		return &pb.NotifyStatus{Report: pb.NotifyReport_NOTIFY_REPORT_MISSING}
	}
	if err != nil {
		return bad
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != recordSize {
		return bad
	}
	data, err := io.ReadAll(io.LimitReader(f, recordSize+1))
	if err != nil || len(data) != recordSize || data[recordSize-1] != '\n' {
		return bad
	}
	fields := strings.Split(strings.TrimRight(string(data[:recordSize-1]), " "), " ")
	if len(fields) < 3 || len(fields) > 4 || fields[0] != "v1" {
		return bad
	}
	limit := now.Add(clockSkew).Unix()
	checked, valid := seconds(fields[1], limit)
	if !valid || checked == 0 {
		return bad
	}
	result := &pb.NotifyStatus{Report: pb.NotifyReport_NOTIFY_REPORT_FRESH, CheckedUnix: checked}
	seen := make(map[string]bool)
	for _, field := range fields[2:] {
		parts := strings.Split(field, ":")
		if len(parts) != 3 {
			return bad
		}
		name := parts[0]
		if (name != "telegram" && name != "gmail") || seen[name] {
			return bad
		}
		seen[name] = true
		state, known := states[parts[1]]
		// Gönderici koşu zamanını teslimden önce alır.
		last, valid := seconds(parts[2], limit)
		if !known || !valid {
			return bad
		}
		result.Channels = append(result.Channels, &pb.NotifyChannel{Name: name, State: state, LastSentUnix: last})
	}
	if checked < now.Add(-maxAge).Unix() {
		result.Report = pb.NotifyReport_NOTIFY_REPORT_STALE
		result.Channels = nil
	}
	return result
}

func seconds(s string, limit int64) (int64, bool) {
	n, err := strconv.ParseUint(s, 10, 63)
	return int64(n), err == nil && int64(n) <= limit
}
