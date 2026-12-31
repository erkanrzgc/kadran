package autobuild

import (
	"regexp"
	"strings"
)

const pythonDefault = "3.13"

var (
	pythonVersion = regexp.MustCompile(`^(?:python-)?(3\.1[0-4])(?:\.[0-9]+)?\s*$`)
	procfileWeb   = regexp.MustCompile(`(?m)^web:[ \t]*(.+?)[ \t\r]*$`)
	djangoModule  = regexp.MustCompile(`DJANGO_SETTINGS_MODULE['"]\s*,\s*['"]([A-Za-z_][A-Za-z0-9_]*)\.`)
	pythonApp     = regexp.MustCompile(`(?m)^([A-Za-z_][A-Za-z0-9_]*)[ \t]*(?::[^=\n]*)?=[ \t]*(FastAPI|Flask)\(`)
	pipNeedsFiles = regexp.MustCompile(`(?m)^[ \t]*(-|\.|file:)|@[ \t]*file:`)
)

func pythonPlan(f Files, start, args string) (Plan, error) {
	if !f.has("requirements.txt") && !f.has("pyproject.toml") {
		return Plan{}, missing(KindPython)
	}
	server := ""
	if start == "" {
		if start, server = pythonStart(f); start == "" {
			return Plan{}, problem(codePythonStart)
		}
	}
	cmd, err := shell(start)
	if err != nil {
		return Plan{}, err
	}
	file := "FROM " + registry + "python:" + pythonBase(f) + `-slim
ENV PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1 PIP_ROOT_USER_ACTION=ignore PIP_DISABLE_PIP_VERSION_CHECK=1 HOME=/tmp
WORKDIR /app
` + args + pythonInstall(f)
	if server != "" {
		file += "RUN pip install --no-cache-dir " + server + "\n"
	}
	file += "COPY --chown=" + runAs + " . .\nRUN rm -rf .kadran && chown " + runAs + " /app\nUSER " + runAs + "\n"
	if f.has("manage.py") {
		// Ayarı eksik projede düşebilir; site yine açılır, yalnız stil dosyaları eksik kalır.
		file += "RUN python manage.py collectstatic --noinput || echo 'collectstatic failed, continuing without it'\n"
	}
	return Plan{Kind: KindPython, Start: start, Dockerfile: file + cmd}, nil
}

// pythonStart, başlatma komutunu ve onun istediği sunucu paketini bulur.
// Procfile kendi sunucusunu bağımlılıklarda taşır.
func pythonStart(f Files) (start, server string) {
	if m := procfileWeb.FindSubmatch(f["Procfile"]); m != nil {
		return string(m[1]), ""
	}
	if m := djangoModule.FindSubmatch(f["manage.py"]); m != nil {
		return "gunicorn " + string(m[1]) + ".wsgi --bind 0.0.0.0:$PORT", "gunicorn"
	}
	for _, module := range []string{"main", "app"} {
		if m := pythonApp.FindSubmatch(f[module+".py"]); m != nil {
			target := module + ":" + string(m[1])
			if string(m[2]) == "FastAPI" {
				return "uvicorn " + target + " --host 0.0.0.0 --port $PORT", "uvicorn"
			}
			return "gunicorn " + target + " --bind 0.0.0.0:$PORT", "gunicorn"
		}
	}
	for _, module := range []string{"main", "app"} {
		if f.has(module + ".py") {
			return "python " + module + ".py", ""
		}
	}
	return "", ""
}

func pythonBase(f Files) string {
	for _, name := range []string{".python-version", "runtime.txt"} {
		if m := pythonVersion.FindSubmatch(f[name]); m != nil {
			return string(m[1])
		}
	}
	return pythonDefault
}

// pythonInstall, yalnız bağımlılıkları kurar. Kaynağa bakan gereksinim dosyası
// için depo önce kopyalanır.
func pythonInstall(f Files) string {
	const install = "RUN pip install --no-cache-dir -r "
	const list = "/tmp/requirements.txt"
	switch {
	case f.has("requirements.txt"):
		if pipNeedsFiles.Match(f["requirements.txt"]) {
			return "COPY . .\nRUN rm -rf .kadran\n" + install + "requirements.txt\n"
		}
		return "COPY requirements.txt ./\n" + install + "requirements.txt\n"
	case f.has("uv.lock"):
		return "COPY pyproject.toml uv.lock ./\nRUN pip install --no-cache-dir uv && uv export --frozen --no-dev --no-emit-project -o " + list + "\n" + install + list + "\n"
	case f.has("poetry.lock"):
		return "COPY pyproject.toml poetry.lock ./\nRUN pip install --no-cache-dir poetry poetry-plugin-export && poetry export -o " + list + "\n" + install + list + "\n"
	}
	return "COPY pyproject.toml ./\n" +
		`RUN python -c "import tomllib; print('\n'.join(tomllib.load(open('pyproject.toml', 'rb')).get('project', {}).get('dependencies', [])))" > ` + list + "\n" +
		strings.TrimSpace(install+list) + "\n"
}
