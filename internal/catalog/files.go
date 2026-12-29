package catalog

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// startPath, giriş betiğinin imajdaki yeridir.
const startPath = "/kadran/start.sh"

// split, `scheme://user:password@host:port/name` adresini parçalar. Parola
// onaltılık üretildiği için kaçış çözmek gerekmez (dbsetup.newSecrets).
const split = `%[1]s_url=${%[2]s:?this app needs %[3]s}
rest=${%[1]s_url#*://}
%[1]s_user=${rest%%%%:*} rest=${rest#*:}
%[1]s_password=${rest%%%%@*} rest=${rest#*@}
%[1]s_host=${rest%%%%:*} rest=${rest#*:}
%[1]s_port=${rest%%%%/*} %[1]s_name=${rest#*/}
`

// Files, tarifin `catalog` dalındaki dosyalarını üretir: yol → içerik.
//
// Komut satırları yalnız değiştiklerinde yazılır: ENTRYPOINT yazmak taban
// imajın CMD satırını sıfırlar, ikisi birlikte yeniden verilir.
func (a App) Files() map[string]string {
	lines := base(a.Image, a.Pin.Digest, a.Dockerfile)
	entrypoint, command := a.Pin.Entrypoint, a.Pin.Cmd
	if a.Entrypoint != nil {
		entrypoint, command = a.Entrypoint, nil
	}
	if a.Command != nil {
		command = a.Command
	}
	out := map[string]string{}
	script := a.startScript()
	if script != "" {
		out[a.ID+"/start.sh"] = script
		lines = append(lines, "COPY "+a.ID+"/start.sh "+startPath)
		entrypoint = append([]string{"/bin/sh", startPath}, entrypoint...)
	}
	lines = append(lines, fmt.Sprintf("USER %d", a.User))
	if script != "" || a.Entrypoint != nil {
		lines = append(lines, "ENTRYPOINT "+execForm(entrypoint))
	}
	if script != "" || a.Entrypoint != nil || a.Command != nil {
		lines = append(lines, "CMD "+execForm(command))
	}
	out[a.DockerfilePath()] = strings.Join(lines, "\n") + "\n"
	for _, p := range a.Parts {
		out[a.PartDockerfile(p)] = p.dockerfile()
	}
	return out
}

func base(image, digest string, steps []string) []string {
	repository, _, _ := cutLast(image, ":")
	lines := []string{"FROM " + repository + "@" + digest}
	if len(steps) > 0 {
		lines = append(append(lines, "USER 0"), steps...)
	}
	return lines
}

func (p Part) dockerfile() string {
	lines := append(base(p.Image, p.Pin.Digest, p.Dockerfile), fmt.Sprintf("USER %d", p.User))
	if p.Entrypoint != nil {
		lines = append(lines, "ENTRYPOINT "+execForm(p.Entrypoint))
	}
	if p.Entrypoint != nil || p.Command != nil {
		lines = append(lines, "CMD "+execForm(p.Command))
	}
	return strings.Join(lines, "\n") + "\n"
}

// startScript, servis adresini uygulamanın beklediği değişkenlere yazan giriş
// betiği; gerekmiyorsa boş.
func (a App) startScript() string {
	if len(a.Connect) == 0 && len(a.Start) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("#!/bin/sh\nset -eu\n")
	values := strings.Join(slices.Collect(maps.Values(a.Connect)), "\n")
	if strings.Contains(values, "${db_") {
		fmt.Fprintf(&b, split, "db", "DATABASE_URL", "a database")
	}
	if strings.Contains(values, "${redis_") {
		fmt.Fprintf(&b, split, "redis", "REDIS_URL", "Redis")
	}
	for _, key := range slices.Sorted(maps.Keys(a.Connect)) {
		fmt.Fprintf(&b, "export %s=\"%s\"\n", key, a.Connect[key])
	}
	for _, line := range a.Start {
		b.WriteString(line + "\n")
	}
	b.WriteString("exec \"$@\"\n")
	return b.String()
}

func execForm(args []string) string {
	if args == nil {
		args = []string{}
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(args) // Dizgi dizisi her zaman yazılır.
	return strings.TrimSpace(b.String())
}

func cutLast(s, sep string) (before, after string, found bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}
