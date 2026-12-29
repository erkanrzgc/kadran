package bootstrap

import (
	"strings"
	"testing"
)

func TestGuardUnits(t *testing.T) {
	check := func(name string, required, forbidden []string) {
		t.Helper()
		values := map[string][]string{}
		for _, line := range strings.Split(unitOku(t, name), "\n") {
			if key, value, ok := strings.Cut(line, "="); ok {
				key = strings.TrimSpace(key)
				values[key] = append(values[key], strings.TrimSpace(value))
			}
		}
		for _, want := range required {
			k, v, _ := strings.Cut(want, "=")
			if got := values[k]; len(got) != 1 || got[0] != v {
				t.Errorf("%s: %s bekleniyor, bulunan %q", name, want, got)
			}
		}
		for _, k := range forbidden {
			if _, ok := values[k]; ok {
				t.Errorf("%s: %s olmamalı", name, k)
			}
		}
	}
	check("kadran-guard.service", []string{
		"Type=oneshot", "DynamicUser=yes", "SupplementaryGroups=systemd-journal adm",
		"ExecStart=/usr/local/lib/kadran/guard/kadran-guard.sh",
		"StateDirectory=kadran-guard", "StateDirectoryMode=0700", "StandardOutput=file:/run/kadran-guard.status", "StandardError=journal",
		"ProtectSystem=strict", "ProtectHome=yes", "PrivateTmp=yes", "PrivateDevices=yes", "ProtectKernelTunables=yes",
		"ProtectKernelModules=yes", "ProtectKernelLogs=yes", "ProtectControlGroups=yes", "ProtectClock=yes", "ProtectHostname=yes",
		"ProtectProc=invisible", "NoNewPrivileges=yes", "RestrictSUIDSGID=yes", "RestrictNamespaces=yes", "RestrictRealtime=yes",
		"LockPersonality=yes", "MemoryDenyWriteExecute=yes", "SystemCallArchitectures=native", "SystemCallFilter=@system-service",
		"SystemCallErrorNumber=EPERM", "CapabilityBoundingSet=", "AmbientCapabilities=", "IPAddressDeny=any",
		"RestrictAddressFamilies=AF_NETLINK AF_UNIX", "LogLevelMax=notice", "TimeoutStartSec=2min", "Nice=10", "IOSchedulingClass=idle", "IgnoreSIGPIPE=no",
	}, []string{"User", "PrivateNetwork", "IPAddressAllow", "ReadWritePaths", "LoadCredential"})
	check("kadran-guard.timer", []string{"OnBootSec=3min", "OnUnitActiveSec=15min", "WantedBy=timers.target"}, nil)
}
