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
				if rest := strings.NewReplacer("{{url}}", "", "{{host}}", "").Replace(value); strings.Contains(rest, "{{") {
					t.Errorf("%s doldurulmayan bir yer taşıyor: %q", key, value)
				}
			}
		})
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
	env := a.Environment("notes.example.org")
	if env["URL"] != "https://notes.example.org/" || env["HOST"] != "notes.example.org" || env["MODE"] != "prod" {
		t.Errorf("alan adı doldurulmadı: %v", env)
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(env["KEY"]) || env["KEY"] == a.Environment("x")["KEY"] {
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
