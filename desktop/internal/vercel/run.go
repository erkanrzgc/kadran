package vercel

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/desktop/internal/toolrun"
)

type Error string

func (e Error) Error() string { return string(e) }

const (
	ErrNotInstalled Error = "Vercel CLI is not installed."
	ErrNotSignedIn  Error = "Sign in with vercel login."
	ErrTimeout      Error = "Vercel request timed out."
	ErrCancelled    Error = "Vercel request was cancelled."
	ErrResponse     Error = "Unrecognised Vercel response."
	ErrFailed       Error = "Vercel request failed."
	ErrInvalidName  Error = "Invalid project name."
)

func Find() (string, error) {
	path, e := toolrun.Find("vercel")
	if errors.Is(e, toolrun.ErrNotFound) {
		return "", ErrNotInstalled
	}
	if e != nil {
		return "", ErrFailed
	}
	return path, nil
}

func run(parent context.Context, args ...string) ([]byte, error) {
	write := args[0] == "redeploy" || args[0] == "rollback" || args[0] == "promote"
	limit := 30 * time.Second
	if write {
		limit = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	if ctx.Err() != nil {
		return nil, contextError(ctx)
	}
	path, e := Find()
	if e != nil {
		return nil, e
	}
	// Proje adı, yayın kimliği veya API yolu açıkça verilir. Çalışma dizini her çağrıda yenidir.
	res := toolrun.Run(ctx, path, args...)
	if write && res.Started {
		if ctx.Err() != nil || res.Overflow {
			return nil, ErrUnknown
		}
		if res.Err != nil {
			return nil, writeError(string(res.Diag) + "\n" + string(res.Out))
		}
		return nil, nil
	}
	if res.Overflow {
		return nil, ErrResponse
	}
	if ctx.Err() != nil {
		return nil, contextError(ctx)
	}
	if res.Err != nil {
		if loginError(res.Diag) || loginError(res.Out) {
			return nil, ErrNotSignedIn
		}
		return nil, ErrFailed
	}
	return res.Out, nil
}

var invalidToken = regexp.MustCompile(`\bThe specified token is not valid([.,!]|\s*$)`)

func loginError(b []byte) bool {
	return bytes.Contains(b, []byte("No existing credentials found")) || invalidToken.Match(b)
}

func contextError(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ErrTimeout
	}
	return ErrCancelled
}

const (
	ErrUnknown Error = "Result unknown. Refresh."
	ErrPlan    Error = "Rollback restricted by plan."
	ErrRefused Error = "Vercel refused the request."
	ErrStale   Error = "Deployment changed. Refresh."
)

func writeError(output string) error {
	s := strings.ToLower(output)
	for _, word := range []string{"timeout", "timed out", "network", "connection", "socket", "fetch failed", "econn", "etimedout", "enotfound", "eai_again", "eof", "disconnected", "offline", "broken pipe", "dns lookup"} {
		if strings.Contains(s, word) {
			return ErrUnknown
		}
	}
	switch {
	case loginError([]byte(output)):
		return ErrNotSignedIn
	case strings.Contains(s, "hobby") || strings.Contains(s, "plan does not") || strings.Contains(s, "upgrade your plan") || strings.Contains(s, "upgrade to pro"):
		return ErrPlan
	case strings.Contains(s, "forbidden") || strings.Contains(s, "permission") || strings.Contains(s, "not authorized") || strings.Contains(s, "not found") || strings.Contains(s, "not allowed") || strings.Contains(s, "denied") || strings.Contains(s, "invalid") || strings.Contains(s, "cannot roll back") || strings.Contains(s, "rejected") || strings.Contains(s, "refused the request") || strings.Contains(s, "not supported") || strings.Contains(s, "cannot be redeployed"):
		return ErrRefused
	default:
		return ErrUnknown
	}
}

func Redeploy(ctx context.Context, id string) error {
	if !validID(id, "dpl_") {
		return ErrInvalidName
	}
	_, err := run(ctx, "redeploy", id, "--no-wait", "--target", "production", "--no-color", "--non-interactive")
	return err
}
func Rollback(ctx context.Context, id string) error {
	return switchProduction(ctx, "rollback", id)
}

func Promote(ctx context.Context, id string) error {
	return switchProduction(ctx, "promote", id)
}

func switchProduction(ctx context.Context, action, id string) error {
	if !validID(id, "dpl_") {
		return ErrInvalidName
	}
	_, err := run(ctx, action, id, "--yes", "--timeout", "60s", "--no-color", "--non-interactive")
	return err
}
