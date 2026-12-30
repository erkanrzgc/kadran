// Package guardstatus, yetkisiz güvenlik okuyucusunun v1 kaydını ayrıştırır.
package guardstatus

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/statusfile"
)

type Report int

const (
	Missing Report = iota
	Fresh
	Stale
	Unreadable
)

type Fail2Ban string

const (
	None    Fail2Ban = "none"
	Stopped Fail2Ban = "stopped"
	Running Fail2Ban = "running"
	Broken  Fail2Ban = "broken"
	Unknown Fail2Ban = "unknown"
)

type Port struct {
	Proto  string
	Number int
}

// Status yalnız Fresh iken ölçüm içerir. nil sayaç okunamamıştır.
// PortsKnown doğru ve Ports boş ise dışarıda dinleyici görülmemiştir.
type Status struct {
	Report            Report
	CheckedUnix       int64
	SSH               *int
	Fail2Ban          Fail2Ban
	Banned, Bans      *int
	Updates, Security *int
	Reboot            bool
	ListsUnix         *int64
	PortsKnown        bool
	Ports             []Port
	More              int
}

const maxPorts = 40

// freshFor, okuyucunun 15 dakikalık zamanlayıcısının iki koşusu ve pay.
const freshFor = 40 * time.Minute

// Read eski bir kaydı da önce bütünüyle doğrular.
func Read(path string, now time.Time) Status {
	bad := Status{Report: Unreadable}
	line, err := statusfile.Read(path, 1024)
	if errors.Is(err, os.ErrNotExist) {
		return Status{Report: Missing}
	}
	if err != nil {
		return bad
	}
	fields := strings.Split(line, " ")
	keys := [...]string{"ssh", "fail2ban", "banned", "bans", "updates", "security", "reboot", "lists", "ports", "more"}
	if len(fields) != len(keys)+2 || fields[0] != "v1" {
		return bad
	}
	limit := now.Add(30 * time.Second).Unix()
	checked, ok := timestamp(fields[1], limit)
	if !ok {
		return bad
	}
	s := Status{Report: Fresh, CheckedUnix: checked}
	for i, key := range keys {
		value, ok := strings.CutPrefix(fields[i+2], key+"=")
		if !ok || !s.set(key, value, limit) {
			return bad
		}
	}
	if s.More > 0 && len(s.Ports) != maxPorts {
		return bad
	}
	if checked < now.Add(-freshFor).Unix() {
		return Status{Report: Stale}
	}
	return s
}

func timestamp(value string, limit int64) (int64, bool) {
	n, err := strconv.ParseUint(value, 10, 63)
	return int64(n), err == nil && n > 0 && int64(n) <= limit
}

func (s *Status) set(key, value string, limit int64) bool {
	switch key {
	case "fail2ban":
		s.Fail2Ban = Fail2Ban(value)
		switch s.Fail2Ban {
		case None, Stopped, Running, Broken, Unknown:
			return true
		}
		return false
	case "reboot":
		s.Reboot = value == "1"
		return s.Reboot || value == "0"
	case "lists":
		if value == "-" {
			return true
		}
		n, ok := timestamp(value, limit)
		s.ListsUnix = &n
		return ok
	case "ports":
		return s.parsePorts(value)
	case "more":
		n, err := strconv.ParseUint(value, 10, 31)
		s.More = int(n)
		return err == nil
	}
	if value == "-" {
		return true
	}
	n, err := strconv.ParseUint(value, 10, 31)
	if err != nil {
		return false
	}
	switch key {
	case "ssh":
		s.SSH = new(int(n))
	case "banned":
		s.Banned = new(int(n))
	case "bans":
		s.Bans = new(int(n))
	case "updates":
		s.Updates = new(int(n))
	case "security":
		s.Security = new(int(n))
	default:
		return false
	}
	return true
}

func (s *Status) parsePorts(value string) bool {
	s.PortsKnown = value != "unknown"
	if !s.PortsKnown {
		return true
	}
	ports, ok := portList(value, maxPorts)
	s.Ports = ports
	return ok
}

// portList, "tcp/22,udp/443" biçimli sıralı listeyi okur; "-" boş listedir.
func portList(value string, limit int) (ports []Port, ok bool) {
	if value == "-" {
		return nil, true
	}
	var prev Port
	for item := range strings.SplitSeq(value, ",") {
		proto, num, ok := strings.Cut(item, "/")
		if !ok || (proto != "tcp" && proto != "udp") || len(ports) >= limit || strings.HasPrefix(num, "0") {
			return nil, false
		}
		n, err := strconv.ParseUint(num, 10, 16)
		if err != nil || n == 0 || proto < prev.Proto || (proto == prev.Proto && int(n) <= prev.Number) {
			return nil, false
		}
		prev = Port{proto, int(n)}
		ports = append(ports, prev)
	}
	return ports, true
}
