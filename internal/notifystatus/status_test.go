package notifystatus

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func line(s string) string { return fmt.Sprintf("%-511s\n", s) }

func TestRead(t *testing.T) {
	now := time.Unix(1700000000, 0)
	fresh := func(checked int64, channels ...*pb.NotifyChannel) *pb.NotifyStatus {
		return &pb.NotifyStatus{Report: pb.NotifyReport_NOTIFY_REPORT_FRESH, CheckedUnix: checked, Channels: channels}
	}
	bad := &pb.NotifyStatus{Report: pb.NotifyReport_NOTIFY_REPORT_UNREADABLE}
	ok := &pb.NotifyChannel{Name: "telegram", State: pb.NotifyState_NOTIFY_STATE_OK}
	const valid = "v1 1700000000 telegram:ok:0"
	for _, tc := range []struct {
		name, data string
		want       *pb.NotifyStatus
	}{
		{"dolgu", line(valid), fresh(now.Unix(), ok)},
		{"dört kanal", line(valid + " gmail:auth:0 discord:ok:23 slack:other:0"), fresh(now.Unix(), ok,
			&pb.NotifyChannel{Name: "gmail", State: pb.NotifyState_NOTIFY_STATE_AUTH},
			&pb.NotifyChannel{Name: "discord", State: pb.NotifyState_NOTIFY_STATE_OK, LastSentUnix: 23},
			&pb.NotifyChannel{Name: "slack", State: pb.NotifyState_NOTIFY_STATE_OTHER})},
		{"tekrarlı webhook", line(valid + " slack:ok:0 slack:ok:1"), bad},
		{"iki kanal", line("v1 1699999990 telegram:ok:1699999999 gmail:auth:0"), fresh(1699999990,
			&pb.NotifyChannel{Name: "telegram", State: pb.NotifyState_NOTIFY_STATE_OK, LastSentUnix: 1699999999},
			&pb.NotifyChannel{Name: "gmail", State: pb.NotifyState_NOTIFY_STATE_AUTH})},
		{"yapılandırma", line("v1 1700000000 gmail:config:1"), fresh(now.Unix(),
			&pb.NotifyChannel{Name: "gmail", State: pb.NotifyState_NOTIFY_STATE_CONFIG, LastSentUnix: 1})},
		{"ters sıra", line("v1 1700000000 gmail:network:0 telegram:other:0"), fresh(now.Unix(),
			&pb.NotifyChannel{Name: "gmail", State: pb.NotifyState_NOTIFY_STATE_NETWORK},
			&pb.NotifyChannel{Name: "telegram", State: pb.NotifyState_NOTIFY_STATE_OTHER})},
		{"tam beş dakika", line("v1 1699999700 telegram:ok:0"), fresh(1699999700, ok)},
		{"eski", line("v1 1699999699 telegram:ok:0"), &pb.NotifyStatus{Report: pb.NotifyReport_NOTIFY_REPORT_STALE, CheckedUnix: 1699999699}},
		{"eski ve bozuk", line("v1 1699999699 telegram:x:0"), bad},
		{"saat farkı", line("v1 1700000030 telegram:ok:0"), fresh(1700000030, ok)},
		{"gelecek", line("v1 1700000031 telegram:ok:0"), bad},
		{"gelecek teslim", line("v1 1700000000 telegram:ok:1700000031"), bad},
		{"artı", line("v1 +1700000000 telegram:ok:0"), bad},
		{"eksi", line("v1 1700000000 telegram:ok:-1"), bad},
		{"işaretli sıfır", line("v1 1700000000 telegram:ok:+0"), bad},
		{"taşma", line("v1 1700000000 telegram:ok:18446744073709551616"), bad},
		{"sürüm", line("v2 1700000000 telegram:ok:0"), bad},
		{"kanal yok", line("v1 1700000000"), bad},
		{"kanal", line(valid + " mail:ok:0"), bad},
		{"tekrar", line(valid + " telegram:auth:1"), bad},
		{"durum", line(valid + " gmail:unknown:0"), bad},
		{"eksik", line(valid + " gmail:ok"), bad},
		{"fazla", line(valid + ":a"), bad},
		{"sekme", line(valid + "\tgmail:ok:0"), bad},
		{"CRLF", fmt.Sprintf("%-510s\r\n", valid), bad},
		{"iki satır", line(valid + "\ngmail:ok:0"), bad},
		{"iki kayıt", line(valid) + line(valid), bad},
		{"yarım", line(valid)[:511], bad},
		{"boş", "", bad},
		{"büyük", line(valid) + strings.Repeat(" ", 1<<20), bad},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "status")
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			if got := Read(path, now); !proto.Equal(got, tc.want) {
				t.Fatalf("durum = %v, beklenen %v", got, tc.want)
			}
		})
	}
}

func TestReadMissingAndDirectory(t *testing.T) {
	dir := t.TempDir()
	if got := Read(filepath.Join(dir, "missing"), time.Now()); !proto.Equal(got, &pb.NotifyStatus{Report: pb.NotifyReport_NOTIFY_REPORT_MISSING}) {
		t.Fatalf("dosya yok: %v", got)
	}
	if got := Read(dir, time.Now()); got.GetReport() != pb.NotifyReport_NOTIFY_REPORT_UNREADABLE {
		t.Fatalf("dizin: %v", got)
	}
}
