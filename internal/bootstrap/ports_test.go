package bootstrap

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

const portID = "0123456789abcdef0123456789abcdef"

func TestPortsProcess(t *testing.T) {
	switch os.Getenv("KADRAN_PORTS_TEST") {
	case "hold":
		fmt.Println(portID)
	case "keep":
		fmt.Println("blocked")
	case "bad":
		fmt.Println(portID + ";id")
	case "old":
		fmt.Fprintln(os.Stderr, "ports: Upgrade the server first")
		os.Exit(1)
	case "lost":
		fmt.Fprintln(os.Stderr, "private")
		os.Exit(255)
	default:
		return
	}
	os.Exit(0)
}

func TestPortsSSH(t *testing.T) {
	for _, tc := range []struct{ a, b, want string }{
		{"hold", "keep", ""}, {"hold", "lost", "SSH"}, {"lost", "", "SSH"}, {"bad", "", "invalid"}, {"old", "", "Upgrade the server first"},
	} {
		t.Run(tc.a+tc.b, func(t *testing.T) {
			var calls int
			opts := KeyOptions{Host: "ops@server", Sudo: true, Command: func(ctx context.Context, name string, args ...string) *exec.Cmd {
				calls++
				if name != "ssh" || calls > 2 || args[len(args)-2] != "ops@server" {
					t.Fatal(name, args)
				}
				remote := args[len(args)-1]
				if !strings.Contains(remote, "SSH_CONNECTION") || !strings.Contains(remote, "sudo -n --") || !strings.Contains(remote, "/usr/local/lib/kadran/ports") || !strings.Contains(remote, "Upgrade the server first") {
					t.Fatal(remote)
				}
				action := tc.a
				if calls == 1 {
					if !strings.HasSuffix(remote, "'hold' 'tcp' '3306'") {
						t.Fatal(remote)
					}
				} else {
					action = tc.b
					if !strings.HasSuffix(remote, "'keep' '"+portID+"'") || !strings.Contains(strings.Join(args[:len(args)-2], " "), "-o ControlMaster=no -o ControlPath=none") {
						t.Fatal(args)
					}
				}
				cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPortsProcess$")
				cmd.Env = append(os.Environ(), "KADRAN_PORTS_TEST="+action)
				return cmd
			}}
			var out strings.Builder
			err := Security(context.Background(), opts, "close", "3306/tcp", &out)
			if (calls == 2) != (tc.b != "") || calls == 0 || strings.Contains(out.String(), portID) || strings.Contains(fmt.Sprint(err), "private") {
				t.Fatal(calls, err, out.String())
			}
			if tc.want == "" {
				if err != nil || out.String() != "blocked\n" {
					t.Fatal(err, out.String())
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) || out.Len() != 0 {
				t.Fatal(err, out.String())
			}
		})
	}
}

func TestPortsInstall(t *testing.T) {
	for name, path := range map[string]string{
		"kadran-ports.sh":      "deploy/ports/kadran-ports.sh",
		"kadran-ports.service": "deploy/systemd/kadran-ports.service",
		"kadran-ports.timer":   "deploy/systemd/kadran-ports.timer",
	} {
		if unitFiles[name] != path {
			t.Errorf("pakette %s bekleniyor, bulunan %q", path, unitFiles[name])
		}
	}
	unit := unitOku(t, "kadran-ports.service")
	if strings.Contains(unit, "RemainAfterExit") || strings.Contains(unit, "ReadWritePaths") || strings.Contains(unit, "WantedBy=") {
		t.Error("yalnız zamanlayıcı etkinleştirilmeli, birim ek yazma izni almadan tekrar çalışabilmeli")
	}
	for _, s := range []string{
		"Type=oneshot", "ConditionPathExists=/etc/kadran/ports.conf",
		"ExecStart=/usr/local/lib/kadran/ports boot", "CapabilityBoundingSet=CAP_NET_ADMIN",
		"ProtectSystem=strict", "NoNewPrivileges=yes", "RuntimeDirectory=kadran-ports kadran-ports-status",
		"RuntimeDirectoryMode=0700", "RuntimeDirectoryPreserve=yes",
	} {
		if !strings.Contains("\n"+unit+"\n", "\n"+s+"\n") {
			t.Error(s)
		}
	}
	timer := unitOku(t, "kadran-ports.timer")
	for _, s := range []string{"OnBootSec=0", "OnUnitActiveSec=15min", "AccuracySec=1s", "WantedBy=timers.target"} {
		if !strings.Contains("\n"+timer+"\n", "\n"+s+"\n") {
			t.Error(s)
		}
	}
	b, err := installScript.ReadFile("install.sh")
	if err != nil || !strings.Contains(string(b), "\nports_kur\n") {
		t.Fatal("kurulum çağrısı yok")
	}
}
