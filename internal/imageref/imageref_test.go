package imageref

import (
	"strings"
	"testing"
)

const digest = "sha256:5bf055c7e002b432aea71501b03b09c53097f68e4456a87529efb48637fae579"

func TestParseFillsInWhatDockerWould(t *testing.T) {
	for in, want := range map[string]string{
		"nginx":                             "docker.io/library/nginx:latest",
		"nginxinc/nginx-unprivileged:1.27":  "docker.io/nginxinc/nginx-unprivileged:1.27",
		"ghcr.io/ben/web":                   "ghcr.io/ben/web:latest",
		"registry.example.com:5000/a/b/c:1": "registry.example.com:5000/a/b/c:1",
		"ghcr.io/ben/web@" + digest:         "ghcr.io/ben/web@" + digest,
		"ghcr.io/ben/web:1.2@" + digest:     "ghcr.io/ben/web:1.2@" + digest,
		"index.docker.io/library/redis:8":   "docker.io/library/redis:8",
	} {
		if got, err := Parse(in); err != nil || got.String() != want {
			t.Errorf("%q = %q (%v), beklenen %q", in, got, err, want)
		}
	}
}

func TestParseRefusesWhatCouldEscapeTheDockerfile(t *testing.T) {
	for _, in := range []string{
		"", "UPPER/case", "a b", "a\nUSER 0", "a$IMAGE", "ghcr.io/../x", "ghcr.io//x", "ghcr.io/x:", "ghcr.io/x:-a", "ghcr.io/x@sha256:abc",
		"localhost/x", "localhost:5000/x", "127.0.0.1/x", "127.0.0.1:5000/x", "169.254.169.254/x", "https://ghcr.io/x", "user@ghcr.io/x", strings.Repeat("a", 256),
	} {
		if got, err := Parse(in); err == nil {
			t.Errorf("%q kabul edildi: %s", in, got)
		}
	}
}

func TestDockerfileHasOnlyTheImageAndTheUser(t *testing.T) {
	got, err := Source{Name: "ghcr.io/ben/web", Digest: digest, User: "1000:0"}.Dockerfile()
	if want := "FROM ghcr.io/ben/web@" + digest + "\nUSER 1000:0\n"; err != nil || got != want {
		t.Errorf("Dockerfile = %q (%v), beklenen %q", got, err, want)
	}
	if got, err = (Source{Name: "ghcr.io/ben/web", Digest: digest}).Dockerfile(); err != nil || strings.Contains(got, "USER") {
		t.Errorf("kullanıcı verilmedi ama %q yazıldı (%v)", got, err)
	}
	for _, s := range []Source{
		{Name: "ghcr.io/ben/web:1.2", Digest: digest}, {Name: "nginx", Digest: digest}, {Name: "ghcr.io/ben/web", Digest: "latest"},
		{Name: "ghcr.io/ben/web", Digest: digest, User: "0"}, {Name: "ghcr.io/ben/web", Digest: digest, User: "root"},
		{Name: "ghcr.io/ben/web", Digest: digest, User: "1000\nUSER 0"}, {Name: "ghcr.io/ben/web", Digest: digest, User: "4294967295"},
	} {
		if got, err := s.Dockerfile(); err == nil {
			t.Errorf("%+v kabul edildi: %q", s, got)
		}
	}
}

// Aynı commit iki imaja düşerse geri alma yanlış sürümü açar.
func TestCommitDiffersForEveryImageAndUser(t *testing.T) {
	base := Source{Name: "ghcr.io/ben/web", Digest: digest}
	seen := map[string]Source{}
	for _, s := range []Source{base, {Name: base.Name, Digest: base.Digest, User: "1000"}, {Name: "ghcr.io/ben/api", Digest: digest}, {Name: base.Name, Digest: strings.Replace(digest, "5bf0", "5bf1", 1)}} {
		id, err := s.Commit()
		if err != nil || len(id) != 40 {
			t.Fatalf("%+v: %q (%v)", s, id, err)
		}
		if other, dup := seen[id]; dup {
			t.Errorf("%+v ile %+v aynı kimlikte", s, other)
		}
		seen[id] = s
	}
	again, _ := base.Commit()
	if _, ok := seen[again]; !ok {
		t.Error("aynı kaynak her seferinde aynı kimliği vermeli")
	}
}
