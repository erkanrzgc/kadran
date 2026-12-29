package catalog

import (
	"regexp"
	"strings"
	"testing"
)

func TestServices(t *testing.T) {
	for _, id := range []string{"mysql", "mongodb", "rabbitmq"} {
		if _, ok := FindService(id); !ok {
			t.Fatal(id)
		}
	}
	for _, s := range Services() {
		checkParts(t, App{Parts: []Part{s.Part}, Secrets: s.Secrets})
		if s.About.EN == "" || s.About.TR == "" || !regexp.MustCompile("^[0-9a-f]{40}$").MatchString(s.Commit) || !regexp.MustCompile("^sha256:[0-9a-f]{64}$").MatchString(s.Pin.Digest) {
			t.Error(s.Name)
		}
		if !strings.Contains(s.Recipe().Files()["services/"+s.Name+"/Dockerfile"], "@"+s.Pin.Digest) {
			t.Error(s.Name)
		}
		settings := s.Settings(nil)
		if len(settings.App) != len(s.Connect) || len(s.Connect) == 0 {
			t.Error(s.Name)
		}
		for _, v := range settings.App {
			if strings.Contains(v, "{{") {
				t.Error(s.Name)
			}
		}
	}
	s, _ := FindService("mysql")
	cfg := s.Settings(nil)
	secret := cfg.Parts[0]["MYSQL_PASSWORD"]
	if len(secret) != 48 || !strings.Contains(cfg.App["MYSQL_URL"], secret) {
		t.Error("parolalar uyuşmuyor")
	}
}
