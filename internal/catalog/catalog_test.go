package catalog

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

var categories = []string{
	"ai", "analytics", "automation", "business", "cms", "communication", "databases", "development",
	"files", "finance", "games", "home", "media", "monitoring", "productivity", "security", "tools",
}

// Eksik alanlı bir tarif kullanıcıya boş kart ya da kurulmayan uygulama olur.
func TestRecipesAreComplete(t *testing.T) {
	apps, err := parse()
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) == 0 {
		t.Fatal("tarif yok")
	}
	id := regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)
	digest := regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	startPath := regexp.MustCompile(`^/[a-z_][a-z0-9_./-]*$`)
	commit := regexp.MustCompile(`^[0-9a-f]{40}$`)
	volume := regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	for _, a := range apps {
		t.Run(a.ID, func(t *testing.T) {
			for what, ok := range map[string]bool{
				"kimlik":    id.MatchString(a.ID),
				"ad":        a.Name != "",
				"açıklama":  a.About.EN != "" && a.About.TR != "" && len(a.About.EN) <= 90 && len([]rune(a.About.TR)) <= 90,
				"kategori":  slices.Contains(categories, a.Category),
				"site":      strings.HasPrefix(a.Site, "https://"),
				"özet":      digest.MatchString(a.Pin.Digest),
				"mimari":    len(a.Pin.Arch) > 0,
				"commit":    commit.MatchString(a.Commit),
				"port":      a.Port > 0 && a.Port < 65536,
				"sağlık":    strings.HasPrefix(a.Health, "/"),
				"sayfa":     a.Open == "" || startPath.MatchString(a.Open),
				"kullanıcı": a.User > 0,
				"bellek":    a.Memory >= 64 && a.Memory <= 8192,
				"indirme":   a.Download > 0,
				"giriş":     validLogin(a),
			} {
				if !ok {
					t.Errorf("%s eksik ya da geçersiz", what)
				}
			}
			for _, v := range a.Volumes {
				if !volume.MatchString(v.Name) || !strings.HasPrefix(v.Path, "/") {
					t.Errorf("disk geçersiz: %+v", v)
				}
			}
			for _, need := range a.Needs {
				if need != Postgres && need != Redis {
					t.Errorf("bilinmeyen servis %q", need)
				}
			}
			for key, value := range a.Env {
				if !fillable(a, value) {
					t.Errorf("%s doldurulmayan bir yer taşıyor: %q", key, value)
				}
			}
			if a.StartSeconds != 0 && (a.StartSeconds < 30 || a.StartSeconds > 900) {
				t.Errorf("açılış süresi geçersiz: %d", a.StartSeconds)
			}
			checkParts(t, a)
		})
	}
}

var place = regexp.MustCompile(`\{\{(\w+)\}\}`)

// fillable: doldurulmayan bir yer, uygulamaya "{{AD}}" diye gider.
func fillable(a App, value string) bool {
	for _, m := range place.FindAllStringSubmatch(value, -1) {
		if _, isSecret := a.Secrets[m[1]]; !isSecret && m[1] != "url" && m[1] != "host" {
			return false
		}
	}
	return !strings.Contains(place.ReplaceAllString(value, ""), "{{")
}

// Sunucu geçersiz parçayı kurulumda reddeder; burada yakalanmalı.
func checkParts(t *testing.T, a App) {
	t.Helper()
	name := regexp.MustCompile(`^[a-z][a-z0-9-]{0,15}$`)
	names, volumes := map[string]bool{"db": true, "redis": true}, map[string]bool{}
	for _, v := range a.Volumes {
		volumes[v.Name] = true
	}
	for _, p := range a.Parts {
		if !name.MatchString(p.Name) || names[p.Name] || p.Title == "" || p.Port == 0 || p.User <= 0 ||
			p.Memory < 64 || p.Download == 0 || len(p.Pin.Arch) == 0 || !strings.HasPrefix(p.Pin.Digest, "sha256:") {
			t.Errorf("parça geçersiz: %+v", p)
		}
		names[p.Name] = true
		for _, v := range p.Volumes {
			full := p.Name + "-" + v.Name
			if volumes[full] || !strings.HasPrefix(v.Path, "/") {
				t.Errorf("parçanın diski geçersiz: %s", full)
			}
			volumes[full] = true
		}
		for key, value := range p.Env {
			if !fillable(a, value) {
				t.Errorf("%s/%s doldurulmayan bir yer taşıyor: %q", p.Name, key, value)
			}
		}
	}
	if len(a.Parts) > 8 {
		t.Errorf("%d parça", len(a.Parts))
	}
}

// validLogin: kullanıcı nasıl gireceğini, parolanın herkesçe bilindiğini ya da
// uygulamanın korunmasız olduğunu kurulumda öğrenmeli.
func validLogin(a App) bool {
	l := a.Login
	switch l.Kind {
	case LoginSignup, LoginNone, LoginPublic:
		return l == Login{Kind: l.Kind}
	case LoginLogs:
		return l == Login{Kind: l.Kind, User: l.User}
	case LoginSecret:
		return a.Secrets[l.Secret] >= 16 && l.Password == ""
	case LoginDefault:
		return l.Password != "" && l.Secret == ""
	}
	return false
}

func TestEnvironmentFillsTheDomainAndSecrets(t *testing.T) {
	a := App{Env: map[string]string{"URL": "{{url}}/", "HOST": "{{host}}", "MODE": "prod"}, Secrets: map[string]int{"KEY": 16, "ADMIN": 16}, Login: Login{Kind: LoginSecret, Secret: "ADMIN"}}
	env := a.Settings("notes.example.org", nil).App
	if env["URL"] != "https://notes.example.org/" || env["HOST"] != "notes.example.org" || env["MODE"] != "prod" {
		t.Errorf("alan adı doldurulmadı: %v", env)
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(env["KEY"]) || env["KEY"] == a.Settings("x", nil).App["KEY"] {
		t.Errorf("parola üretilmedi ya da yinelendi: %q", env["KEY"])
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}-Kd1$`).MatchString(env["ADMIN"]) {
		t.Errorf("giriş parolası: %q", env["ADMIN"])
	}
}

func TestFindAndFromSource(t *testing.T) {
	first := All()[0]
	if got, ok := Find(first.ID); !ok || got.Name != first.Name {
		t.Errorf("Find: %v %v", got, ok)
	}
	if _, ok := Find("no-such-app"); ok {
		t.Error("olmayan tarif bulundu")
	}
	if got, ok := FromSource(GitHost, "ErkanRzgc", GitRepo, GitBranch, first.DockerfilePath()); !ok || got.ID != first.ID {
		t.Errorf("kaynak tanınmadı: %v %v", got.ID, ok)
	}
	for _, src := range [][5]string{
		{GitHost, "someone", GitRepo, GitBranch, first.DockerfilePath()},
		{GitHost, GitOwner, GitRepo, "main", first.DockerfilePath()},
		{GitHost, GitOwner, GitRepo, GitBranch, "Dockerfile"},
		{"gitlab.com", GitOwner, GitRepo, GitBranch, first.DockerfilePath()},
	} {
		if got, ok := FromSource(src[0], src[1], src[2], src[3], src[4]); ok {
			t.Errorf("%v tarif sayıldı: %s", src, got.ID)
		}
	}
}

func TestLinuxArchitectures(t *testing.T) {
	for host, arch := range map[string]string{"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64", "": "", "ppc64": "ppc64"} {
		for _, image := range []string{"amd64", "arm64"} {
			app := App{Pin: Pin{Arch: []string{image}}}
			if app.Supports(host) != (image == arch) {
				t.Errorf("%q: %s", host, image)
			}
		}
	}
}

// Dosya adları kimlik sırasında değildir ("a-b.json" < "a.json"); arama ikili.
func TestEveryRecipeCanBeFound(t *testing.T) {
	for _, app := range All() {
		if found, ok := Find(app.ID); !ok || found.ID != app.ID {
			t.Errorf("%s aranınca bulunmuyor", app.ID)
		}
	}
}

// Girişi olmayan, herkesin kaydolabildiği ya da parolası bilinen uygulama
// Kadran'ın parolası arkasında kurulur.
func TestOpenAppsAreProtected(t *testing.T) {
	for kind, want := range map[string]bool{
		LoginNone: true, LoginSignup: true, LoginDefault: true,
		LoginSecret: false, LoginLogs: false, LoginPublic: false,
	} {
		if got := (App{Login: Login{Kind: kind}}).Protected(); got != want {
			t.Errorf("%s: %v", kind, got)
		}
	}
}
