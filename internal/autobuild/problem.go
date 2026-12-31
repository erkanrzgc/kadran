package autobuild

import (
	"slices"
	"strconv"
	"strings"
)

// Problem, deponun neden hazırlanamadığıdır. kadran-git kadrand'a yalnız kodu
// ve dosya yollarını gönderir; cümleyi kadrand buradan kurar. Böylece git
// sözleşmesinde serbest metin taşınmaz (K-167).
type Problem struct {
	Code  string
	Paths []string
}

const (
	codeUnknown      = "unknown"
	codeNoStart      = "no-start-allowed"
	codeBadStart     = "bad-start"
	codeOther        = "other-language"
	codeGoVersion    = "go-version"
	codeGoMain       = "go-main"
	codeGoMany       = "go-many"
	codePythonStart  = "python-start"
	codePackageJSON  = "package-json"
	codeNodeStart    = "node-start"
	codeNodeBuild    = "node-build"
	codeMissing      = "missing-" // + tür
	codeLink         = "link"
	codeName         = "name"
	codeTooLarge     = "too-large"
	codeCorrupt      = "corrupt"
	maxProblemPaths  = 5
	maxProblemLength = 100
)

var problems = map[string]string{
	codeUnknown: "could not tell what this project is: looked in the repository root for Dockerfile, go.mod, requirements.txt, " +
		"pyproject.toml, package.json, index.html and public/index.html — add a Dockerfile",
	codeNoStart:   "Kadran serves this kind of site itself, so it has no start command",
	codeBadStart:  "invalid start command — one line, at most " + strconv.Itoa(maxStart) + " bytes",
	codeOther:     "this looks like a PHP or Ruby project, which Kadran cannot build by itself — add a Dockerfile",
	codeGoVersion: "go.mod has no go version line",
	codeGoMain:    "no Go main package in the repository root or under cmd/ — add a Dockerfile",
	codeGoMany:    "this repository has more than one Go program — add a Dockerfile that builds the right one",
	codePythonStart: "this is a Python project, but Kadran could not find how it starts: set a start command, " +
		"for example \"gunicorn app:app --bind 0.0.0.0:$PORT\"",
	codePackageJSON:          "package.json is not valid JSON",
	codeNodeStart:            "package.json has no start script: set a start command, for example \"node server.js\"",
	codeNodeBuild:            "package.json has no build script, so there is no site to build",
	codeMissing + KindGo:     "this repository has no go.mod in its root, so it cannot be built as Go",
	codeMissing + KindPython: "this repository has no requirements.txt or pyproject.toml in its root, so it cannot be built as Python",
	codeMissing + KindNode:   "this repository has no package.json in its root, so it cannot be built as Node.js",
	codeMissing + KindSPA:    "this repository has no package.json in its root, so it cannot be built as a single-page site",
	codeMissing + KindStatic: "this repository has no index.html or public/index.html, so it cannot be served as a static site",
	codeLink:                 "this repository contains a symbolic link, which only a Dockerfile build of a public repository supports",
	codeName:                 "this repository has a file name with a backslash or a colon, which only a Dockerfile build of a public repository supports",
	codeTooLarge:             "this repository is too large: Kadran builds at most 128 MB compressed, 512 MB unpacked and 100,000 files",
	codeCorrupt:              "GitHub sent an archive that could not be read, try again",
}

func (p Problem) Error() string {
	text, ok := problems[p.Code]
	if !ok {
		return "this repository could not be prepared for a build"
	}
	shown := make([]string, 0, maxProblemPaths)
	for _, path := range p.Paths[:min(len(p.Paths), maxProblemPaths)] {
		shown = append(shown, strconv.QuoteToASCII(path[:min(len(path), maxProblemLength)]))
	}
	if len(shown) > 0 {
		text += " (" + strings.Join(shown, ", ") + ")"
	}
	return text
}

func (p Problem) Is(target error) bool {
	other, ok := target.(Problem)
	return ok && other.Code == p.Code && slices.Equal(other.Paths, p.Paths)
}

func problem(code string, paths ...string) error { return Problem{Code: code, Paths: paths} }

func missing(kind string) error { return problem(codeMissing + kind) }
