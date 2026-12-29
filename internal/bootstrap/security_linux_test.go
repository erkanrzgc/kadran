package bootstrap

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// PATH yalnız sahte yönetim araçlarını ve izin verilen yardımcıları içerir.
// Kurulu bir aracı gizlediğimizde ana makinenin aracına düşmeyelim.
type securityEnv struct {
	t    *testing.T
	root string
}

const fakeSecurityTool = `#!/bin/bash
tool=${0##*/}
echo "$tool $* $DEBIAN_FRONTEND $NEEDRESTART_MODE" >> "$K/log"
echo 'private 198.51.100.27' >&2
case $tool in
apt-get)
 if flock -n "$K/etc/kadran" true; then echo unlocked >> "$K/log"; exit 1; fi
 case " $* " in
 *" -s upgrade "*) cat "$K/plan";;
 *" install "*) for x in nft fail2ban-client; do
   if [ -f "$K/$x" ]; then mv "$K/$x" "$K/bin/$x"; fi
 done;;
 *" upgrade "*)
   [[ /proc/$$/fd/1 -ef /dev/null ]] || exit 1
   if [[ -f $K/want-note ]]; then grep -Fxq -f "$K/want-note" "$K/output" || exit 1; fi
   [ ! -f "$K/broken" ] || exit 1
   touch "$K/run/reboot-required";;
 esac;;
sshd) echo 'port 2022'; echo 'port 2222';;
systemctl) [ ! -f "$K/broken" ] || exit 1; touch "$K/started";;
systemd-run)
 unset NEEDRESTART_MODE DEBIAN_FRONTEND
 [[ " $* " == *" --pipe "* ]] || exec >/dev/null
 if [[ -f $K/disconnected ]]; then exec > >(exit 0); wait; fi
 while [[ $1 == -* ]]; do
  if [[ $1 == -p ]]; then shift; fi
  shift
 done
 exec "$@" ;;
fail2ban-client)
 [ -f "$K/started" ] || exit 1
 case "$*" in
 "get sshd banip") cat "$K/list";;
 "get sshd actions") cat "$K/action";;
 "set sshd banip "*)
  if flock -n "$K/etc/kadran" true; then exit 1; fi
  echo "$4" >> "$K/list"
  [ -f "$K/ghost" ] || echo "$4" >> "$K/rules";;
 "set sshd unbanip "*)
  if flock -n "$K/etc/kadran" true; then exit 1; fi
  [ -f "$K/stale" ] || sed -i "\|^$4$|d" "$K/list"
  [ -f "$K/stuck" ] || sed -i "\|^$4$|d" "$K/rules";;
 esac;;
nft) [ ! -f "$K/unreadable" ] || exit 1
 sed 's/^/elements = { /;s/$/ }/' "$K/rules";;
iptables|ip6tables) sed 's|^|-A f2b-sshd -s |;s|$| -j DROP|' "$K/rules";;
esac`

// Sayfa sonucu bir sonraki zamanlayıcı koşusunu beklemeden görsün.
const guardRefresh = "systemctl restart kadran-guard.service"

const jailFile = "etc/fail2ban/jail.d/zz-kadran-sshd.local"

func (e securityEnv) write(path, body string) {
	e.t.Helper()
	p := filepath.Join(e.root, path)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0700); err != nil {
		e.t.Fatal(err)
	}
}
func (e securityEnv) read(path string) string {
	b, _ := os.ReadFile(filepath.Join(e.root, path))
	return string(b)
}
func newSecurityEnv(t *testing.T, missing ...string) securityEnv {
	e := securityEnv{t, t.TempDir()}
	for _, name := range strings.Fields("apt-get fail2ban-client nft iptables ip6tables systemctl systemd-run sshd") {
		e.write("bin/"+name, fakeSecurityTool)
	}
	for _, name := range missing {
		if err := os.Rename(e.root+"/bin/"+name, e.root+"/"+name); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range strings.Fields("bash flock timeout python3 grep sed awk cat mktemp cp mv rm touch sleep true") {
		p, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.Symlink(p, e.root+"/bin/"+name); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"etc/kadran/.test", "etc/fail2ban/jail.d/.test", "run/.test", "list", "rules", "started", "plan"} {
		e.write(p, "")
	}
	e.write("etc/os-release", "ID=ubuntu\n")
	e.write("action", "The jail sshd has the following actions:\nnftables-multiport\n")
	return e
}

func (e securityEnv) run(ok bool, args ...string) string {
	e.t.Helper()
	script := strings.NewReplacer("/etc/", e.root+"/etc/", "/run/", e.root+"/run/", "sleep 1", "sleep 0.01").Replace(remoteSecurity)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", append([]string{"-c", script, "_"}, args...)...)
	cmd.Env = []string{"PATH=" + e.root + "/bin", "K=" + e.root}
	const connection = "198.51.100.27 54321 203.0.113.2 2022"
	if e.read("sudo") != "" {
		cmd.Stdin = strings.NewReader(connection + "\n")
	} else {
		cmd.Env = append(cmd.Env, "SSH_CONNECTION="+connection)
	}
	f, err := os.Create(filepath.Join(e.root, "output"))
	if err != nil {
		e.t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = f, f
	err = cmd.Run()
	f.Close()
	out := e.read("output")
	if (err == nil) != ok || strings.Contains(out, "private") || (args[0] != "bans" && strings.Contains(out, "198.51.100.27")) {
		e.t.Fatalf("%v: %v %s\n%s", args, err, out, e.read("log"))
	}
	return out
}
func securityContains(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(s, p) {
			t.Fatalf("%q yok: %s", p, s)
		}
	}
}

func TestSecurityBans(t *testing.T) {
	e := newSecurityEnv(t)
	securityContains(t, e.run(true, "bans"), "nobody is blocked")
	e.write("list", "203.0.113.1 2001:db8::a\n")
	if got := e.run(true, "bans"); got != "203.0.113.1\n2001:db8::a\n" {
		t.Fatal(got)
	}
	securityContains(t, e.run(true, "unban", "203.0.113.10"), "not blocked")
	if log := e.read("log"); strings.Contains(log, "kadran-guard.service") {
		t.Fatal(log)
	}
	if err := os.Remove(e.root + "/started"); err != nil {
		t.Fatal(err)
	}
	securityContains(t, e.run(false, "bans"), "not running")
	securityContains(t, newSecurityEnv(t, "fail2ban-client").run(false, "bans"), "not installed")
}
func TestSecurityUnban(t *testing.T) {
	for _, ip := range []string{"1.2.3.400", "fe80::1%en0", "2001:::2", "1.2.3.4/32", "1.2.3.4;id", "host"} {
		e := newSecurityEnv(t)
		securityContains(t, e.run(false, "unban", ip), "IPv4")
		if strings.Contains(e.read("log"), "set sshd") {
			t.Fatal(ip)
		}
	}
	for _, mode := range []string{"ok", "stale", "stuck", "unreadable", "iptables"} {
		t.Run(mode, func(t *testing.T) {
			e := newSecurityEnv(t)
			ip := "2001:db8::1"
			e.write("list", ip+"\n")
			e.write("rules", ip+"\n")
			e.write(mode, "")
			if mode == "iptables" {
				e.write("action", "iptables-multiport")
				ip = "203.0.113.1"
				e.write("list", ip+"\n")
				e.write("rules", ip+"\n")
			}
			out := e.run(mode == "ok" || mode == "iptables", "unban", ip)
			if mode == "ok" {
				securityContains(t, out, ip)
				securityContains(t, e.read("log"), "nft list ruleset", guardRefresh)
			}
			if mode == "iptables" {
				securityContains(t, e.read("log"), "iptables -S")
			}
		})
	}
}

func TestSecurityFail2ban(t *testing.T) {
	for _, missing := range [][]string{{"fail2ban-client", "nft"}, {"nft"}, {}} {
		e := newSecurityEnv(t, missing...)
		if len(missing) == 1 {
			e.write("sudo", "1")
		}
		if err := os.Remove(e.root + "/started"); err != nil {
			t.Fatal(err)
		}
		e.write("list", "192.0.2.1\n198.51.100.27\n")
		e.write("rules", e.read("list"))
		out := e.run(true, "fail2ban")
		log := e.read("log")
		securityContains(t, log, guardRefresh, "sshd -T", "systemctl enable --now fail2ban", "fail2ban-client reload", "set sshd banip 192.0.2.2 ", "nft list ruleset", "set sshd unbanip 192.0.2.2 ")
		securityContains(t, e.read(jailFile), "[sshd]", "enabled = true", "port = 2022,2222")
		if e.read("list") != "192.0.2.1\n" || e.read("rules") != "192.0.2.1\n" || strings.Contains(out, "192.0.2.") {
			t.Fatal(out, log)
		}
		switch len(missing) {
		case 2:
			securityContains(t, log, "install -y --no-remove fail2ban nftables", "DPkg::Lock::Timeout=", "noninteractive l")
		case 1:
			securityContains(t, log, "install -y --no-remove nftables")
		case 0:
			if strings.Contains(log, "apt-get") {
				t.Fatal(log)
			}
		}
	}
}
func TestSecurityOperatorJail(t *testing.T) {
	for _, p := range []string{"etc/fail2ban/jail.local", "etc/fail2ban/jail.d/ops.local"} {
		e := newSecurityEnv(t)
		original := " [sshd] # ops\nport = 2022\n"
		e.write(p, original)
		e.write("action", "iptables-multiport")
		securityContains(t, e.run(true, "fail2ban"), "existing")
		securityContains(t, e.read("log"), "iptables -S")
		if e.read(jailFile) != "" || e.read(p) != original {
			t.Fatal(p)
		}
	}
}
func TestSecurityRollback(t *testing.T) {
	for _, mode := range []string{"ghost", "stuck", "broken", "unreadable"} {
		t.Run(mode, func(t *testing.T) {
			e := newSecurityEnv(t)
			e.write(mode, "")
			old := "[sshd]\nport = 8022\n"
			if mode == "broken" {
				old = ""
			} else {
				e.write(jailFile, old)
			}
			out := e.run(false, "fail2ban")
			if mode == "ghost" {
				securityContains(t, out, "fail2ban is running but does not block anything")
			}
			if e.read(jailFile) != old || e.read("list") != "" {
				t.Fatal(out, e.read("log"))
			}
			if old == "" {
				if _, err := os.Stat(e.root + "/" + jailFile); !os.IsNotExist(err) {
					t.Fatal("yeni dosya geri alınmadı")
				}
			}
			if rest, _ := filepath.Glob(e.root + "/" + jailFile + ".*"); len(rest) > 0 {
				t.Fatal(rest)
			}
		})
	}
}
func TestSecurityUpdatesWarnsAboutDocker(t *testing.T) {
	const note = "note: upgrading Docker can restart your apps, so sites may be unreachable for a short time"
	for _, name := range []string{"docker-ce", "docker.io", "containerd", "containerd.io", "docker-ce-cli"} {
		for _, args := range [][]string{{"updates"}, {"updates", "install"}} {
			e := newSecurityEnv(t)
			e.write("plan", "Inst "+name+" [1] (2 Docker:x [amd64])\n")
			want := name == "docker-ce" || name == "docker.io"
			if want {
				e.write("want-note", note+"\n")
			}
			out := e.run(true, args...)
			if strings.Contains(out, "note:") != want || strings.Count(e.read("log"), "-s upgrade") != 1 {
				t.Fatalf("%s %v: %s\n%s", name, args, out, e.read("log"))
			}
			if want {
				securityContains(t, out, note)
			}
		}
	}
}

func TestSecurityUpdatesDisconnected(t *testing.T) {
	e := newSecurityEnv(t)
	e.write("plan", "Inst docker-ce [1] (2 Docker:x [amd64])\n")
	e.write("disconnected", "")
	securityContains(t, e.run(true, "updates", "install"), "upgrade completed", "reboot required: yes")
}

func TestSecurityUpdates(t *testing.T) {
	for _, mode := range []string{"plan", "install", "remove", "broken", "other", "summary"} {
		t.Run(mode, func(t *testing.T) {
			e := newSecurityEnv(t)
			plan := "Inst openssl [1.1] (1.2 Ubuntu:24.04/noble-security [amd64])\nInst foo-security [2] (3 Debian:13/stable [amd64])\n"
			if mode == "remove" {
				plan += "Remv bar [1]\n"
			}
			if mode == "summary" {
				plan += "2 upgraded, 0 newly installed, 1 to remove and 0 not upgraded.\n"
			}
			if mode == "other" {
				e.write("etc/os-release", "ID=fedora\n")
			}
			e.write("plan", plan)
			if mode == "broken" || mode == "plan" {
				// Listeleme, guard yeniden başlatılamasa da başarılı olmalı.
				e.write("broken", "")
			}
			args := []string{"updates"}
			if mode != "plan" {
				args = append(args, "install")
			}
			out := e.run(mode == "install" || mode == "plan", args...)
			log := e.read("log")
			if mode == "other" {
				if strings.Contains(log, "apt-get") {
					t.Fatal(log)
				}
				return
			}
			securityContains(t, log, "update", "-s upgrade")
			if mode == "plan" {
				securityContains(t, out, "openssl 1.1 → 1.2 (security)", "foo-security 2 → 3 (regular)", "total: 2", "reboot required: no")
				securityContains(t, log, guardRefresh)
				if strings.Contains(out, "Docker") {
					t.Fatal(out, log)
				}
				if strings.Contains(log, "systemd-run") {
					t.Fatal(log)
				}
			}
			if mode == "install" {
				securityContains(t, out, "reboot required: yes")
				securityContains(t, log, guardRefresh, "systemd-run", "--wait", "RuntimeMaxSec=", "--no-remove", "--force-confdef", "--force-confold upgrade noninteractive l", "DPkg::Lock::Timeout=")
			}
			if mode == "remove" || mode == "summary" {
				securityContains(t, out, "remove packages")
			}
			if (mode == "remove" || mode == "summary" || mode == "plan") && strings.Contains(log, "--force-confold") {
				t.Fatal(log)
			}
			if strings.Contains(log, "systemctl reboot") {
				t.Fatal(log)
			}
		})
	}
}
