package store

import (
	"errors"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/vault/vaulttest"
)

func TestPreviewRejectsStaleParent(t *testing.T) {
	s, ctx := newAppStore(t), t.Context()
	if _, err := s.CreateApp(ctx, sampleApp("blog")); err != nil {
		t.Fatal(err)
	}
	p := Previews{Branches: "*", Domain: "p.example.com", RepoID: 1}
	parent, err := s.UpdateApp(ctx, "blog", AppUpdate{Previews: &p})
	if err != nil {
		t.Fatal(err)
	}
	child := sampleApp(PreviewID(parent.ID, 0))
	child.PreviewOf, child.PreviewBranch, child.GitBranch = parent.ID, "feat", "feat"
	child.Env, child.Domain = nil, "blog-feat.p.example.com"
	p.Branches = "trusted/*"
	p, err = s.SealPreviews(parent.ID, p, map[string]string{"KEY": "new"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateApp(ctx, parent.ID, AppUpdate{Previews: &p}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreatePreview(ctx, child, 0, parent); err == nil {
		t.Error("eski desenle seçilen dal yeni ortamı aldı")
	}
	if _, err := s.GetApp(ctx, child.ID); !errors.Is(err, ErrAppNotFound) {
		t.Fatalf("yer açılmamalıydı: %v", err)
	}
}

func TestPreviewCannotBypassSealing(t *testing.T) {
	s := newAppStore(t)
	a := sampleApp("blog-pre1")
	a.PreviewOf = "blog"
	a.PreviewBranch = a.GitBranch
	a.Env = map[string]string{"BAD": "plain"}
	if _, err := s.CreateApp(t.Context(), a); err == nil {
		t.Fatal("accepted preview with arbitrary environment")
	}
}

// Önizlemenin parolası asıl uygulamanın satırından okunur; kopya tutulsaydı
// değişen parola önizlemede eski hâliyle kalabilirdi.
func TestPreviewGateFollowsParent(t *testing.T) {
	s, ctx := newAppStore(t), t.Context()
	parent := sampleApp("blog")
	parent.Previews = Previews{}
	if _, err := s.CreateApp(ctx, parent); err != nil {
		t.Fatal(err)
	}
	parent, err := s.UpdateApp(ctx, "blog", AppUpdate{Previews: &Previews{Branches: "*", Domain: "p.example.com", RepoID: 1}})
	if err != nil {
		t.Fatal(err)
	}
	child := sampleApp(PreviewID("blog", 0))
	child.PreviewOf, child.PreviewBranch, child.GitBranch = "blog", "feat/a", "feat/a"
	child.Env = map[string]string{"LIVE": "plain"}
	if _, err := s.CreatePreview(ctx, child, 0, parent); err == nil {
		t.Fatal("önizleme dışarıdan ortam aldı")
	}
	child.Env, child.Domain = nil, "blog-feat-a.p.example.com"
	if _, err := s.CreatePreview(ctx, child, 0, parent); err != nil {
		t.Fatal(err)
	}
	rel := buildRelease(t, s, child.ID, strings.Repeat("a", 40))
	if err := s.SetActiveRelease(ctx, child.ID, rel.ID); err != nil {
		t.Fatal(err)
	}
	for limit, gate := range map[uint32]string{60: strings.Repeat("a", 64), 600: strings.Repeat("b", 64), 0: ""} {
		if _, err := s.UpdateApp(ctx, "blog", AppUpdate{Gate: &gate, RequestLimit: &limit}); err != nil {
			t.Fatal(err)
		}
		d, err := s.ActiveDeployment(ctx, child.ID)
		app, appErr := s.GetApp(ctx, child.ID)
		if err != nil || appErr != nil || d.Gate != gate || app.Gate != gate {
			t.Fatalf("rota %q, uygulama %q, beklenen %q (%v, %v)", d.Gate, app.Gate, gate, err, appErr)
		}
		if d.RequestLimit != limit || app.RequestLimit != limit {
			t.Fatalf("istek sınırı: rota %d, uygulama %d, beklenen %d", d.RequestLimit, app.RequestLimit, limit)
		}
	}
}

// Mühür uygulama kimliğine bağlı: her yerin değeri kendi kimliğiyle açılır.
func TestPreviewEnvIsSealedForItsSlot(t *testing.T) {
	p, err := newAppStore(t).SealPreviews("blog", Previews{Branches: "*"}, map[string]string{"KEY": "test-only"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, env := range p.Env {
		if id, _, v := vaulttest.Open(t, storeTestIdentity, env["KEY"]); id != PreviewID("blog", i) || v != "test-only" {
			t.Fatalf("yer %d: %q kimliğiyle mühürlü", i, id)
		}
	}
}
