package store

import (
	"context"
	"fmt"
	"strconv"
)

type Previews struct {
	Branches, Domain string
	RepoID           int64
	Env              [3]map[string]string
}

func PreviewID(parent string, i int) string {
	return parent + "-pre" + strconv.Itoa(i+1)
}

// Yalnız yeni gelen değerleri mühürle. Eski değerler yer değiştiremez.
func (s *Store) SealPreviews(id string, p Previews, set map[string]string, remove []string) (Previews, error) {
	for i, env := range p.Env {
		sealed, err := s.sealEnv(PreviewID(id, i), set)
		if err != nil {
			return Previews{}, fmt.Errorf("could not seal preview environment: %w", err)
		}
		slot := App{Env: env}
		applyEnv(&slot, sealed, remove)
		p.Env[i] = slot.Env
	}
	return p, nil
}

// Yer dışarıdan ortam kabul etmez. Yalnız o yer için mühürlenmiş değerler okunur.
func (s *Store) CreatePreview(ctx context.Context, a App, i int) (App, error) {
	parent, err := s.GetApp(ctx, a.PreviewOf)
	if err != nil {
		return App{}, err
	}
	if i < 0 || i >= len(parent.Previews.Env) || a.ID != PreviewID(parent.ID, i) || parent.Previews.Branches == "" ||
		a.GitBranch == parent.GitBranch || a.GitBranch != a.PreviewBranch || len(a.Env) != 0 {
		return App{}, fmt.Errorf("invalid preview slot %s", a.ID)
	}
	a.Env = sortedArgs(parent.Previews.Env[i])
	return s.insertApp(ctx, a)
}
