package autobuild

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const nodeDefault = "24"

// nodeMajors, taban imajı olan ve hâlâ kullanılan sürümler.
var nodeMajors = []string{"18", "20", "22", "24", "26"}

var (
	nodeExact      = regexp.MustCompile(`^v?([0-9]{1,3})(\.[0-9]+)*\s*$`)
	nodeRange      = regexp.MustCompile(`(?:^|[\s|^~=v])([0-9]{1,3})(?:\.[0-9x*]+)*`)
	packageManager = regexp.MustCompile(`^(npm|pnpm|yarn)@([0-9]{1,3})(\.[0-9]{1,5}){1,2}`)
	// devServer, geliştirme sunucusu açan başlatma komutlarıdır: yayında site
	// derlenip düz dosya olarak sunulur.
	devServer = regexp.MustCompile(`^(react-scripts start|vite(\s+(dev|serve|preview))?|astro (dev|preview)|ng serve|vue-cli-service serve)(\s+-.*)?$`)
)

type packageJSON struct {
	Scripts        map[string]string `json:"scripts"`
	PackageManager string            `json:"packageManager"`
	Engines        struct {
		Node string `json:"node"`
	} `json:"engines"`
}

func readPackage(f Files) (packageJSON, error) {
	var pkg packageJSON
	if err := json.Unmarshal(f["package.json"], &pkg); err != nil {
		return pkg, problem(codePackageJSON)
	}
	return pkg, nil
}

// serves, projenin kendi sunucusu olduğunu söyler. npm, start yoksa server.js açar.
func (p packageJSON) serves(f Files) bool {
	start := strings.TrimSpace(p.Scripts["start"])
	return start != "" && !devServer.MatchString(start) || start == "" && f.has("server.js")
}

// nodeRun: npm ve pnpm "start" betiğini kendi kabuğunda açar; bash olunca kapanış
// sinyali node'a da ulaşır (bkz. shell).
const nodeRun = "ENV NODE_ENV=production HOSTNAME=0.0.0.0 npm_config_script_shell=/bin/bash\n"

func nodePlan(f Files, start, args string) (Plan, error) {
	if !f.has("package.json") {
		return Plan{}, missing(KindNode)
	}
	pkg, err := readPackage(f)
	if err != nil {
		return Plan{}, err
	}
	tool := nodeTool(f, pkg)
	if start == "" {
		if strings.TrimSpace(pkg.Scripts["start"]) == "" && !f.has("server.js") {
			return Plan{}, problem(codeNodeStart)
		}
		start = tool.name + " start"
		if pkg.Scripts["start"] == "" {
			start = "npm start" // server.js'i yalnız npm kendiliğinden açar
		}
	}
	cmd, err := shell(start)
	if err != nil {
		return Plan{}, err
	}
	file := nodeBuild(f, pkg, tool, args, "") + nodeRun + cmd
	return Plan{Kind: KindNode, Start: start, Dockerfile: file}, nil
}

func spaPlan(f Files, args string) (Plan, error) {
	if !f.has("package.json") {
		return Plan{}, missing(KindSPA)
	}
	pkg, err := readPackage(f)
	if err != nil {
		return Plan{}, err
	}
	if pkg.Scripts["build"] == "" {
		return Plan{}, problem(codeNodeBuild)
	}
	file := nodeBuild(f, pkg, nodeTool(f, pkg), args, " AS build") + `RUN for d in dist build out _site dist/*/browser; do if [ -f "$d/index.html" ]; then mv "$d" /tmp/site; exit 0; fi; done; ` +
		`echo 'The build made no index.html in dist, build, out or _site. If this app needs a server, set its type to node and give a start command.'; exit 1
` + siteStage("--from=build /tmp/site", true)
	return Plan{Kind: KindSPA, Dockerfile: file}, nil
}

type tool struct{ name, setup, install, lock string }

// nodeTool, kilit dosyasına ve package.json'a göre paket yöneticisini seçer.
func nodeTool(f Files, pkg packageJSON) tool {
	name, version := "", ""
	major := 0
	if m := packageManager.FindStringSubmatch(pkg.PackageManager); m != nil {
		name, version = m[1], strings.TrimPrefix(m[0], m[1]+"@")
		major, _ = strconv.Atoi(m[2])
	}
	pick := func(want, fallback string) string {
		if name == want {
			return want + "@" + version
		}
		return want + "@" + fallback
	}
	switch {
	case f.has("pnpm-lock.yaml"):
		return tool{"pnpm", "npm install -g " + pick("pnpm", "10"), "pnpm install --frozen-lockfile", "pnpm-lock.yaml"}
	case f.has("yarn.lock") && name == "yarn" && major > 1:
		// Yeni Yarn npm'den kurulmaz; corepack package.json'daki sürümü indirir.
		return tool{"yarn", "npm install -g --force corepack && corepack enable yarn", "yarn install --immutable", ""}
	case f.has("yarn.lock"):
		return tool{"yarn", "npm install -g --force " + pick("yarn", "1.22.22"), "yarn install --frozen-lockfile", "yarn.lock"}
	case f.has("package-lock.json"):
		return tool{"npm", "", "npm ci", "package-lock.json"}
	case f.has("npm-shrinkwrap.json"):
		return tool{"npm", "", "npm ci", "npm-shrinkwrap.json"}
	}
	return tool{"npm", "", "npm install", ""}
}

// nodeBuild, bağımlılıkları kurar ve projeyi derler. Kurulum betikleri de root
// olmadan çalışır.
func nodeBuild(f Files, pkg packageJSON, t tool, args, stage string) string {
	const own = "COPY --chown=" + runAs + " "
	const source = own + ". .\nRUN rm -rf " + Dir + "\n"
	b := "FROM " + registry + "node:" + nodeBase(f, pkg) + "-slim" + stage + "\n"
	if t.setup != "" {
		b += "RUN " + t.setup + "\n"
	}
	b += "ENV HOME=/home/node COREPACK_ENABLE_DOWNLOAD_PROMPT=0\nRUN mkdir /app && chown " + runAs + " /app\nWORKDIR /app\nUSER " + runAs + "\n" + args
	if installNeedsSource(f, pkg, t) {
		b += source + "RUN " + t.install + "\n"
	} else {
		b += own + "package.json"
		for _, name := range []string{t.lock, ".npmrc"} {
			if name != "" && f.has(name) {
				b += " " + name
			}
		}
		b += " ./\nRUN " + t.install + "\n" + source
	}
	if pkg.Scripts["build"] != "" {
		b += "RUN " + t.name + " run build\n"
	}
	return b
}

// installNeedsSource, kurulumun yalnız package.json ile yapılamadığını söyler:
// kurulum betiği, çalışma alanı, yerel paket, yama ya da depodaki Yarn dosyaları.
func installNeedsSource(f Files, pkg packageJSON, t tool) bool {
	for _, script := range []string{"preinstall", "install", "postinstall", "prepare"} {
		if pkg.Scripts[script] != "" {
			return true
		}
	}
	raw := string(f["package.json"])
	return t.name == "yarn" && t.lock == "" || f.has("pnpm-workspace.yaml") ||
		slices.ContainsFunc([]string{`"workspaces"`, `"file:`, `"link:`, `"patchedDependencies"`}, func(s string) bool { return strings.Contains(raw, s) })
}

func nodeBase(f Files, pkg packageJSON) string {
	for _, name := range []string{".nvmrc", ".node-version"} {
		if m := nodeExact.FindSubmatch(f[name]); m != nil && slices.Contains(nodeMajors, string(m[1])) {
			return string(m[1])
		}
	}
	if strings.ContainsAny(pkg.Engines.Node, "<>") {
		return nodeDefault
	}
	best := ""
	for _, m := range nodeRange.FindAllStringSubmatch(pkg.Engines.Node, -1) {
		if slices.Contains(nodeMajors, m[1]) && m[1] > best {
			best = m[1]
		}
	}
	if best == "" {
		return nodeDefault
	}
	return best
}
