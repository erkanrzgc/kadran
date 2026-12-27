package toolrun

import (
	"strings"
	"testing"
)

func TestEnvironmentLeavesTokensOut(t *testing.T) {
	for _, key := range []string{"VERCEL_TOKEN", "VERCEL_PROJECT_ID", "RAILWAY_TOKEN", "RAILWAY_API_TOKEN", "RAILWAY_PROJECT_ID"} {
		t.Setenv(key, "sentinel")
	}
	env := environment()
	if len(env) == 0 {
		t.Fatal("empty environment")
	}
	for _, entry := range env {
		if strings.Contains(entry, "sentinel") {
			t.Fatal("inherited", entry)
		}
	}
}

func TestValidHost(t *testing.T) {
	for host, want := range map[string]bool{
		"a.example.org": true, "localhost": false, "": false, "a.example.org:80": false,
		"user@a.example.org": false, "a.example.org/x": false, "-a.example.org": false,
	} {
		if ValidHost(host) != want {
			t.Fatal(host)
		}
	}
}
