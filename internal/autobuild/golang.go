package autobuild

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// goFloor, eski go.mod'lar için kullanılan sürüm: yeni derleyici eski modülü
// derler, tersi olmaz.
const goFloor = "1.27"

var (
	goVersion = regexp.MustCompile(`(?m)^go[ \t]+1\.([0-9]{1,3})`)
	goMain    = regexp.MustCompile(`(?m)^package[ \t]+main\b`)
	goLocal   = regexp.MustCompile(`=>[ \t]*\.`)
)

func goPlan(f Files, start, args string) (Plan, error) {
	if !f.has("go.mod") {
		return Plan{}, missing(KindGo)
	}
	m := goVersion.FindSubmatch(f["go.mod"])
	if m == nil {
		return Plan{}, problem(codeGoVersion)
	}
	version := goFloor
	minor, _ := strconv.Atoi(string(m[1]))
	if floor, _ := strconv.Atoi(strings.TrimPrefix(goFloor, "1.")); minor > floor {
		version = "1." + strconv.Itoa(minor)
	}
	target, err := goTarget(f)
	if err != nil {
		return Plan{}, err
	}
	run := start
	if run == "" {
		run = "app"
	}
	cmd, err := shell(run)
	if err != nil {
		return Plan{}, err
	}
	deps := ""
	if !goLocal.Match(f["go.mod"]) {
		deps = "COPY go.mod ./\nRUN go mod download\n"
		if f.has("go.sum") {
			deps = "COPY go.mod go.sum ./\nRUN go mod download\n"
		}
	}
	file := "FROM " + registry + "golang:" + version + " AS build\nWORKDIR /src\n" + args + deps + `COPY . .
RUN rm -rf .kadran && CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/app ` + target + `
FROM ` + registry + `debian:trixie-slim
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /usr/local/go/lib/time/zoneinfo.zip /usr/local/lib/
ENV ZONEINFO=/usr/local/lib/zoneinfo.zip HOME=/tmp
WORKDIR /app
COPY --from=build --chown=` + runAs + ` /src /app
COPY --from=build /out/app /usr/local/bin/app
USER ` + runAs + "\n" + cmd
	return Plan{Kind: KindGo, Start: run, Dockerfile: file}, nil
}

// goTarget, derlenecek programı bulur: kök, yoksa cmd altındaki tek program.
func goTarget(f Files) (string, error) {
	var cmds []string
	for name, body := range f {
		dir, sub := strings.CutSuffix(name, "/main.go")
		switch {
		case sub:
			cmds = append(cmds, dir)
		case strings.HasSuffix(name, ".go") && goMain.Match(body):
			return ".", nil
		}
	}
	slices.Sort(cmds)
	switch len(cmds) {
	case 0:
		return "", problem(codeGoMain)
	case 1:
		return "./" + cmds[0], nil
	}
	return "", problem(codeGoMany, cmds...)
}
