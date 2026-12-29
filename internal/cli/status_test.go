package cli

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func TestStatusNotify(t *testing.T) {
	now := time.Now().Unix()
	info := &pb.GetSystemInfoResponse{Notify: &pb.NotifyStatus{
		Report: pb.NotifyReport_NOTIFY_REPORT_FRESH, CheckedUnix: now,
		Channels: []*pb.NotifyChannel{
			{Name: "telegram", State: pb.NotifyState_NOTIFY_STATE_OK, LastSentUnix: now - 7200},
			{Name: "gmail", State: pb.NotifyState_NOTIFY_STATE_AUTH},
			{Name: "discord", State: pb.NotifyState_NOTIFY_STATE_OK},
			{Name: "slack", State: pb.NotifyState_NOTIFY_STATE_OTHER},
		},
	}}
	c, out, _ := newTestCLI("")
	c.printStatus("test", nil, info)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 9 || !strings.HasPrefix(lines[7], "Discord ") || !strings.HasPrefix(lines[8], "Slack ") ||
		!strings.HasPrefix(lines[5], "Telegram ") || !strings.Contains(lines[5], "working, last message 2h") ||
		!strings.HasPrefix(lines[6], "Gmail ") || !strings.HasSuffix(lines[6], "sign-in refused") {
		t.Errorf("kanal satırları yanlış:\n%s", out)
	}
	out.Reset()
	if c.printStatusJSON("test", &pb.PingResponse{}, info) != ExitOK {
		t.Fatal("JSON yazılamadı")
	}
	var v struct {
		System struct {
			Notify struct {
				Report   string
				Checked  string `json:"checked_unix"`
				Channels []struct {
					Name, State string
					Last        string `json:"last_sent_unix"`
				}
			}
		}
	}
	if err := json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	n := v.System.Notify
	if n.Report != "NOTIFY_REPORT_FRESH" || n.Checked != strconv.FormatInt(now, 10) || len(n.Channels) != 4 ||
		n.Channels[2].Name != "discord" || n.Channels[3].Name != "slack" ||
		n.Channels[0].Name != "telegram" || n.Channels[0].Last != strconv.FormatInt(now-7200, 10) ||
		n.Channels[1].State != "NOTIFY_STATE_AUTH" || n.Channels[1].Last != "0" {
		t.Fatalf("bildirim JSON'u yanlış: %s", out)
	}
}

func TestStatusNotifyReports(t *testing.T) {
	for _, tc := range []struct {
		report pb.NotifyReport
		want   string
	}{
		{pb.NotifyReport_NOTIFY_REPORT_MISSING, "no channel is connected or the sender is not running"},
		{pb.NotifyReport_NOTIFY_REPORT_STALE, "status unknown"},
		{pb.NotifyReport_NOTIFY_REPORT_UNREADABLE, "status unknown"},
		{99, "status unknown"},
	} {
		c, out, _ := newTestCLI("")
		c.printStatus("test", nil, &pb.GetSystemInfoResponse{Notify: &pb.NotifyStatus{
			Report:   tc.report,
			Channels: []*pb.NotifyChannel{{Name: "gmail", State: pb.NotifyState_NOTIFY_STATE_OK}},
		}})
		if !strings.Contains(out.String(), "Alerts ") || !strings.Contains(out.String(), tc.want) || strings.Contains(out.String(), "working") {
			t.Errorf("%v: %s", tc.report, out)
		}
	}
}

func TestStatusNotifyChannelText(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state pb.NotifyState
		want  string
	}{
		{"gmail", pb.NotifyState_NOTIFY_STATE_CONFIG, "configuration error"},
		{"gmail", pb.NotifyState_NOTIFY_STATE_NETWORK, "network error"},
		{"gmail", pb.NotifyState_NOTIFY_STATE_OTHER, "sender error"},
		{"gmail", 99, "status unknown"},
		{"\x1b[2J", pb.NotifyState_NOTIFY_STATE_OK, "status unknown"},
	} {
		c, out, _ := newTestCLI("")
		c.printStatus("test", nil, &pb.GetSystemInfoResponse{Notify: &pb.NotifyStatus{
			Report:   pb.NotifyReport_NOTIFY_REPORT_FRESH,
			Channels: []*pb.NotifyChannel{{Name: tc.name, State: tc.state}},
		}})
		if !strings.Contains(out.String(), tc.want) || strings.Contains(out.String(), "\x1b") || strings.Contains(out.String(), "last message") {
			t.Errorf("%q %v: %s", tc.name, tc.state, out)
		}
	}
}

func TestStatusOldServer(t *testing.T) {
	c, out, _ := newTestCLI("")
	info := &pb.GetSystemInfoResponse{}
	c.printStatus("test", nil, info)
	if strings.Contains(out.String(), "Alerts") || strings.Contains(out.String(), "Gmail") || strings.Contains(out.String(), "Telegram") {
		t.Errorf("eski sunucuya kanal durumu eklendi: %s", out)
	}
	out.Reset()
	if c.printStatusJSON("test", &pb.PingResponse{}, info) != ExitOK || strings.Contains(out.String(), `"notify"`) || !strings.Contains(out.String(), `"host": null`) {
		t.Errorf("eski sunucunun JSON'u değişti: %s", out)
	}
}

func TestStatusSecurity(t *testing.T) {
	fresh := func(edit func(*pb.SecurityStatus)) *pb.SecurityStatus {
		s := &pb.SecurityStatus{
			Report: pb.SecurityReport_SECURITY_REPORT_FRESH, RejectedLogins: new(int32(1610)), Fail2Ban: pb.Fail2BanState_FAIL2BAN_STATE_RUNNING,
			Banned: new(int32(1)), Updates: new(int32(21)), SecurityUpdates: new(int32(18)), PortsKnown: true,
			Ports: []*pb.ListeningPort{{Protocol: "tcp", Number: 22}, {Protocol: "udp", Number: 443}},
		}
		if edit != nil {
			edit(s)
		}
		return s
	}
	for name, tc := range map[string]struct {
		in   *pb.SecurityStatus
		want []string
		not  []string
	}{
		"tam": {fresh(nil), []string{"1610 rejected in 24 h", "blocking, 1 address banned now", "21 waiting, 18 of them security", "tcp/22 udp/443"}, []string{"restart"}},
		"sıfır": {fresh(func(s *pb.SecurityStatus) {
			s.Updates, s.SecurityUpdates, s.Banned = new(int32(0)), new(int32(0)), new(int32(0))
		}), []string{"nothing waiting", "blocking, nobody banned now"}, nil},
		"yeniden başlatma": {fresh(func(s *pb.SecurityStatus) { s.RebootRequired = true }), []string{"restart needed"}, nil},
		// Çalışan ama engellemeyen fail2ban "blocking" gösterilmez.
		"bozuk":  {fresh(func(s *pb.SecurityStatus) { s.Fail2Ban = pb.Fail2BanState_FAIL2BAN_STATE_BROKEN }), []string{"running but blocks nothing"}, []string{"blocking,", "banned now"}},
		"kapalı": {fresh(func(s *pb.SecurityStatus) { s.Fail2Ban = pb.Fail2BanState_FAIL2BAN_STATE_NOT_INSTALLED }), []string{"not installed"}, []string{"blocking"}},
		"durmuş": {fresh(func(s *pb.SecurityStatus) { s.Fail2Ban = pb.Fail2BanState_FAIL2BAN_STATE_STOPPED }), []string{"installed but stopped"}, []string{"blocking"}},
		"okunamadı": {fresh(func(s *pb.SecurityStatus) {
			s.RejectedLogins, s.Updates, s.Fail2Ban, s.PortsKnown, s.Ports = nil, nil, 99, false, nil
		}), []string{"Sign-ins", "fail2ban", "Updates", "Listening"}, []string{" 0", "nothing", "none", "blocking"}},
		"port yok":   {fresh(func(s *pb.SecurityStatus) { s.Ports = nil }), []string{"none"}, nil},
		"fazla port": {fresh(func(s *pb.SecurityStatus) { s.MorePorts = 3 }), []string{"udp/443 and 3 more"}, nil},
		"kapatılan": {fresh(func(s *pb.SecurityStatus) {
			s.ClosedPorts = []*pb.ListeningPort{{Protocol: "tcp", Number: 3306}, {Protocol: "\x1b[2J", Number: 1}}
		}), []string{"Closed", "tcp/3306"}, []string{"\x1b"}},
		"kaçış":      {fresh(func(s *pb.SecurityStatus) { s.Ports[0].Protocol = "\x1b[2J" }), []string{"udp/443"}, []string{"\x1b"}},
		"eski kayıt": {&pb.SecurityStatus{Report: pb.SecurityReport_SECURITY_REPORT_STALE, Updates: new(int32(5))}, []string{"Security", "status unknown"}, []string{"waiting"}},
	} {
		c, out, _ := newTestCLI("")
		c.printStatus("test", nil, &pb.GetSystemInfoResponse{Security: tc.in})
		for _, want := range tc.want {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%s: %q yok:\n%s", name, want, out)
			}
		}
		lines := securityLines(out.String())
		for _, not := range tc.not {
			if strings.Contains(lines, not) {
				t.Errorf("%s: %q olmamalı:\n%s", name, not, lines)
			}
		}
	}
	c, out, _ := newTestCLI("")
	info := &pb.GetSystemInfoResponse{}
	if c.printStatusJSON("test", &pb.PingResponse{}, info) != ExitOK || strings.Contains(out.String(), `"security"`) {
		t.Errorf("eski sunucunun JSON'u değişti: %s", out)
	}
	c.printStatus("test", nil, info)
	if securityLines(out.String()) != "" {
		t.Errorf("eski sunucuda güvenlik satırı var: %s", out)
	}
}

// securityLines, çıktının yalnız güvenlik satırları.
func securityLines(out string) string {
	var b strings.Builder
	for line := range strings.Lines(out) {
		for _, label := range []string{"Security", "Sign-ins", "fail2ban", "Updates", "Listening"} {
			if strings.HasPrefix(strings.TrimSpace(line), label) {
				b.WriteString(line)
			}
		}
	}
	return b.String()
}
