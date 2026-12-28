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
	out := &pb.SecurityStatus{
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
		MorePorts:       int32(s.More), //nolint:gosec // ayrıştırıcı 31 bitle sınırlıyor
	}
	for _, p := range s.Ports {
		out.Ports = append(out.Ports, &pb.ListeningPort{Protocol: p.Proto, Number: int32(p.Number)}) //nolint:gosec // 1–65535
	}
	return out
}

func count(n *int) *int32 {
	if n == nil {
		return nil
	}
	return new(int32(*n)) //nolint:gosec // ayrıştırıcı 31 bitle sınırlıyor
}
