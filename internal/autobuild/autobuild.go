// Package autobuild, Dockerfile'ı olmayan deponun türünü tanır ve Dockerfile'ını
// yazar (K-209). Depodan hiçbir şey çalıştırmaz, ağa çıkmaz.
package autobuild

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Tanınan türler. KindDockerfile deponun kendi Dockerfile'ı demektir; seçilemez.
const (
	KindDockerfile = "dockerfile"
	KindGo         = "go"
	KindPython     = "python"
	KindNode       = "node"
	KindSPA        = "spa"
	KindStatic     = "static"
)

const (
	registry   = "mirror.gcr.io/library/" // Docker Hub'ın indirme sınırı yok
	maxStart   = 1024
	pathDigest = 16
	runAs      = "1000:1000"
)

// ErrUnknown, depoda tanınan hiçbir işaret olmadığını söyler.
var ErrUnknown = problem(codeUnknown)

var (
	wantedPattern = regexp.MustCompile(`^(Dockerfile|composer\.json|Gemfile|go\.(mod|sum)|requirements\.txt|pyproject\.toml|(uv|poetry|yarn)\.lock|Procfile|runtime\.txt|` +
		`\.python-version|\.nvmrc|\.node-version|\.npmrc|package\.json|package-lock\.json|npm-shrinkwrap\.json|pnpm-lock\.yaml|pnpm-workspace\.yaml|` +
		`server\.js|(manage|main|app)\.py|(public/)?index\.html|[A-Za-z0-9._-]+\.go|cmd/[A-Za-z0-9._-]+/main\.go)$`)
	argPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// Files, deponun yalnız tanımaya yarayan dosyaları: yol ve içerik.
type Files map[string][]byte

func (f Files) has(name string) bool { _, ok := f[name]; return ok }

// Wanted, dosyanın Files'a konup konmayacağını söyler.
func Wanted(path string) bool {
	return wantedPattern.MatchString(path) && !strings.HasSuffix(path, "_test.go")
}

// Kinds, kullanıcının seçebildiği türler.
func Kinds() []string { return []string{KindGo, KindPython, KindNode, KindSPA, KindStatic} }

// Label, türün ekranda görünen adı.
func Label(kind string) string {
	switch kind {
	case KindDockerfile:
		return "Dockerfile"
	case KindGo:
		return "Go"
	case KindPython:
		return "Python"
	case KindNode:
		return "Node.js"
	case KindSPA:
		return "single-page site"
	case KindStatic:
		return "static site"
	}
	return kind
}

// Options, kullanıcının ayarları; boş alan Kadran'ın seçimine bırakılır.
// BuildArgs yalnız adlardır: değerleri yürütücü derlemeye ayrıca verir.
type Options struct {
	Kind, Start string
	Port        uint32 // uygulamanın dinleyeceği port
	BuildArgs   []string
}

// Validate, ayarları depoya bakmadan denetler.
func (o Options) Validate() error {
	if o.Kind != "" && !slices.Contains(Kinds(), o.Kind) {
		return fmt.Errorf("unknown build type (%q) — use %s", o.Kind, strings.Join(Kinds(), ", "))
	}
	if err := validStart(o.Start); err != nil {
		return err
	}
	if o.Start != "" && (o.Kind == KindSPA || o.Kind == KindStatic) {
		return errNoStart
	}
	if o.Port == 0 || o.Port > 65535 {
		return errors.New("the app port must be between 1 and 65535")
	}
	for _, name := range o.BuildArgs {
		if !argPattern.MatchString(name) {
			return fmt.Errorf("invalid build argument name (%q)", name)
		}
	}
	return nil
}

var errNoStart = problem(codeNoStart)

func validStart(s string) error {
	if len(s) > maxStart || !utf8.ValidString(s) || strings.TrimSpace(s) != s || strings.ContainsFunc(s, unicode.IsControl) {
		return problem(codeBadStart)
	}
	return nil
}

// Plan, tanınan tür ve yazılan Dockerfile. KindDockerfile'da ikisi de boştur.
type Plan struct{ Kind, Start, Dockerfile string }

// Path, Dockerfile'ın arşivdeki yeri. İçeriğin özetini taşır: aynı commit'i
// ayrı ayarlarla derleyen iki uygulama birbirinin dosyasını ezmez.
func (p Plan) Path() string {
	if p.Dockerfile == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(p.Dockerfile))
	return Dir + "/" + hex.EncodeToString(sum[:])[:pathDigest] + "/Dockerfile"
}

// Staged, kadran-git'in hazırladığı derleme; Path, KindDockerfile'da boştur.
type Staged struct{ Kind, Start, Path string }

// Dir, yazılan Dockerfile'ların arşivdeki dizini.
const Dir = ".kadran"

// Detect, deponun türünü bulur ve Dockerfile'ı yazar. Seçilen tür, deponun
// kendi Dockerfile'ından da önce gelir.
func Detect(f Files, o Options) (Plan, error) {
	if err := o.Validate(); err != nil {
		return Plan{}, err
	}
	p, err := detect(f, o)
	if err != nil || p.Dockerfile == "" {
		return p, err
	}
	// PORT imaja yazılır: uygulamanın portu kurulduktan sonra değişmez, kullanıcının
	// verdiği PORT da imajdakini ezer. CMD tek satır olduğu için son CMD bulunur.
	at := strings.LastIndex(p.Dockerfile, "\nCMD [") + 1
	p.Dockerfile = p.Dockerfile[:at] + "ENV PORT=" + strconv.FormatUint(uint64(o.Port), 10) + "\n" + p.Dockerfile[at:]
	return p, nil
}

func detect(f Files, o Options) (Plan, error) {
	kind := o.Kind
	if kind == "" {
		var err error
		if kind, err = guess(f, o); err != nil {
			return Plan{}, err
		}
	}
	args := buildArgs(o.BuildArgs)
	switch kind {
	case KindGo:
		return goPlan(f, o.Start, args)
	case KindPython:
		return pythonPlan(f, o.Start, args)
	case KindNode:
		return nodePlan(f, o.Start, args)
	case KindSPA:
		return spaPlan(f, args)
	case KindStatic:
		if o.Start != "" {
			return Plan{}, errNoStart
		}
		return staticPlan(f)
	}
	return Plan{Kind: KindDockerfile}, nil
}

func guess(f Files, o Options) (string, error) {
	page := f.has("index.html") || f.has("public/index.html")
	switch {
	case f.has("Dockerfile"):
		return KindDockerfile, nil
	case f.has("go.mod"):
		return KindGo, nil
	case f.has("requirements.txt"), f.has("pyproject.toml"):
		return KindPython, nil
	// Bu projelerde package.json ya da index.html çoğunlukla yardımcıdır; tek başına
	// kurulursa çalışmayan bir site çıkar.
	case f.has("composer.json"):
		return "", problem(codeOther, "composer.json")
	case f.has("Gemfile"):
		return "", problem(codeOther, "Gemfile")
	case f.has("package.json"):
		pkg, err := readPackage(f)
		switch {
		case err != nil:
			return "", err
		case o.Start != "" || pkg.serves(f):
			return KindNode, nil
		case pkg.Scripts["build"] != "":
			return KindSPA, nil
		case !page:
			return KindNode, nil // başlatma komutunun eksik olduğunu nodePlan söyler
		}
	}
	if page {
		return KindStatic, nil
	}
	return "", ErrUnknown
}

// buildArgs, derleme argümanlarını ARG satırlarına çevirir: tanımlanmayan
// argümanı RUN göremez.
func buildArgs(names []string) string {
	sorted := slices.Clone(names)
	slices.Sort(sorted)
	var b strings.Builder
	for _, name := range slices.Compact(sorted) {
		b.WriteString("ARG " + name + "\n")
	}
	return b.String()
}

// shell, komutu CMD satırına çevirir. JSON dizisi tek satırdır ve Docker onun
// içinde değişken açmaz; komutu konteynerdeki kabuk okur. bash, çünkü son komuta
// yerini bırakır ve kapanış sinyali uygulamaya ulaşır. Debian'ın sh'ı bırakmıyor:
// Docker 10 sn bekleyip uygulamayı öldürüyordu (ölçüldü, K-209).
func shell(command string) (string, error) {
	if err := validStart(command); err != nil {
		return "", err
	}
	raw, err := json.Marshal([]string{"bash", "-c", command})
	return "CMD " + string(raw) + "\n", err
}
