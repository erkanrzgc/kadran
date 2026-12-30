package guardstatus

import pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"

var reports = map[Report]pb.SecurityReport{
	Missing:    pb.SecurityReport_SECURITY_REPORT_MISSING,
	Fresh:      pb.SecurityReport_SECURITY_REPORT_FRESH,
	Stale:      pb.SecurityReport_SECURITY_REPORT_STALE,
	Unreadable: pb.SecurityReport_SECURITY_REPORT_UNREADABLE,
}

var fail2banStates = map[Fail2Ban]pb.Fail2BanState{
	None:    pb.Fail2BanState_FAIL2BAN_STATE_NOT_INSTALLED,
	Stopped: pb.Fail2BanState_FAIL2BAN_STATE_STOPPED,
	Running: pb.Fail2BanState_FAIL2BAN_STATE_RUNNING,
	Broken:  pb.Fail2BanState_FAIL2BAN_STATE_BROKEN,
}

// Proto, GetSystemInfo'nun güvenlik alanıdır. Okunamayan sayı alanı boş kalır.
func (s Status) Proto() *pb.SecurityStatus {
	return &pb.SecurityStatus{
		Report:          reports[s.Report],
		CheckedUnix:     s.CheckedUnix,
		RejectedLogins:  count(s.SSH),
		Fail2Ban:        fail2banStates[s.Fail2Ban],
		Banned:          count(s.Banned),
		Bans:            count(s.Bans),
		Updates:         count(s.Updates),
		SecurityUpdates: count(s.Security),
		RebootRequired:  s.Reboot,
		ListsUnix:       s.ListsUnix,
		PortsKnown:      s.PortsKnown,
		Ports:           portsProto(s.Ports),
		MorePorts:       int32(s.More), //nolint:gosec // ayrıştırıcı 31 bitle sınırlıyor
	}
}

// AddClosed, kapatılan portları ayrı kaydından ekler.
func AddClosed(out *pb.SecurityStatus, c Closed) *pb.SecurityStatus {
	if c.CheckedUnix == 0 {
		return out
	}
	out.ClosedCheckedUnix = new(c.CheckedUnix)
	out.ClosedPorts = portsProto(c.Ports)
	return out
}

func portsProto(ports []Port) (out []*pb.ListeningPort) {
	for _, p := range ports {
		out = append(out, &pb.ListeningPort{Protocol: p.Proto, Number: int32(p.Number)}) //nolint:gosec // 1–65535
	}
	return out
}

func count(n *int) *int32 {
	if n == nil {
		return nil
	}
	return new(int32(*n)) //nolint:gosec // ayrıştırıcı 31 bitle sınırlıyor
}
