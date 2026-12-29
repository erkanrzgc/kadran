package cli

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func TestSecurityCLI(t *testing.T) {
	for _, tc := range []struct{ line, suffix string }{
		{"bans -sudo ops@h", "'bans'"},
		{"ports -sudo ops@h", "'list'"},
		{"close -sudo 65535/udp ops@h", "'hold' 'udp' '65535'"},
		{"open 1/tcp root@h", "'open' 'tcp' '1'"},
		{"unban -sudo 2001:0DB8:0::1 ops@h", "'unban' '2001:db8::1'"},
		{"unban 203.0.113.7 root@h", "'unban' '203.0.113.7'"},
		{"fail2ban -sudo ops@h", "'fail2ban'"},
		{"updates -sudo ops@h", "'updates'"},
		{"updates -sudo -install ops@h", "'updates' 'install'"},
	} {
		t.Run(tc.line, func(t *testing.T) {
			args := strings.Fields("security " + tc.line)
			inv, err := Inspect(args)
			if err != nil || inv.Class != ClassRoot {
				t.Errorf("Inspect: %+v %v", inv, err)
			}
			c, _, _ := newTestCLI("")
			var remote, host string
			c.command = func(ctx context.Context, name string, a ...string) *exec.Cmd {
				if _, ok := ctx.Deadline(); !ok || name != "ssh" {
					t.Fatal(name)
				}
				host, remote = a[len(a)-2], a[len(a)-1]
				return exec.Command("kadran-test-no-such-program")
			}
			code := c.run(context.Background(), args)
			if args[1] == "fail2ban" && !strings.Contains(remote, "SSH_CONNECTION-}\" | sudo -n --") {
				t.Fatal("sudo bağlantı adresini kaybeder")
			}
			if code != ExitError || host != args[len(args)-1] || !strings.HasSuffix(remote, tc.suffix) || strings.Contains(remote, "sudo -n -- bash") != strings.Contains(tc.line, "-sudo") {
				t.Fatalf("kod=%d hedef=%q son=%q", code, host, remote[max(0, len(remote)-90):])
			}
		})
	}
}

func TestSecurityRejectsBeforeSSH(t *testing.T) {
	for _, line := range []string{
		"ports 1/tcp root@h", "close root@h", "open root@h", "close 0/tcp root@h",
		"open 65536/udp root@h", "close +2/tcp root@h", "open 022/tcp root@h", "close 42 root@h",
		"close 22/TCP root@h", "open 42/udp;id root@h", "close 2/tcp kadran-client@h",
		"", "bad root@h", "unban root@h", "bans -install root@h", "updates a root@h", "fail2ban",
		"bans kadran-client@h", "unban fe80::1%eth0 root@h", "unban 1.2.3.4/32 root@h",
		"unban name root@h", "unban 1.2.3.4;id root@h", "unban 999.1.1.1 root@h",
	} {
		c, _, e := newTestCLI("")
		hook := &sshKancasi{}
		c.command = hook.command
		if code := c.run(context.Background(), strings.Fields("security "+line)); code == ExitOK || hook.sawSSH() || e.Len() == 0 {
			t.Errorf("%q: %d %v %s", line, code, hook.names, e)
		}
	}
}
