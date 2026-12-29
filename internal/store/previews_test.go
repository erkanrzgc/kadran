package store

import "testing"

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
