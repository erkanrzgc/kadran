package bootstrap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLeftovers(t *testing.T) {
	root := KeyOptions{Host: "root@srv.example"}
	log := sahteSSH(t, map[string]string{fakeRootEnv: "blog 2 1 4096 3"})
	got, err := ListLeftovers(t.Context(), KeyOptions{Host: "ops@srv.example", Sudo: true})
	if err != nil || !slices.Equal(got, []Leftover{{App: "blog", Images: 2, Networks: 1, Bytes: 4096, Archives: 3}}) {
		t.Fatalf("%v, %v", got, err)
	}
	if calls := cagrilar(t, log); !slices.Equal(calls, []string{"leftovers sudo list"}) {
		t.Errorf("çağrılar %v", calls)
	}
	for app, call := range map[string]string{"": "leftovers remove -all", "blog": "leftovers remove blog"} {
		log := sahteSSH(t, map[string]string{fakeRootEnv: "blog"})
		if got, err := RemoveLeftovers(t.Context(), root, app); err != nil || !slices.Equal(got, []string{"blog"}) {
			t.Fatalf("%q: %v, %v", app, got, err)
		}
		if calls := cagrilar(t, log); !slices.Equal(calls, []string{call}) {
			t.Errorf("çağrılar %v", calls)
		}
	}
	// Yarıda kalan silme, bitenleri ve nedenini birlikte bildirir.
	sahteSSH(t, map[string]string{fakeRootEnv: "blog", fakeRootRCEnv: "1"})
	if got, err := RemoveLeftovers(t.Context(), root, ""); len(got) != 1 || err == nil || !strings.Contains(err.Error(), "sunucu dedi ki") {
		t.Errorf("yarım: %v, %v", got, err)
	}
	for _, answer := range []string{"blog 1 1 1", "blog 1 1 -4 0", "../x 1 1 1 1", "blog a 1 1 1"} {
		sahteSSH(t, map[string]string{fakeRootEnv: answer})
		if got, err := ListLeftovers(t.Context(), root); err == nil {
			t.Errorf("%q kabul edildi: %v", answer, got)
		}
	}
	log = sahteSSH(t, nil)
	for _, app := range []string{"-all", "../blog", "a b", "Blog"} {
		if _, err := RemoveLeftovers(t.Context(), root, app); err == nil {
			t.Errorf("%q kabul edildi", app)
		}
	}
	if calls := cagrilar(t, log); len(calls) != 0 {
		t.Errorf("geçersiz ad sunucuya gitti: %v", calls)
	}
}

func TestUninstall(t *testing.T) {
	root := KeyOptions{Host: "root@srv.example"}
	for deleteData, call := range map[bool]string{false: "uninstall keep", true: "uninstall delete"} {
		log := sahteSSH(t, map[string]string{fakeRootEnv: "reopened tcp 5432\nremoved"})
		if ports, err := Uninstall(t.Context(), root, deleteData); err != nil || !slices.Equal(ports, []string{"tcp 5432"}) {
			t.Fatalf("portlar %v, %v", ports, err)
		}
		if calls := cagrilar(t, log); !slices.Equal(calls, []string{call}) {
			t.Errorf("çağrılar %v", calls)
		}
	}
	for rc, want := range map[string]string{"": "did not confirm", "1": "sunucu dedi ki", "3": "sunucu dedi ki", "255": "could not connect"} {
		sahteSSH(t, map[string]string{fakeRootEnv: "", fakeRootRCEnv: rc})
		if _, err := Uninstall(t.Context(), root, true); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("çıkış %q: %v", rc, err)
		}
	}
}

// Süre dolar ya da kullanıcı keserse sunucudaki betik sürer: açılan portlar yine söylenmeli.
func TestUninstallKeepsPortsWhenCancelled(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "yazildi")
	sahteSSH(t, map[string]string{fakeRootEnv: "reopened tcp 5432", fakeRootHangEnv: marker})
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		defer cancel()
		for range 600 {
			if _, err := os.Stat(marker); err == nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	ports, err := Uninstall(ctx, KeyOptions{Host: "root@srv.example"}, true)
	if !errors.Is(err, context.Canceled) || !slices.Equal(ports, []string{"tcp 5432"}) {
		t.Errorf("portlar %q, %v", ports, err)
	}
}

// Sunucunun yazdığı ekrana olduğu gibi gitmez: kaçış dizisi sahte satır çizebilir.
func TestRemovalIgnoresUnexpectedOutput(t *testing.T) {
	root := KeyOptions{Host: "root@srv.example"}
	sahteSSH(t, map[string]string{fakeRootEnv: "reopened \x1b[2Jtcp 1\nreopened tcp 0\nreopened tcp 65536\nreopened icmp 5\nreopened tcp 80 x\nreopened udp 53\nremoved"})
	if ports, err := Uninstall(t.Context(), root, true); err != nil || !slices.Equal(ports, []string{"udp 53"}) {
		t.Errorf("portlar %q, %v", ports, err)
	}
	if got := printable("satır\n\x1b[2J\rsahte\u009b"); got != "satır\n[2Jsahte" {
		t.Errorf("hata metni %q", got)
	}
	sahteSSH(t, map[string]string{fakeRootEnv: "\x1b[2Jshop blog"})
	if apps, err := RemoveLeftovers(t.Context(), root, ""); err != nil || !slices.Equal(apps, []string{"blog"}) {
		t.Errorf("uygulamalar %q, %v", apps, err)
	}
}

// Kurulum yeni bir yola yazar ya da yeni bir kullanıcı açarsa kaldırma da onu
// bilmeli; yoksa "tertemiz kaldırıldı" yanlış olur.
func TestUninstallCoversTheInstaller(t *testing.T) {
	var names []string
	for _, m := range regexp.MustCompile(`names="([^"]+)"`).FindAllStringSubmatch(remoteUninstall, -1) {
		names = append(names, strings.Fields(m[1])...)
	}
	covered := func(path string) bool {
		if strings.Contains(remoteUninstall, path) {
			return true
		}
		if unit, ok := strings.CutPrefix(path, "/etc/systemd/system/"); ok {
			return slices.Contains(names, strings.TrimSuffix(unit, ".d"))
		}
		// Betik bunları desenle siler (/run/kadran-*).
		if strings.HasPrefix(path, "/run/kadran-") {
			return true
		}
		for _, dir := range []string{"/etc/kadran/", "/var/lib/kadran/", "/var/lib/kadran-exec/", "/run/kadran/"} {
			if strings.HasPrefix(path, dir) && strings.Contains(remoteUninstall, strings.TrimSuffix(dir, "/")) {
				return true
			}
		}
		return false
	}
	paths := 0
	check := func(source, path string) {
		paths++
		path = strings.TrimRight(strings.ReplaceAll(path, "/etc/systemd/system/var", "$units\"/var"), "/.")
		if !covered(path) {
			t.Errorf("%s: %s kaldırılmıyor", source, path)
		}
	}
	var script strings.Builder
	body, err := installScript.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(body)) {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			script.WriteString(line)
		}
	}
	for _, path := range regexp.MustCompile(`/(?:etc|usr/local|var/lib|run)/[\w./-]*kadran[\w./-]*`).FindAllString(script.String(), -1) {
		check("install.sh", path)
	}
	var users []string
	for _, m := range regexp.MustCompile(`users="([^"]+)"`).FindAllStringSubmatch(remoteUninstall, -1) {
		users = append(users, strings.Fields(m[1])...)
	}
	added := regexp.MustCompile(`(?m)^\s*useradd .*$`).FindAllString(strings.ReplaceAll(script.String(), "\\\n", " "), -1)
	if len(added) < 5 {
		t.Fatalf("yalnız %d kullanıcı okundu", len(added))
	}
	for _, m := range added {
		f := strings.Fields(m)
		if user := f[len(f)-1]; !slices.Contains(users, user) {
			t.Errorf("%s kullanıcısı kaldırılmıyor", user)
		}
	}
	units, err := filepath.Glob(filepath.Join("..", "..", "deploy", "systemd", "*"))
	if err != nil || len(units) == 0 {
		t.Fatalf("birimler okunamadı: %v", err)
	}
	for _, unit := range units {
		if name := filepath.Base(unit); strings.HasPrefix(name, "kadran") && filepath.Ext(name) != ".conf" {
			check("deploy/systemd", "/etc/systemd/system/"+name)
		}
		body, err := os.ReadFile(unit) //nolint:gosec // depodaki birim dosyaları
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`(?m)^(State|Runtime)Directory=(.+)$`).FindAllStringSubmatch(string(body), -1) {
			root := map[string]string{"State": "/var/lib/", "Runtime": "/run/"}[m[1]]
			for _, name := range strings.Fields(m[2]) {
				check(filepath.Base(unit), root+name)
			}
		}
	}
	if paths < 40 {
		t.Fatalf("yalnız %d yol okundu: denetim bir şey ölçmüyor", paths)
	}
}
