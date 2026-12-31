//go:build linux

package bootstrap

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Kaldırma betikleri gerçek bash'te, geçici bir kök altında koşar. Docker,
// systemctl ve kullanıcı komutları sahtedir; durumlarını $D altındaki satırlarda tutarlar.
type removalServer struct {
	t         *testing.T
	root, bin string
}

const fakeDocker = `#!/bin/bash
echo "docker $*" >> "$D/log"
case " $BOZUK " in *" $1 "*|*" $1-$2 "*) exit 1;; esac
app() { sed -n 's/.*label=kadran.app_id=//p' <<<"$*" | cut -d' ' -f1; }
drop() { grep -vxF -- "$2" "$D/$1" > "$D/tmp"; mv "$D/tmp" "$D/$1"; }
case "$1 $2" in
"version "*) ;;
"ps -a") sed 's/^c-//' "$D/containers";;
"ps -aq") cat "$D/containers";;
"image ls") case "$4" in
    *Tag*) if [ -n "$5" ]; then [ -z "$TEK_BOZUK" ] || exit 1; grep "^$5:" "$D/images"; else cat "$D/images"; fi;;
    *) cut -d: -f1 "$D/images";; esac;;
"image rm") drop images "$3";;
"network ls") [ -z "$AG_BOZUK" ] || [ "$3" != -q ] || exit 1; a=$(app "$*"); if [ -n "$a" ]; then grep -xF "$a" "$D/networks"; else cat "$D/networks"; fi;;
"network rm") drop networks "$3";;
"stop -t") ;;
"rm -f") [ -z "$COKTU" ] || { mv "$D/bin/docker-kapali" "$D/bin/docker"; exit 1; }
    shift 2; [ "$1" != -v ] || shift; for c; do drop containers "$c"; done;;
*) echo "beklenmeyen docker $*" >&2; exit 9;;
esac
exit 0
`

func newRemovalServer(t *testing.T, state map[string]string) *removalServer {
	t.Helper()
	root := t.TempDir()
	s := &removalServer{t: t, root: root, bin: filepath.Join(root, "bin")}
	log := "#!/bin/bash\necho \"${0##*/} $*\" >> \"$D/log\"\n"
	files := map[string]string{
		"bin/docker":        fakeDocker,
		"bin/systemctl":     log,
		"bin/sshd":          log + "exit ${SSHD_RC:-0}\n",
		"bin/pkill":         log,
		"bin/docker-kapali": "#!/bin/bash\nexit 1\n",
		"bin/nft":           log + "case $1 in list) [ -e \"$D/table\" ];; delete) [ -z \"$NFT_BOZUK\" ] && rm \"$D/table\";; esac\n",
		"bin/umount":        log + "rm -f \"$D/mounted\"\n",
		"bin/mountpoint":    "#!/bin/bash\n[ -e \"$D/mounted\" ]\n",
		"bin/sleep":         "#!/bin/bash\n",
		"bin/id":            "#!/bin/bash\ngrep -qxF -- \"$2\" \"$D/users\"\n",
		"bin/userdel":       log + "grep -vxF -- \"$1\" \"$D/users\" > \"$D/tmp\"; mv \"$D/tmp\" \"$D/users\"\n",
		"bin/groupdel":      log,
		"bin/getent":        "#!/bin/bash\n[ \"$1\" = passwd ] && echo \"root:x:0:0::$D/home:/bin/sh\"\ngrep -qxF -- \"$2\" \"$D/users\"\n",
		"bin/setpriv":       "#!/bin/bash\n[ -z \"$ESKI\" ] || exit 2\ncat \"$D/apps\"\n",
	}
	for _, name := range []string{"containers", "images", "networks", "users", "apps", "log"} {
		files[name] = state[name]
	}
	for path, body := range files {
		s.write(path, body)
	}
	return s
}

func (s *removalServer) write(path, body string) {
	s.t.Helper()
	full := filepath.Join(s.root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o700); err != nil { //nolint:gosec // sahte komutlar çalıştırılabilir olmalı
		s.t.Fatal(err)
	}
}

func (s *removalServer) read(path string) string {
	b, _ := os.ReadFile(filepath.Join(s.root, path)) //nolint:gosec // testin kendi dizini
	return strings.TrimSpace(string(b))
}

func (s *removalServer) exists(path string) bool {
	_, err := os.Lstat(filepath.Join(s.root, path))
	return err == nil
}

var systemPath = regexp.MustCompile(`/(etc|run|var|usr/local)/`)

func (s *removalServer) run(script string, env []string, args ...string) (string, string, int) {
	s.t.Helper()
	script = systemPath.ReplaceAllString(script, s.root+"/$1/")
	cmd := exec.Command("bash", append([]string{"-c", script, "_"}, args...)...) //nolint:gosec // paketin sabit betiği
	cmd.Env = append([]string{"PATH=" + s.bin + ":" + os.Getenv("PATH"), "D=" + s.root, "HOME=" + s.root + "/home"}, env...)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	_ = cmd.Run()
	return strings.TrimSpace(stdout.String()), stderr.String(), cmd.ProcessState.ExitCode()
}

const oldArchive = "var/lib/kadran-volume-backup/kadran-hacim-old-20261230T010203Z.tar.zst.age"

func leftoversServer(t *testing.T) *removalServer {
	s := newRemovalServer(t, map[string]string{
		"users":      "kadran\n",
		"apps":       "blog\nold-pr-1\n",
		"containers": "c-blog\nc-orphan\n",
		"images":     "kadran/blog:aa\nkadran/old:bb\nkadran/old:part-web-cc\nkadran/old:<none>\nkadran/old-two:dd\nkadran/orphan:ee\npostgres:17\n",
		"networks":   "blog\nold\norphan\n",
	})
	for _, app := range []string{"blog", "old", "old-pr-1", "orphan"} {
		s.write("var/lib/kadran/volumes/"+app+"/data/file", "veri")
	}
	s.write(oldArchive, "arşiv")
	s.write(strings.Replace(oldArchive, "old", "old-pr-1", 1), "arşiv")
	return s
}

func TestRemoteLeftoversRealBash(t *testing.T) {
	list := func(s *removalServer) []string {
		out, stderr, code := s.run(remoteLeftovers, nil, "list")
		if code != 0 {
			t.Fatalf("liste: çıkış %d: %s", code, stderr)
		}
		var apps []string
		for line := range strings.Lines(out) {
			l, err := parseLeftover(line)
			if err != nil {
				t.Fatal(err)
			}
			if l.App == "old" && (l.Images != 2 || l.Networks != 1 || l.Bytes == 0 || l.Archives != 1) {
				t.Errorf("old: %+v", l)
			}
			apps = append(apps, l.App)
		}
		return apps
	}

	// Kayıtlı ya da konteyneri duran uygulama artık değildir.
	s := leftoversServer(t)
	if got := list(s); !slices.Equal(got, []string{"old", "old-two"}) {
		t.Fatalf("artıklar %v", got)
	}
	out, stderr, code := s.run(remoteLeftovers, nil, "remove", "old")
	if out != "old" || code != 0 {
		t.Fatalf("silme: %q, çıkış %d: %s", out, code, stderr)
	}
	if s.exists("var/lib/kadran/volumes/old") || s.exists(oldArchive) || strings.Contains(s.read("images"), "kadran/old:bb") || strings.Contains(s.read("networks"), "old") {
		t.Errorf("old'dan kalan var: %s / %s", s.read("images"), s.read("networks"))
	}
	for _, app := range []string{"blog", "old-pr-1", "orphan"} {
		if !s.exists("var/lib/kadran/volumes/" + app + "/data/file") {
			t.Errorf("%s'in verisi de silindi", app)
		}
	}
	if !s.exists(strings.Replace(oldArchive, "old", "old-pr-1", 1)) || !strings.Contains(s.read("images"), "kadran/old-two:dd") {
		t.Error("adı old ile başlayan başka uygulamaya dokunuldu")
	}
	if got := list(s); !slices.Equal(got, []string{"old-two"}) {
		t.Errorf("kalan artıklar %v", got)
	}
	if out, _, code := s.run(remoteLeftovers, nil, "remove", "-all"); out != "old-two" || code != 0 || len(list(s)) != 0 {
		t.Errorf("hepsi: %q, çıkış %d", out, code)
	}
	if got := s.read("images"); got != "kadran/blog:aa\nkadran/old:<none>\nkadran/orphan:ee\npostgres:17" {
		t.Errorf("kalan imajlar %q", got)
	}
}

func TestRemoteLeftoversRefuses(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  []string
		args []string
		code int
		says string
	}{
		{"kayıtlı uygulama", nil, []string{"remove", "blog"}, 3, "app delete blog"},
		{"konteyneri duran uygulama", nil, []string{"remove", "orphan"}, 3, "still on this server"},
		{"artığı olmayan ad", nil, []string{"remove", "none"}, 3, "nothing is left"},
		{"eski kadrand", []string{"ESKI=1"}, []string{"remove", "-all"}, 3, "nothing was removed"},
		{"konteynerler okunamıyor", []string{"BOZUK=ps"}, []string{"remove", "-all"}, 3, "nothing was removed"},
	} {
		s := leftoversServer(t)
		out, stderr, code := s.run(remoteLeftovers, tc.env, tc.args...)
		if out != "" || code != tc.code || !strings.Contains(stderr, tc.says) {
			t.Errorf("%s: %q, çıkış %d: %s", tc.name, out, code, stderr)
		}
		for _, app := range []string{"blog", "old", "orphan"} {
			if !s.exists("var/lib/kadran/volumes/" + app + "/data/file") {
				t.Errorf("%s: %s'in verisi silindi", tc.name, app)
			}
		}
	}
	// İmajı silinemeyen uygulama bitmiş sayılmaz.
	s := leftoversServer(t)
	if out, _, code := s.run(remoteLeftovers, []string{"BOZUK=image-rm"}, "remove", "old"); out != "" || code != 1 {
		t.Errorf("silinemeyen imaj: %q, çıkış %d", out, code)
	}
	// Listelenemeyen imaj ya da ağ "yok" demek değildir.
	for _, env := range []string{"TEK_BOZUK=1", "AG_BOZUK=1"} {
		s := leftoversServer(t)
		if out, _, code := s.run(remoteLeftovers, []string{env}, "remove", "old"); out != "" || code != 1 {
			t.Errorf("%s: %q, çıkış %d", env, out, code)
		}
	}
	s = leftoversServer(t)
	if out, stderr, code := s.run(remoteLeftovers, []string{"BOZUK=image-ls"}, "remove", "-all"); out != "" || code != 3 || !strings.Contains(stderr, "nothing was removed") {
		t.Errorf("adaylar okunamıyor: %q, çıkış %d: %s", out, code, stderr)
	}
}

// Veri, denetimin hemen ardından gider: yavaş Docker işleri sürerken aynı adla
// kurulan uygulamanın verisine dokunulmaz.
func TestRemoteLeftoversKeepsRecreatedData(t *testing.T) {
	s := leftoversServer(t)
	const data = "var/lib/kadran/volumes/old/data/new"
	s.write("bin/docker-asil", fakeDocker)
	s.write("bin/docker", "#!/bin/bash\n[ \"$1 $2\" != \"image rm\" ] || { mkdir -p \"$D/var/lib/kadran/volumes/old/data\"; echo yeni > \"$D/"+data+"\"; }\nexec \"$D/bin/docker-asil\" \"$@\"\n")
	if out, stderr, code := s.run(remoteLeftovers, nil, "remove", "old"); out != "old" || code != 0 {
		t.Fatalf("silme: %q, çıkış %d: %s", out, code, stderr)
	}
	if s.read(data) != "yeni" {
		t.Error("yeniden kurulan uygulamanın verisi silindi")
	}
}

func installedServer(t *testing.T) *removalServer {
	s := newRemovalServer(t, map[string]string{
		"users":      "root\nkadran\nkadran-client\nkadran-proxy\nkadran-caddy\nkadran-git\nerkan\n",
		"containers": "c-blog\n",
		"images":     "kadran/blog:aa\npostgres:17\n",
		"networks":   "blog\n",
		"mounted":    "",
	})
	for _, path := range []string{
		"mounted", "etc/systemd/system/kadrand.service", "etc/systemd/system/kadran-exec.service.d/override.conf",
		"etc/systemd/system/kadran-guard.timer", "etc/systemd/system/kadran-git-admin.socket",
		"etc/systemd/system/var-lib-kadran-volumes.mount", "etc/systemd/system/nginx.service",
		"etc/tmpfiles.d/kadran.conf", "etc/tmpfiles.d/other.conf", "etc/kadran/vault.pub", "usr/local/lib/kadran/kadrand",
		"etc/ssh/sshd_config.d/60-kadran.conf", "etc/ssh/sshd_config.d/50-cloud-init.conf", "run/kadran/api.sock",
		"var/lib/kadran/kadran.db", "var/lib/kadran/volumes/blog/data/file", "var/lib/kadran-exec/vault.key",
		"var/lib/kadran-client/.ssh/authorized_keys", "var/lib/kadran-caddy/cert", "var/lib/docker/other",
		"var/lib/private/kadran-notify/cursor", "home/.kadran-upload/x", "home/mine",
	} {
		s.write(path, "x")
	}
	s.write("etc/docker/daemon.json", "{\n  \"default-address-pools\": [\n    {\"base\": \"172.16.0.0/12\", \"size\": 24}\n  ]\n}\n")
	return s
}

// Kullanıcının kendi dosyaları her durumda kalır.
var foreign = []string{
	"etc/systemd/system/nginx.service", "etc/tmpfiles.d/other.conf", "etc/ssh/sshd_config.d/50-cloud-init.conf", "var/lib/docker/other", "home/mine",
}

func (s *removalServer) leftKadran() []string {
	var left []string
	_ = filepath.WalkDir(s.root, func(path string, d os.DirEntry, _ error) error {
		if rel, _ := filepath.Rel(s.root, path); strings.Contains(rel, "kadran") && !d.IsDir() {
			left = append(left, rel)
		}
		return nil
	})
	return left
}

func TestRemoteUninstallRealBash(t *testing.T) {
	kept := []string{"var/lib/kadran/kadran.db", "var/lib/kadran/volumes/blog/data/file", "var/lib/kadran-exec/vault.key"}
	for _, tc := range []struct {
		data   string
		left   []string
		users  string
		images string
	}{
		{"delete", nil, "root\nerkan", "postgres:17"},
		// Yeniden kurulan Kadran konteynerleri bu imajlardan kurar.
		{"keep", kept, "root\nkadran\nerkan", "kadran/blog:aa\npostgres:17"},
	} {
		s := installedServer(t)
		s.write("etc/kadran/ports.conf", "tcp 5432\nudp 53\nbozuk satır\n")
		out, stderr, code := s.run(remoteUninstall, nil, tc.data)
		if out != "reopened tcp 5432\nreopened udp 53\nremoved" || code != 0 {
			t.Fatalf("%s: %q, çıkış %d: %s", tc.data, out, code, stderr)
		}
		left := s.leftKadran()
		slices.Sort(left)
		want := slices.Sorted(slices.Values(tc.left))
		if !slices.Equal(left, want) {
			t.Errorf("%s: kalan dosyalar %v", tc.data, left)
		}
		if s.read("users") != tc.users || s.read("containers")+s.read("networks") != "" || s.read("images") != tc.images {
			t.Errorf("%s: kullanıcılar %q, konteynerler %q, imajlar %q", tc.data, s.read("users"), s.read("containers"), s.read("images"))
		}
		for _, path := range foreign {
			if !s.exists(path) {
				t.Errorf("%s: kullanıcının dosyası silindi: %s", tc.data, path)
			}
		}
		if s.exists("etc/docker/daemon.json") {
			t.Errorf("%s: Kadran'ın Docker ayarı kaldı", tc.data)
		}
		log := s.read("log")
		// İmajın kendi açtığı adsız diskler yalnız veriyle birlikte gider.
		remove := map[string]string{"delete": "docker rm -f -v c-blog", "keep": "docker rm -f c-blog"}[tc.data]
		stop, rm := strings.Index(log, "docker stop -t 30 c-blog"), strings.Index(log, remove)
		if rm < 0 {
			t.Errorf("%s: %q çalışmadı:\n%s", tc.data, remove, log)
		}
		if timer := strings.Index(log, "disable --now kadran-guard.timer"); timer < 0 || timer > stop || stop > rm {
			t.Errorf("%s: sıra yanlış:\n%s", tc.data, log)
		}
		if !strings.Contains(log, "systemctl reload ssh") || strings.Contains(log, "nginx") {
			t.Errorf("%s: günlük\n%s", tc.data, log)
		}
		if _, stderr, code := s.run(remoteUninstall, nil, "delete"); tc.data == "delete" && (code != uninstallRefused || !strings.Contains(stderr, "not installed")) {
			t.Errorf("ikinci koşu: çıkış %d: %s", code, stderr)
		}
	}
}

func TestRemoteUninstallKeepsForeignUnits(t *testing.T) {
	s := installedServer(t)
	const own, dropIn = "etc/systemd/system/kadran-mine.service", "etc/systemd/system/kadran-mine.service.d/a.conf"
	s.write(own, "x")
	s.write(dropIn, "x")
	if out, stderr, code := s.run(remoteUninstall, nil, "delete"); out != "removed" || code != 0 {
		t.Fatalf("%q, çıkış %d: %s", out, code, stderr)
	}
	if !s.exists(own) || !s.exists(dropIn) || strings.Contains(s.read("log"), "kadran-mine") {
		t.Error("kullanıcının kendi birimine dokunuldu")
	}
}

// Docker yarıda yanıt vermezse konteynerin durumu bilinmez: veri yerinde kalır.
func TestRemoteUninstallStopsWithoutDocker(t *testing.T) {
	for name, env := range map[string]string{"Docker çöktü": "COKTU=1", "konteyner silinemedi": "BOZUK=rm"} {
		s := installedServer(t)
		out, stderr, code := s.run(remoteUninstall, []string{env}, "delete")
		if out != "" || code != 1 || !strings.Contains(stderr, "no data was deleted") {
			t.Errorf("%s: %q, çıkış %d: %s", name, out, code, stderr)
		}
		for _, path := range []string{"var/lib/kadran/volumes/blog/data/file", "var/lib/kadran/kadran.db", "etc/kadran/vault.pub"} {
			if !s.exists(path) {
				t.Errorf("%s: %s silindi", name, path)
			}
		}
	}
	// Komutu silinmiş Docker'ın konteynerleri hâlâ çalışıyor olabilir.
	s := installedServer(t)
	l, err := net.Listen("unix", filepath.Join(s.root, "run/docker.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	noDocker := strings.Replace(remoteUninstall, "command -v docker", "command -v docker-yok", 1)
	if out, stderr, code := s.run(noDocker, nil, "delete"); out != "" || code != uninstallRefused || !strings.Contains(stderr, "nothing was changed") {
		t.Errorf("docker komutu yok: %q, çıkış %d: %s", out, code, stderr)
	}
	// Kalacak imajların listesi okunamasa da kaldırma biter.
	if out, stderr, code := installedServer(t).run(remoteUninstall, []string{"BOZUK=image-ls"}, "keep"); out != "removed" || code != 0 {
		t.Errorf("imajlar okunamıyor, veri kalıyor: %q, çıkış %d: %s", out, code, stderr)
	}
	// Son denetimde okunamayan Docker "kalan yok" demek değildir.
	s = installedServer(t)
	if out, stderr, code := s.run(remoteUninstall, []string{"AG_BOZUK=1"}, "delete"); out != "" || code != 1 || !strings.Contains(stderr, "Docker did not answer") {
		t.Errorf("ağlar okunamıyor: %q, çıkış %d: %s", out, code, stderr)
	}
}

func TestRemoteUninstallFirewallTable(t *testing.T) {
	s := installedServer(t)
	s.write("table", "")
	if _, stderr, code := s.run(remoteUninstall, []string{"NFT_BOZUK=1"}, "delete"); code != 1 || !strings.Contains(stderr, "kadran_ports") {
		t.Errorf("silinemeyen tablo: çıkış %d: %s", code, stderr)
	}
	if out, stderr, code := s.run(remoteUninstall, nil, "delete"); out != "removed" || code != 0 || s.exists("table") {
		t.Errorf("ikinci koşu: %q, çıkış %d: %s", out, code, stderr)
	}
}

func TestRemoteUninstallFailures(t *testing.T) {
	s := installedServer(t)
	before := s.leftKadran()
	if out, stderr, code := s.run(remoteUninstall, []string{"BOZUK=version"}, "delete"); out != "" || code != uninstallRefused || !strings.Contains(stderr, "nothing was changed") {
		t.Errorf("Docker kapalı: %q, çıkış %d: %s", out, code, stderr)
	}
	if !slices.Equal(before, s.leftKadran()) || s.read("containers") == "" || strings.Contains(s.read("log"), "systemctl") {
		t.Error("Docker kapalıyken bir şey değişti")
	}

	// Kaldırılamayan her şey adıyla söylenir; açılan portlar ikinci koşuda da yazılır.
	const reopened = "reopened tcp 5432"
	s.write("etc/kadran/ports.conf", "tcp 5432\n")
	if out, stderr, code := s.run(remoteUninstall, []string{"BOZUK=image-rm"}, "delete"); out != reopened || code != 1 || !strings.Contains(stderr, "still on the server: kadran/blog:aa") {
		t.Errorf("silinemeyen imaj: %q, çıkış %d: %s", out, code, stderr)
	}

	if out, stderr, code := s.run(remoteUninstall, nil, "delete"); out != reopened+"\nremoved" || code != 0 || len(s.leftKadran()) != 0 {
		t.Errorf("ikinci koşu: %q, çıkış %d: %s", out, code, stderr)
	}

	// Ayrılamayan disk bağlıyken veri silinmez; sshd ayarı bozuksa sshd yeniden yüklenmez.
	s = installedServer(t)
	s.write("bin/umount", "#!/bin/bash\nexit 1\n")
	s.write("etc/docker/daemon.json", `{"log-driver": "local"}`)
	_, stderr, code := s.run(remoteUninstall, []string{"SSHD_RC=1"}, "delete")
	if code != 1 || !strings.Contains(stderr, "/var/lib/kadran/volumes") || !s.exists("var/lib/kadran/volumes/blog/data/file") {
		t.Errorf("bağlı disk: çıkış %d: %s", code, stderr)
	}
	if strings.Contains(s.read("log"), "reload ssh") || !s.exists("etc/docker/daemon.json") {
		t.Error("bozuk sshd ayarıyla yeniden yükleme ya da kullanıcının Docker ayarının silinmesi")
	}
}
