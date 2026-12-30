package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/gitlab"
)

// GitLab anahtarını bu program kendi kullanıcısıyla yazar: `kadran gitlab
// connect` kök SSH'ıyla gelir ama kök, kadran-git'in dizinine hiç yazmaz.

// connectGitLab'ın çıkış kodları; internal/bootstrap/gitlab.go bunları okur.
const (
	exitBadToken = 3
	exitRejected = 4
	exitTooBroad = 5
)

// maxTokenInput, standart girdiden okunan en çok bayt.
const maxTokenInput = 4 << 10

func exitCode(err error) int {
	switch {
	case errors.Is(err, gitlab.ErrBadToken):
		return exitBadToken
	case errors.Is(err, gitlab.ErrRejected):
		return exitRejected
	case errors.Is(err, gitlab.ErrTooBroad):
		return exitTooBroad
	}
	return 1
}

// connectGitLab anahtarı in'den okur; GitLab bitiş gününü söylediyse out'a yazar.
func connectGitLab(ctx context.Context, lab *gitlab.Service, in io.Reader, out io.Writer) error {
	raw, err := io.ReadAll(io.LimitReader(in, maxTokenInput))
	if err != nil {
		return errors.New("could not read the token")
	}
	if err := lab.Connect(ctx, strings.TrimSpace(string(raw))); err != nil {
		return err
	}
	if end := lab.Status().GetExpiresAt(); end != nil {
		_, err = fmt.Fprintln(out, "expires", end.AsTime().Format(time.DateOnly))
	}
	return err
}
