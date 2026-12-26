package vercel

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"time"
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
	cwd, e := os.Stat(".")
	if e != nil {
		return "", ErrFailed
	}
	names := []string{"vercel"}
	if runtime.GOOS == "windows" {
		names = []string{"vercel.exe", "vercel.cmd"}
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		info, e := os.Stat(dir)
		if e != nil || os.SameFile(cwd, info) {
			continue
		}
		for _, name := range names {
			p := filepath.Join(dir, name)
			real, e := filepath.EvalSymlinks(p)
			if e != nil {
				continue
			}
			parent, e := os.Stat(filepath.Dir(real))
			if e != nil || os.SameFile(cwd, parent) {
				continue
			}
			if path, e := exec.LookPath(p); e == nil && path == p {
				return p, nil
			}
		}
	}
	return "", ErrNotInstalled
}

// CLI kendi oturumunu kullansın. Üst süreçteki VERCEL_TOKEN başka bir
// hesaba ait olabilir. Yalnız listedeki değişkenleri okuyup aktarıyoruz.
var environmentKeys = []string{
	"PATH", "PATHEXT", "SystemRoot", "WINDIR", "COMSPEC", "TEMP", "TMP", "TMPDIR",
	"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "HOMEDRIVE", "HOMEPATH",
	"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "LANG", "LC_ALL",
	"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy", "NODE_EXTRA_CA_CERTS",
}

func environment() []string {
	var env []string
	for _, key := range environmentKeys {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	return env
}

type capture struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
	stop     context.CancelFunc
}

func (c *capture) Write(p []byte) (int, error) {
	if len(p) > c.limit-c.buf.Len() {
		c.overflow = true
		c.stop()
		return len(p), nil
	}
	return c.buf.Write(p)
}

func run(parent context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return nil, contextError(ctx)
	}
	path, e := Find()
	if e != nil {
		return nil, e
	}
	dir, e := os.MkdirTemp("", "kadran-vercel-")
	if e != nil {
		return nil, ErrFailed
	}
	defer os.RemoveAll(dir)
	// Proje adı veya API yolu açıkça verilir. Çalışma dizini her çağrıda yenidir.
	cmd := command(path, args)
	if cmd == nil {
		return nil, ErrFailed
	}
	cmd.Dir = dir
	cmd.Env = environment()
	out, diag := capture{limit: 4 << 20, stop: cancel}, capture{limit: 64 << 10, stop: cancel}
	cmd.Stdout, cmd.Stderr = &out, &diag
	e = execute(ctx, cmd)
	if out.overflow || diag.overflow {
		return nil, ErrResponse
	}
	if ctx.Err() != nil {
		return nil, contextError(ctx)
	}
	if e != nil {
		if loginError(diag.buf.Bytes()) || loginError(out.buf.Bytes()) {
			return nil, ErrNotSignedIn
		}
		return nil, ErrFailed
	}
	return out.buf.Bytes(), nil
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

func waitTree(ctx context.Context, cmd *exec.Cmd, kill func()) error {
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case e := <-done:
		kill()
		return e
	case <-ctx.Done():
		kill()
		return <-done
	}
}
