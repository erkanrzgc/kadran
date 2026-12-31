package autobuild

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

func files(kv ...string) Files {
	f := Files{}
	for i := 0; i < len(kv); i += 2 {
		f[kv[i]] = []byte(kv[i+1])
	}
	return f
}

// detectAt, portu verilmemiş ayarı 3000 ile dener.
func detectAt(f Files, o Options) (Plan, error) {
	if o.Port == 0 {
		o.Port = 3000
	}
	return Detect(f, o)
}

func TestDetectPicksTheKind(t *testing.T) {
	const next = `{"scripts":{"build":"next build","start":"next start"}}`
	for name, c := range map[string]struct {
		files       Files
		opts        Options
		kind, start string
	}{
		"dockerfile":           {files("Dockerfile", "", "package.json", next), Options{}, KindDockerfile, ""},
		"seçilen tür kazanır":  {files("Dockerfile", "", "package.json", next), Options{Kind: KindNode}, KindNode, "npm start"},
		"go kökte":             {files("go.mod", "module x\n\ngo 1.27\n", "main.go", "// a\npackage main\n"), Options{}, KindGo, "app"},
		"go cmd altında":       {files("go.mod", "module x\ngo 1.27.3\n", "x.go", "package x\n", "cmd/web/main.go", "package main\n"), Options{}, KindGo, "app"},
		"php deposunda seçim":  {files("composer.json", "{}", "package.json", next), Options{Kind: KindNode}, KindNode, "npm start"},
		"python node'u yener":  {files("requirements.txt", "flask", "package.json", next, "app.py", "app = Flask(__name__)"), Options{}, KindPython, "gunicorn app:app --bind 0.0.0.0:$PORT"},
		"procfile":             {files("requirements.txt", "", "Procfile", "release: x\nweb: gunicorn a.wsgi\n", "manage.py", ""), Options{}, KindPython, "gunicorn a.wsgi"},
		"django":               {files("requirements.txt", "Django", "manage.py", `os.environ.setdefault("DJANGO_SETTINGS_MODULE", "shop.settings.prod")`), Options{}, KindPython, "gunicorn shop.wsgi --bind 0.0.0.0:$PORT"},
		"fastapi":              {files("pyproject.toml", "", "main.py", "api: FastAPI = FastAPI(title='x')"), Options{}, KindPython, "uvicorn main:api --host 0.0.0.0 --port $PORT"},
		"yerel paketli python": {files("requirements.txt", "./lib\n", "main.py", "print(1)"), Options{}, KindPython, "python main.py"},
		"düz python":           {files("requirements.txt", "", "main.py", "print(1)"), Options{}, KindPython, "python main.py"},
		"elle başlatma":        {files("requirements.txt", ""), Options{Start: "python x.py"}, KindPython, "python x.py"},
		"node":                 {files("package.json", next), Options{}, KindNode, "npm start"},
		"node server.js":       {files("package.json", "{}", "server.js", ""), Options{}, KindNode, "npm start"},
		"pnpm":                 {files("package.json", next, "pnpm-lock.yaml", ""), Options{}, KindNode, "pnpm start"},
		"yalnız build":         {files("package.json", `{"scripts":{"build":"vite build"}}`), Options{}, KindSPA, ""},
		"cra geliştirme":       {files("package.json", `{"scripts":{"build":"react-scripts build","start":"react-scripts start"}}`), Options{}, KindSPA, ""},
		"vite preview":         {files("package.json", `{"scripts":{"build":"vite build","start":"vite preview --port 3000"}}`), Options{}, KindSPA, ""},
		"build, elle başlatma": {files("package.json", `{"scripts":{"build":"x"}}`), Options{Start: "node build"}, KindNode, "node build"},
		"araçlı düz site":      {files("package.json", `{"devDependencies":{"prettier":"3"}}`, "index.html", ""), Options{}, KindStatic, ""},
		"düz site":             {files("index.html", ""), Options{}, KindStatic, ""},
		"public":               {files("public/index.html", ""), Options{}, KindStatic, ""},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := detectAt(c.files, c.opts)
			if err != nil || p.Kind != c.kind || p.Start != c.start {
				t.Fatalf("%+v, %v; beklenen %s %q", p, err, c.kind, c.start)
			}
			if (p.Kind == KindDockerfile) != (p.Path() == "") {
				t.Errorf("yol %q", p.Path())
			}
		})
	}
}

func TestDetectExplainsWhatItCannotBuild(t *testing.T) {
	for name, c := range map[string]struct {
		files Files
		opts  Options
		want  string
	}{
		"boş depo":             {files("README.md", ""), Options{}, "package.json"},
		"php":                  {files("composer.json", "{}", "package.json", `{"scripts":{"build":"vite build"}}`), Options{}, `PHP or Ruby project, which Kadran cannot build by itself — add a Dockerfile ("composer.json")`},
		"ruby":                 {files("Gemfile", "", "public/index.html", ""), Options{}, "PHP or Ruby"},
		"bozuk package.json":   {files("package.json", "{"), Options{}, "package.json is not valid JSON"},
		"başlatma yok":         {files("package.json", "{}"), Options{}, "start command"},
		"python başlatma yok":  {files("requirements.txt", ""), Options{}, "start command"},
		"go sürümü yok":        {files("go.mod", "module x", "main.go", "package main"), Options{}, "go.mod"},
		"go kütüphane":         {files("go.mod", "go 1.27", "x.go", "package x"), Options{}, "main package"},
		"go iki program":       {files("go.mod", "go 1.27", "cmd/b/main.go", "package main", "cmd/a/main.go", "package main"), Options{}, `("cmd/a", "cmd/b")`},
		"tür ile depo uymaz":   {files("index.html", ""), Options{Kind: KindGo}, "go.mod"},
		"bilinmeyen tür":       {files("index.html", ""), Options{Kind: "php"}, "build type"},
		"düz sitede başlatma":  {files("index.html", ""), Options{Start: "x"}, "start command"},
		"satır sonu":           {files("package.json", "{}"), Options{Start: "a\nRUN b"}, "start command"},
		"uzun komut":           {files("package.json", "{}"), Options{Start: strings.Repeat("a", 1025)}, "start command"},
		"derleme argümanı adı": {files("package.json", "{}"), Options{Start: "a", BuildArgs: []string{"A\nRUN x"}}, "build argument"},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := detectAt(c.files, c.opts)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("%+v, %v; beklenen metin %q", p, err, c.want)
			}
		})
	}
	for _, port := range []uint32{0, 65536} {
		if _, err := Detect(files("index.html", ""), Options{Port: port}); err == nil {
			t.Errorf("port %d kabul edildi", port)
		}
	}
	if _, err := detectAt(Files{}, Options{}); !errors.Is(err, ErrUnknown) {
		t.Errorf("boş depo ErrUnknown değil: %v", err)
	}
}

// Yürütücü klasik derleyiciyi kullanır ve konteynerin yetkisi yoktur (K-042).
func TestDockerfilesFitTheExecutor(t *testing.T) {
	evil := `node x.js "CMD [" "$A" ; echo 'ş' && b \`
	for name, c := range map[string]struct {
		files Files
		opts  Options
	}{
		"go":                 {files("go.mod", "go 1.27", "main.go", "package main"), Options{Start: evil}},
		"python":             {files("requirements.txt", ""), Options{Start: evil}},
		"python yerel paket": {files("requirements.txt", "./lib"), Options{Start: evil}},
		"node":               {files("package.json", "{}"), Options{Start: evil}},
		"spa":                {files("package.json", `{"scripts":{"build":"x"}}`), Options{}},
		"static":             {files("index.html", ""), Options{}},
	} {
		t.Run(name, func(t *testing.T) {
			c.opts.BuildArgs = []string{"VITE_B", "VITE_A"}
			p, err := detectAt(c.files, c.opts)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(p.Dockerfile), "\n")
			user, froms := -1, 0
			for i, l := range lines {
				word, rest, _ := strings.Cut(l, " ")
				switch word {
				case "FROM":
					froms++
					if !strings.HasPrefix(rest, "mirror.gcr.io/library/") {
						t.Errorf("taban: %s", l)
					}
					user = -1
				case "USER":
					user = i
					if rest != "1000:1000" {
						t.Errorf("kullanıcı: %s", l)
					}
				case "ENTRYPOINT", "ADD":
					t.Errorf("beklenmeyen satır: %s", l)
				}
				if strings.Contains(l, "--mount") || strings.HasPrefix(l, "#") {
					t.Errorf("klasik derleyicide çalışmaz: %s", l)
				}
				if c.opts.Start != "" && strings.Contains(l, "node x.js") && !strings.HasPrefix(l, `CMD ["bash","-c","`) {
					t.Errorf("başlatma komutu CMD dışında: %s", l)
				}
			}
			// Aynı commit'in öbür Dockerfile'ları depodaki kod çalışmadan silinir.
			for i, l := range lines {
				if strings.HasSuffix(l, " . .") && !strings.HasPrefix(lines[i+1], "RUN rm -rf .kadran") {
					t.Errorf("%q ardından .kadran silinmiyor", l)
				}
			}
			if name == "node" && !strings.Contains(p.Dockerfile, "npm_config_script_shell=/bin/bash\n") {
				t.Error("npm betiği sinyali iletmeyen kabukta açılır")
			}
			if last := lines[len(lines)-1]; !strings.HasPrefix(last, "CMD [") || strings.HasPrefix(last, `CMD ["sh"`) || user < 0 {
				t.Errorf("son satır %q, USER %d", last, user)
			}
			if lines[len(lines)-2] != "ENV PORT=3000" || strings.Count(p.Dockerfile, "ENV PORT") != 1 {
				t.Errorf("port satırı: %q", lines[len(lines)-2])
			}
			if name != "static" && !strings.Contains(p.Dockerfile, "ARG VITE_A\nARG VITE_B\n") {
				t.Error("derleme argümanları tanımlanmamış")
			}
			if !regexp.MustCompile(`^\.kadran/[0-9a-f]{16}/Dockerfile$`).MatchString(p.Path()) {
				t.Errorf("yol %q", p.Path())
			}
			again, _ := detectAt(c.files, c.opts)
			if again != p {
				t.Error("aynı depo farklı Dockerfile verdi")
			}
		})
	}
}

// Bağımlılıklar kaynaktan önce kopyalanır; kaynağı isteyenler hariç.
func TestDependenciesAreCachedWhenPossible(t *testing.T) {
	for name, c := range map[string]struct {
		files  Files
		cached string
	}{
		"npm":            {files("package.json", `{"scripts":{"start":"x"}}`, "package-lock.json", ""), "COPY --chown=1000:1000 package.json package-lock.json ./\nRUN npm ci\n"},
		"kilitsiz":       {files("package.json", `{"scripts":{"start":"x"}}`), "COPY --chown=1000:1000 package.json ./\nRUN npm install\n"},
		"postinstall":    {files("package.json", `{"scripts":{"start":"x","postinstall":"prisma generate"}}`), ""},
		"workspace":      {files("package.json", `{"scripts":{"start":"x"},"workspaces":["a"]}`), ""},
		"yerel paket":    {files("package.json", `{"scripts":{"start":"x"},"dependencies":{"a":"file:./a"}}`), ""},
		"yarn berry":     {files("package.json", `{"scripts":{"start":"x"},"packageManager":"yarn@4.1.0"}`, "yarn.lock", ""), ""},
		"pip":            {files("requirements.txt", "flask\n", "main.py", ""), "COPY requirements.txt ./\n"},
		"pip iç içe":     {files("requirements.txt", "-r base.txt\n", "main.py", ""), ""},
		"go":             {files("go.mod", "go 1.27", "go.sum", "", "main.go", "package main"), "COPY go.mod go.sum ./\nRUN go mod download\n"},
		"go yerel modül": {files("go.mod", "go 1.27\nreplace a => ./a", "main.go", "package main"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := detectAt(c.files, Options{})
			if err != nil {
				t.Fatal(err)
			}
			first := regexp.MustCompile(`(?m)^COPY .*$`).FindString(p.Dockerfile)
			if c.cached == "" {
				if !strings.HasSuffix(first, " . .") {
					t.Errorf("ilk kopya kaynağın tamamı değil: %s", first)
				}
				return
			}
			if !strings.Contains(p.Dockerfile, c.cached) || strings.HasSuffix(first, " . .") {
				t.Errorf("beklenen %q, Dockerfile:\n%s", c.cached, p.Dockerfile)
			}
		})
	}
}

func TestBaseVersions(t *testing.T) {
	pkg := func(s string) string { return `{"scripts":{"start":"x"},` + s + `}` }
	for name, c := range map[string]struct {
		files Files
		want  string
	}{
		"go eski":         {files("go.mod", "go 1.14", "main.go", "package main"), "golang:" + goFloor},
		"go yeni":         {files("go.mod", "go 1.31.2", "main.go", "package main"), "golang:1.31"},
		"node varsayılan": {files("package.json", pkg(`"a":1`)), "node:" + nodeDefault + "-slim"},
		"nvmrc":           {files("package.json", pkg(`"a":1`), ".nvmrc", "v22.11.0\n"), "node:22-slim"},
		"nvmrc lts":       {files("package.json", pkg(`"a":1`), ".nvmrc", "lts/*\n"), "node:" + nodeDefault + "-slim"},
		"engines":         {files("package.json", pkg(`"engines":{"node":"^20.9.0 || ^22"}`)), "node:22-slim"},
		"engines alt":     {files("package.json", pkg(`"engines":{"node":">=18"}`)), "node:" + nodeDefault + "-slim"},
		"engines desteksiz": {files("package.json", pkg(`"engines":{"node":"12.x"}`)),
			"node:" + nodeDefault + "-slim"},
		"python varsayılan": {files("requirements.txt", "", "main.py", ""), "python:" + pythonDefault + "-slim"},
		"python-version":    {files("requirements.txt", "", "main.py", "", ".python-version", "3.12.4\n"), "python:3.12-slim"},
		"runtime.txt":       {files("requirements.txt", "", "main.py", "", "runtime.txt", "python-3.11.9"), "python:3.11-slim"},
		"python 2":          {files("requirements.txt", "", "main.py", "", "runtime.txt", "python-2.7.18"), "python:" + pythonDefault + "-slim"},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := detectAt(c.files, Options{})
			if err != nil || !strings.HasPrefix(p.Dockerfile, "FROM mirror.gcr.io/library/"+c.want) {
				t.Errorf("%v, %.60s; beklenen %s", err, p.Dockerfile, c.want)
			}
		})
	}
}

func TestWanted(t *testing.T) {
	for p, want := range map[string]bool{
		"package.json": true, "go.mod": true, "main.go": true, "cmd/web/main.go": true, "public/index.html": true, "Dockerfile": true,
		"a/package.json": false, "cmd/web/x/main.go": false, "x_test.go": false, "README.md": false, "cmd/a b/main.go": false, ".env": false,
	} {
		if Wanted(p) != want {
			t.Errorf("%s: %t", p, !want)
		}
	}
}
