// Package railway, kullanıcının kurduğu railway aracıyla servisleri okur ve yönetir.
// Jeton okunmaz ve saklanmaz; oturum aracın kendisinindir.
package railway

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/desktop/internal/toolrun"
)

type Error string

func (e Error) Error() string { return string(e) }

const (
	ErrNotInstalled Error = "Railway CLI is not installed."
	ErrNotSignedIn  Error = "Sign in with railway login."
	ErrTimeout      Error = "Railway request timed out."
	ErrCancelled    Error = "Railway request was cancelled."
	ErrResponse     Error = "Unrecognised Railway response."
	ErrFailed       Error = "Railway request failed."
	ErrInvalid      Error = "Invalid Railway service."
	ErrUnknown      Error = "Result unknown. Refresh."
	ErrRefused      Error = "Railway refused the request."
	ErrStale        Error = "Deployment changed. Refresh."
)

const (
	readTimeout  = 30 * time.Second
	writeTimeout = 90 * time.Second
)

func Find() (string, error) {
	path, e := toolrun.Find("railway")
	if errors.Is(e, toolrun.ErrNotFound) {
		return "", ErrNotInstalled
	}
	if e != nil {
		return "", ErrFailed
	}
	return path, nil
}

func read(parent context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, readTimeout)
	defer cancel()
	res, e := start(ctx, args)
	switch {
	case e != nil:
		return nil, e
	case res.Overflow:
		return nil, ErrResponse
	case ctx.Err() != nil:
		return nil, contextError(ctx)
	case res.Err != nil && notSignedIn(res):
		return nil, ErrNotSignedIn
	case res.Err != nil:
		return nil, ErrFailed
	}
	return res.Out, nil
}

// Başlamış bir işlemin sonucu yalnız araç açıkça reddettiyse "olmadı" sayılır.
func write(parent context.Context, args ...string) error {
	ctx, cancel := context.WithTimeout(parent, writeTimeout)
	defer cancel()
	res, e := start(ctx, args)
	switch {
	case e != nil:
		return e
	case !res.Started:
		return ErrFailed
	case ctx.Err() != nil || res.Overflow:
		return ErrUnknown
	case res.Err == nil:
		return nil
	case notSignedIn(res):
		return ErrNotSignedIn
	case refused(res):
		return ErrRefused
	}
	return ErrUnknown
}

func start(ctx context.Context, args []string) (toolrun.Result, error) {
	if ctx.Err() != nil {
		return toolrun.Result{}, contextError(ctx)
	}
	path, e := Find()
	if e != nil {
		return toolrun.Result{}, e
	}
	return toolrun.Run(ctx, path, args...), nil
}

func contextError(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ErrTimeout
	}
	return ErrCancelled
}

func mentions(res toolrun.Result, phrases ...string) bool {
	text := strings.ToLower(string(res.Diag) + "\n" + string(res.Out))
	for _, phrase := range phrases {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

// Erişimi olmayan kaynak da "run `railway login` again" önerir ama oturum yok demek değildir;
// bu yüzden cümle baştaki "please" ile aranır.
func notSignedIn(res toolrun.Result) bool {
	return mentions(res, "please login with `railway login`", "please run `railway login` again", "not logged in", "not authenticated")
}

// Bağlantı koptuysa istek ulaşmış olabilir; "not found" DNS hatasında da geçer.
func refused(res toolrun.Result) bool {
	return !mentions(res, "timed out", "timeout", "connection", "network", "dns", "error sending request") && mentions(res, "you do not have access", "not found", "no deployment", "cannot be redeployed", "cannot be restarted")
}
