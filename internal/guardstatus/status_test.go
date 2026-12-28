package guardstatus

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const sample = "v1 1700000000 ssh=0 fail2ban=running banned=1 bans=3 updates=8 security=4 reboot=1 lists=1699999900 ports=tcp/22,tcp/443,udp/65535 more=0"

func line(s string) string { return fmt.Sprintf("%-1023s\n", s) }

func TestRead(t *testing.T) {
	now := time.Unix(1700000000, 0)
	path := filepath.Join(t.TempDir(), "status")
	check := func(data string, want Status) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if got := Read(path, now); !reflect.DeepEqual(got, want) {
			t.Fatalf("durum = %+v, beklenen %+v", got, want)
		}
	}
	full := Status{
		Report: Fresh, CheckedUnix: now.Unix(), SSH: new(0), Fail2Ban: Running,
		Banned: new(1), Bans: new(3), Updates: new(8), Security: new(4),
		Reboot: true, ListsUnix: new(int64(1699999900)), PortsKnown: true,
		Ports: []Port{{"tcp", 22}, {"tcp", 443}, {"udp", 65535}},
	}
	check(line(sample), full)
	for _, stamp := range []int64{1699997600, 1700000030} {
		full.CheckedUnix = stamp
		check(line(strings.Replace(sample, "1700000000", fmt.Sprint(stamp), 1)), full)
	}
	check(line(strings.Replace(sample, "1700000000", "1699997599", 1)), Status{Report: Stale})
	for _, state := range []Fail2Ban{None, Stopped, Unknown, Broken} {
		check(line("v1 1700000000 ssh=- fail2ban="+string(state)+" banned=- bans=- updates=- security=- reboot=0 lists=- ports=unknown more=0"), Status{Report: Fresh, CheckedUnix: now.Unix(), Fail2Ban: state})
	}
	full.CheckedUnix = now.Unix()
	full.Ports = nil
	const ports = "tcp/22,tcp/443,udp/65535"
	check(line(strings.Replace(sample, ports, "-", 1)), full)
	var names []string
	for i := 1; i <= 40; i++ {
		full.Ports = append(full.Ports, Port{"tcp", i})
		names = append(names, fmt.Sprintf("tcp/%d", i))
	}
	full.More = 5
	many := strings.Replace(sample, ports+" more=0", strings.Join(names, ",")+" more=5", 1)
	check(line(many), full)
	bad := Status{Report: Unreadable}
	for _, tc := range [][2]string{
		{"v1", "v2"}, {"1700000000", "0"}, {"1700000000", "1700000031"}, {"1700000000", "-1"},
		{"1699999900", "1700000031"}, {"1699999900", "-5"}, {"ssh=0", "ssh=+0"}, {"ssh=0", "ssh=-1"},
		{"ssh=0", "ssh=2147483648"}, {"ssh=0", "ssh="}, {"ssh=0", "ssh=0 ssh=2"}, {"ssh=0", "other=0"},
		{"banned=1 bans=3", "bans=3 banned=1"}, {"bans=3", "banned=2"}, {"banned=1 ", ""}, {"banned=1", "banned=x"},
		{"bans=3", "bans=-3"}, {"updates=8", "updates=99999999999999999999"}, {"security=4", "security=1.2"},
		{"reboot=1", "reboot=2"}, {"running", "ok"}, {"more=0", "more=-"}, {"more=0", "more=1"}, {"more=0", "more=0 x=9"},
		{ports, "tcp/0"}, {ports, "tcp/65536"}, {ports, "tcp/-1"}, {ports, "sctp/22"}, {ports, "tcp/22,tcp/22"},
		{ports, "tcp/80,tcp/9"}, {ports, "udp/1,tcp/1"}, {ports, "tcp/22,"}, {ports, ""}, {ports, "tcp/0022"},
		{" ssh", "  ssh"}, {" ssh", "\tssh"}, {" ssh", "\nssh"},
	} {
		t.Logf("%q → %q", tc[0], tc[1])
		check(line(strings.Replace(sample, tc[0], tc[1], 1)), bad)
	}
	for _, data := range []string{
		"", line(sample)[:1023], line(sample)[:1023] + " ", line(sample) + strings.Repeat(" ", 1<<20),
		line(strings.Replace(many, "tcp/40", "tcp/40,tcp/41", 1)),
		line(strings.Replace(sample, "1700000000", "1699997599", 1) + " x=1"),
	} {
		check(data, bad)
	}
}

func TestPaths(t *testing.T) {
	dir := t.TempDir()
	if Read(filepath.Join(dir, "missing"), time.Now()).Report != Missing || Read(dir, time.Now()).Report != Unreadable {
		t.Fatal("eksik dosya ve dizin ayırt edilmedi")
	}
}
