// Package catalog, hazır uygulamaların tariflerini taşır (K-192).
//
// Tarif veridir (apps/<id>.json) ve ikililere gömülür. İmajın Dockerfile'ı
// tariften üretilir (files.go) ve deponun `catalog` dalında durur; her tarif
// orada kendi klasörünü son değiştiren commit'e sabitlidir.
package catalog

import (
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// Tariflerden üretilen Dockerfile'ların kaynağı.
const (
	GitHost   = "github.com"
	GitOwner  = "erkanrzgc"
	GitRepo   = "kadran"
	GitBranch = "catalog"
)

// Tarifin isteyebileceği servisler.
const (
	Postgres = "postgres"
	Redis    = "redis"
)

//go:embed apps services
var files embed.FS

// Text, arayüzün iki dilindeki metindir.
type Text struct {
	EN string `json:"en"`
	TR string `json:"tr"`
}

// Volume, uygulamanın kalıcı diskidir.
type Volume struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// İlk girişin türleri.
const (
	LoginSignup  = "signup"  // hesabı ilk açan kişi kurar
	LoginSecret  = "secret"  // Kadran'ın ürettiği parola
	LoginDefault = "default" // uygulamanın herkesçe bilinen parolası
	LoginLogs    = "logs"    // uygulama parolayı günlüğüne yazar
	LoginNone    = "none"    // uygulamanın girişi yok; önüne Kadran parolası konur
	LoginPublic  = "public"  // herkese açık olması beklenen araç
)

// loginSuffix, giriş parolasına eklenir: bazı uygulamalar büyük harf ve işaret
// ister, onaltılık metinde ikisi de yoktur.
const loginSuffix = "-Kd1"

// Login, ilk girişin nasıl yapılacağıdır.
type Login struct {
	Kind string `json:"kind"`
	User string `json:"user,omitempty"`
	// Secret, Secrets'taki parolanın adı (LoginSecret).
	Secret string `json:"secret,omitempty"`
	// Password, uygulamanın bilinen parolası (LoginDefault).
	Password string `json:"password,omitempty"`
}

// Pin, imajın çözülmüş hâlidir; yalnız üretim ve sığma denetimi kullanır.
type Pin struct {
	Digest     string   `json:"digest"`
	Arch       []string `json:"arch"`
	Entrypoint []string `json:"entrypoint"`
	Cmd        []string `json:"cmd"`
	Version    string   `json:"version"`
}

// App, tek bir tariftir. ID dosya adından gelir.
type App struct {
	ID       string `json:"-"`
	Name     string `json:"name"`
	About    Text   `json:"about"`
	Category string `json:"category"`
	Site     string `json:"site"`
	Image    string `json:"image"`
	Pin      Pin    `json:"pin"`
	// Commit, `catalog` dalında <ID>/ klasörünü son değiştiren commit.
	Commit string `json:"commit"`

	Port   uint32 `json:"port"`
	Health string `json:"health"`
	// Open, kök adresi sayfa vermeyen uygulamanın açılacak yolu.
	Open string `json:"open,omitempty"`
	// User sayısaldır (yürütücü diskin sahibini imajın USER satırından okur) ve
	// hiçbir zaman root değildir.
	User int `json:"user"`
	// Memory ve Download megabayttır; Download imajın sıkıştırılmış boyutu.
	Memory   uint64 `json:"memory"`
	Download uint64 `json:"download"`

	Volumes []Volume `json:"volumes,omitempty"`
	// Env değerlerinde {{url}} ve {{host}} alan adıyla, {{AD}} Secrets'taki
	// parolayla doldurulur.
	Env map[string]string `json:"env,omitempty"`
	// Secrets, üretilecek parolaların adı ve bayt sayısı; onaltılık yazılır.
	Secrets map[string]int `json:"secrets,omitempty"`
	Needs   []string       `json:"needs,omitempty"`
	Login   Login          `json:"login"`
	// Parts, uygulamanın yanında çalışan servisler.
	Parts []Part `json:"parts,omitempty"`
	// StartSeconds, yavaş açılan uygulamaya tanınan süre; 0 varsayılan süredir.
	StartSeconds uint32 `json:"start_seconds,omitempty"`

	// Connect, servis adresinin parçalarını uygulamanın beklediği adlara yazar.
	Connect    map[string]string `json:"connect,omitempty"`
	Start      []string          `json:"start,omitempty"`
	Dockerfile []string          `json:"dockerfile,omitempty"`
	Entrypoint []string          `json:"entrypoint,omitempty"`
	Command    []string          `json:"cmd,omitempty"`
}

// StartPage, kurulan uygulamanın açılacağı adres.
func (a App) StartPage(domain string) string { return "https://" + domain + a.Open }

// DockerfilePath, tarifin `catalog` dalındaki Dockerfile'ıdır.
func (a App) DockerfilePath() string { return a.ID + "/Dockerfile" }

var load = sync.OnceValue(func() []App {
	apps, err := parse()
	if err != nil {
		panic(err) // Gömülü veri testlerde ayrıştırılıyor.
	}
	return apps
})

func parse() ([]App, error) {
	entries, err := files.ReadDir("apps")
	if err != nil {
		return nil, err
	}
	apps := make([]App, 0, len(entries))
	for _, entry := range entries {
		id, isRecipe := strings.CutSuffix(entry.Name(), ".json")
		if !isRecipe {
			continue
		}
		raw, err := files.ReadFile("apps/" + entry.Name())
		if err != nil {
			return nil, err
		}
		app := App{ID: id}
		if err := json.Unmarshal(raw, &app); err != nil {
			return nil, fmt.Errorf("catalog recipe %s: %w", id, err)
		}
		apps = append(apps, app)
	}
	slices.SortFunc(apps, func(a, b App) int { return strings.Compare(a.ID, b.ID) })
	return apps, nil
}

// All, tarifleri kimliğe göre sıralı döndürür.
func All() []App { return slices.Clone(load()) }

// Find, kimliği verilen tarifi bulur.
func Find(id string) (App, bool) {
	i, ok := slices.BinarySearchFunc(load(), id, func(a App, id string) int { return strings.Compare(a.ID, id) })
	if !ok {
		return App{}, false
	}
	return load()[i], true
}

// FromSource, bir uygulamanın kaynağından geldiği tarifi bulur.
func FromSource(host, owner, repo, branch, dockerfile string) (App, bool) {
	id, isRecipe := strings.CutSuffix(dockerfile, "/Dockerfile")
	if !isRecipe || host != GitHost || !strings.EqualFold(owner, GitOwner) ||
		!strings.EqualFold(repo, GitRepo) || branch != GitBranch {
		return App{}, false
	}
	return Find(id)
}

// unpackedRatio, imajın diskte indirme boyutunun kaç katı yer tuttuğu:
// sıkıştırılmış katmanlar ve açılmış hâlleri birlikte durur.
const unpackedRatio = 4

// UnpackedMB, kurulum için diskte aranan boş yer (MB).
func (a App) UnpackedMB() uint64 { return unpackedRatio * a.TotalDownload() }

// LoginUser, ilk girişin kullanıcı adı; yoksa boş.
func (a App) LoginUser(domain string) string {
	return strings.ReplaceAll(a.Login.User, "{{host}}", domain)
}

// linuxNames, imaj işlemci adının Linux'taki karşılığı (`uname -m`).
var linuxNames = map[string]string{"amd64": "x86_64", "arm64": "aarch64"}

// Architectures, uygulamanın VE bütün parçalarının yayınlandığı işlemciler; hem
// imajın hem Linux'un adıyla. Sunucu Linux'un adını bildirir.
func (a App) Architectures() []string {
	var out []string
	for _, arch := range a.Pin.Arch {
		if slices.ContainsFunc(a.Parts, func(p Part) bool { return !slices.Contains(p.Pin.Arch, arch) }) {
			continue
		}
		out = append(out, arch)
		if name, ok := linuxNames[arch]; ok {
			out = append(out, name)
		}
	}
	return out
}

// Supports, bu işlemcide kurulabildiğini söyler; iki adlandırmayı da tanır.
func (a App) Supports(arch string) bool { return slices.Contains(a.Architectures(), arch) }

// Protected, uygulamanın Kadran parolası arkasında kurulup kurulmayacağıdır
// (K-193): girişi olmayanlar hep, hesabını ilk gelenin açtığı ya da parolası
// herkesçe bilinenler ilk ayar bitene kadar.
func (a App) Protected() bool {
	return a.Login.Kind == LoginNone || a.Login.Kind == LoginSignup || a.Login.Kind == LoginDefault
}
