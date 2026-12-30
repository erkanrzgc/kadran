// Package preview, GitHub ve GitLab dallarını üç sabit önizleme yerine dağıtır.
package preview

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"path"
	"regexp"
	"strings"

	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// Bölüyü yalnız yıldız geçebilir. path.Match için geçici ayırıcı Git
// dalında ve kabul edilen desende bulunamayan NUL karakteridir.
func Match(pattern, name string) bool {
	var b strings.Builder
	escaped, class := false, false
	for _, r := range pattern {
		switch {
		case escaped:
			escaped = false
		case r == '\\':
			escaped = true
		case r == '[':
			class = true
		case r == ']':
			class = false
		case r == '?' && !class:
			b.WriteString("[^\x00]")
			continue
		}
		if r == '/' {
			r = 0
		}
		b.WriteRune(r)
	}
	ok, _ := path.Match(b.String(), strings.ReplaceAll(name, "/", "\x00"))
	return ok
}

var nonDNS = regexp.MustCompile("[^a-z0-9]+")

func Label(id, branch string, suffix bool) string {
	slug := strings.Trim(nonDNS.ReplaceAllString(strings.ToLower(branch), "-"), "-")
	label := id + "-" + slug
	if len(label) <= 63 && !suffix && slug != "" {
		return label
	}
	hash := sha256.Sum256([]byte(branch))
	return fmt.Sprintf("%s-%x", strings.TrimRight(label[:min(len(label), 56)], "-"), hash[:3])
}

// Keeps, yerdeki önizlemenin asıl uygulamanın bugünkü ayarlarına uyduğunu
// söyler. Uymayan yer silinip yeniden kurulur: önizleme tek başına güncellenmez.
func Keeps(parent, slot store.App, i int) bool {
	p := parent.Previews
	_, domain, _ := strings.Cut(slot.Domain, ".")
	want := child(parent, i, Target{Name: slot.PreviewBranch, Domain: slot.Domain})
	return p.Branches != "" && slot.PreviewBranch != parent.GitBranch && Match(p.Branches, slot.PreviewBranch) &&
		domain == p.Domain && maps.Equal(slot.Env, p.Env[i]) && inherited(slot) == inherited(want)
}

type settings struct {
	host, owner, repo, dockerfile, health string
	port, cpu, blkio, start               uint32
	memory                                uint64
	stopFirst                             bool
	build                                 store.AppBuild
}

func inherited(a store.App) settings {
	return settings{a.GitHost, a.GitOwner, a.GitRepo, a.DockerfilePath, a.HealthPath, a.ContainerPort, a.CPUMillis, a.BlkioWeight, a.StartSeconds, a.MemoryBytes, a.StopFirst, a.Build}
}

type Target struct{ Name, SHA, Domain string }

func Plan(parent store.App, branches []*pb.GitBranch, slots [3]store.App) [3]Target {
	var plan [3]Target
	var pending []*pb.GitBranch
	used := map[string]bool{}
	n := 0
	for _, b := range branches {
		if b.Name == parent.GitBranch || !Match(parent.Previews.Branches, b.Name) {
			continue
		}
		if n == len(plan) {
			break
		}
		n++
		i := existing(slots, b.Name)
		if i < 0 {
			pending = append(pending, b)
			continue
		}
		domain := slots[i].Domain
		used[domain] = true
		plan[i] = Target{b.Name, b.CommitSha, domain}
	}
	for i := range plan {
		if len(pending) == 0 {
			break
		}
		if plan[i].Name != "" {
			continue
		}
		b := pending[0]
		pending = pending[1:]
		domain := available(parent, b.Name, used)
		used[domain] = true
		plan[i] = Target{b.Name, b.CommitSha, domain}
	}
	return plan
}

func existing(slots [3]store.App, name string) int {
	for i, s := range slots {
		if s.PreviewBranch == name {
			return i
		}
	}
	return -1
}

func available(a store.App, name string, used map[string]bool) string {
	domain := Label(a.ID, name, false) + "." + a.Previews.Domain
	for n := 0; used[domain]; n++ {
		key := name
		if n > 0 {
			key = fmt.Sprintf("%s:%d", name, n)
		}
		domain = Label(a.ID, key, true) + "." + a.Previews.Domain
	}
	return domain
}
