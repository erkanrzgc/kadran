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
		},
	}}
	c, out, _ := newTestCLI("")
	c.printStatus("test", nil, info)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 7 || !strings.HasPrefix(lines[5], "Telegram ") || !strings.Contains(lines[5], "working, last message 2h") ||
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
	if n.Report != "NOTIFY_REPORT_FRESH" || n.Checked != strconv.FormatInt(now, 10) || len(n.Channels) != 2 ||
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
