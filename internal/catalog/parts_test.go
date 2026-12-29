package catalog

import (
	"strings"
	"testing"
)

var wordpress = App{
	ID: "wordpress", Image: "wordpress:latest", User: 33, Memory: 512, Download: 200, Pin: Pin{Digest: testDigest},
	Env:     map[string]string{"HOST": "mysql", "URL": "mysql://app:{{DB_PASS}}@mysql/app"},
	Secrets: map[string]int{"DB_PASS": 24},
	Volumes: []Volume{{Name: "data", Path: "/var/www/html"}},
	Parts: []Part{{
		Name: "mysql", Title: "MariaDB", Image: "mariadb:11.8", Pin: Pin{Digest: testDigest}, Port: 3306, User: 999, Memory: 256, Download: 100,
		Env: map[string]string{"MARIADB_PASSWORD": "{{DB_PASS}}"}, Command: []string{"mariadbd", "--skip-log-bin"},
	}},
}

func TestPartGetsItsOwnDockerfile(t *testing.T) {
	files := wordpress.Files()
	want := "FROM mariadb@" + testDigest + "\nUSER 999\nCMD [\"mariadbd\",\"--skip-log-bin\"]\n"
	if got := files["wordpress/part-mysql.Dockerfile"]; got != want {
		t.Errorf("%q", got)
	}
	if got := files["wordpress/Dockerfile"]; got != "FROM wordpress@"+testDigest+"\nUSER 33\n" {
		t.Errorf("uygulamanın dosyası değişti: %q", got)
	}
}

// Uygulama ile veritabanı aynı parolayı almazsa hiçbir zaman bağlanamaz.
func TestPartSharesTheGeneratedPassword(t *testing.T) {
	s := wordpress.Settings("blog.example.org", nil)
	password := s.App["DB_PASS"]
	if len(password) != 48 || s.App["URL"] != "mysql://app:"+password+"@mysql/app" || s.Parts[0]["MARIADB_PASSWORD"] != password {
		t.Errorf("%v", s)
	}
	s = wordpress.Settings("blog.example.org", map[string]string{"DB_PASS": "mine", "EXTRA": "1"})
	if s.App["DB_PASS"] != "mine" || s.Parts[0]["MARIADB_PASSWORD"] != "mine" || s.App["URL"] != "mysql://app:mine@mysql/app" || s.App["EXTRA"] != "1" {
		t.Errorf("kullanıcının parolası parçaya gitmedi: %v", s)
	}
}

func TestTotalsCountTheParts(t *testing.T) {
	if wordpress.TotalMemory() != 768 || wordpress.TotalDownload() != 300 || wordpress.UnpackedMB() != 1200 {
		t.Error("parçalar toplama girmedi")
	}
	if !wordpress.StopFirst() || (App{}).StopFirst() {
		t.Error("diski olan uygulama önce durmalı, olmayan durmamalı")
	}
}

// Adres, parolayla aynı değişkende ya da bir parçada durursa alan adı
// değişince yenilenemez (AddressEnv).
func TestAddressStandsAlone(t *testing.T) {
	for _, a := range All() {
		for key, value := range a.Env {
			rest := strings.NewReplacer("{{url}}", "", "{{host}}", "").Replace(value)
			if rest != value && strings.Contains(rest, "{{") {
				t.Errorf("%s: %s hem adres hem parola taşıyor", a.ID, key)
			}
		}
		for _, p := range a.Parts {
			for key, value := range p.Env {
				if strings.Contains(value, "{{url}}") || strings.Contains(value, "{{host}}") {
					t.Errorf("%s/%s: %s adres taşıyor", a.ID, p.Name, key)
				}
			}
		}
	}
}

func TestAddressEnvOnlyHoldsTheAddress(t *testing.T) {
	a := App{Env: map[string]string{"URL": "{{url}}/app", "HOST": "{{host}}", "KEY": "{{KEY}}", "MODE": "prod"}}
	got := a.AddressEnv("n.example.com")
	if len(got) != 2 || got["URL"] != "https://n.example.com/app" || got["HOST"] != "n.example.com" {
		t.Errorf("%v", got)
	}
}
