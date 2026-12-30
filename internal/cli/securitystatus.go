package cli

import (
	"fmt"
	"strings"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

const unknownStatus = "status unknown"

// securityRows, sunucunun güvenlik durumunu yazar (K-188). Eski sunucuda
// satır eklemez; okunamayan ölçüm sıfır ya da "kapalı" diye gösterilmez.
func securityRows(s *kadranv1.SecurityStatus, row func(string, string)) {
	if s == nil {
		return
	}
	if s.GetReport() != kadranv1.SecurityReport_SECURITY_REPORT_FRESH {
		row("Security", unknownStatus)
		return
	}
	signIns := unknownStatus
	if s.RejectedLogins != nil {
		signIns = fmt.Sprintf("%d rejected in 24 h", s.GetRejectedLogins())
	}
	row("Sign-ins", signIns)
	row("fail2ban", fail2banText(s))
	row("Updates", updatesText(s))
	row("Listening", portsText(s))
	if closed := portNames(s.GetClosedPorts()); len(closed) > 0 {
		row("Closed", strings.Join(closed, " "))
	}
}

func fail2banText(s *kadranv1.SecurityStatus) string {
	switch s.GetFail2Ban() {
	case kadranv1.Fail2BanState_FAIL2BAN_STATE_NOT_INSTALLED:
		return "not installed"
	case kadranv1.Fail2BanState_FAIL2BAN_STATE_STOPPED:
		return "installed but stopped"
	case kadranv1.Fail2BanState_FAIL2BAN_STATE_BROKEN:
		return "running but blocks nothing"
	case kadranv1.Fail2BanState_FAIL2BAN_STATE_RUNNING:
	default:
		return unknownStatus
	}
	switch {
	case s.Banned == nil:
		return "blocking"
	case s.GetBanned() == 0:
		return "blocking, nobody banned now"
	case s.GetBanned() == 1:
		return "blocking, 1 address banned now"
	default:
		return fmt.Sprintf("blocking, %d addresses banned now", s.GetBanned())
	}
}

func updatesText(s *kadranv1.SecurityStatus) string {
	text := unknownStatus
	switch {
	case s.Updates == nil:
	case s.GetUpdates() == 0:
		text = "nothing waiting"
	case s.SecurityUpdates == nil:
		text = fmt.Sprintf("%d waiting", s.GetUpdates())
	default:
		text = fmt.Sprintf("%d waiting, %d of them security", s.GetUpdates(), s.GetSecurityUpdates())
	}
	if s.GetRebootRequired() {
		text += ", restart needed"
	}
	return text
}

// portsText, dışarıdan gelen bağlantıyı dinleyen portlar. Bulut sağlayıcının
// duvarı buradan görünmez: port yine de kapalı olabilir.
func portsText(s *kadranv1.SecurityStatus) string {
	if !s.GetPortsKnown() {
		return unknownStatus
	}
	ports := portNames(s.GetPorts())
	if len(ports) == 0 {
		return "none"
	}
	text := strings.Join(ports, " ")
	if more := s.GetMorePorts(); more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text
}

// portNames yalnız bilinen iki protokolü yazar: sunucunun metni terminale gitmez.
func portNames(list []*kadranv1.ListeningPort) (names []string) {
	for _, p := range list {
		if proto := p.GetProtocol(); proto == "tcp" || proto == "udp" {
			names = append(names, fmt.Sprintf("%s/%d", proto, p.GetNumber()))
		}
	}
	return names
}
