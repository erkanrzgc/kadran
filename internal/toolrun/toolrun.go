// Package toolrun, kullanıcının kurduğu bir komut satırı aracını (vercel, railway, vynk)
// sınırlı ortam, süre ve çıktıyla çalıştırır.
package toolrun

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// ErrNotFound, araç PATH'te yok demektir.
var ErrNotFound = errors.New("tool not found")

var errStart = errors.New("tool could not be started")

// Find, aracı yalnız mutlak PATH dizinlerinde arar; çalışma dizinindeki aynı
// adlı dosya hiçbir zaman seçilmez.
func Find(tool string) (string, error) {
	cwd, e := os.Stat(".")
	if e != nil {
		return "", errStart
	}
	names := []string{tool}
	if runtime.GOOS == "windows" {
		names = []string{tool + ".exe", tool + ".cmd"}
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		info, e := os.Stat(dir) //nolint:gosec // G703: Mutlak PATH dizininin yalnız kimliği çalışma diziniyle karşılaştırılır.
		if e != nil || os.SameFile(cwd, info) {
			continue
		}
		for _, name := range names {
			p := filepath.Join(dir, name)
			real, e := filepath.EvalSymlinks(p)
			if e != nil {
				continue
			}
			parent, e := os.Stat(filepath.Dir(real)) //nolint:gosec // G703: Bağın gerçek üst dizini çalışma dizini ise aracı reddetmek için stat gerekir.
			if e != nil || os.SameFile(cwd, parent) {
				continue
			}
			if path, e := exec.LookPath(p); e == nil && path == p {
				return p, nil
			}
		}
	}
	return "", ErrNotFound
}

// EnvironmentKeys, araca geçen değişkenlerin tamamıdır. Araç kendi oturumunu
// kullansın: üst süreçteki VERCEL_TOKEN ya da RAILWAY_TOKEN başka bir hesaba ait
// olabilir. Testler sahte aracın değişkenlerini ekler.
var EnvironmentKeys = []string{
	"PATH", "PATHEXT", "SystemRoot", "WINDIR", "COMSPEC", "TEMP", "TMP", "TMPDIR",
	"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "HOMEDRIVE", "HOMEPATH",
	"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "LANG", "LC_ALL",
	"VYNK_DATA_DIR", // başka bir kasayı açmasın
	"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy", "NODE_EXTRA_CA_CERTS",
}

func environment() []string {
	var env []string
	for _, key := range EnvironmentKeys {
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

// Result, aracın bir koşusudur. Started, süreç başladıysa doğrudur: başlamış bir
// yazma işleminin sonucu, hata dönse de bilinmiyor olabilir.
type Result struct {
	Out, Diag []byte
	Started   bool
	Overflow  bool
	Err       error
}

const (
	outputLimit     = 4 << 20
	diagnosticLimit = 64 << 10
)

// Run, aracı boş ve geçici bir dizinde, süzülmüş ortamla çalıştırır. ctx bitince ya da
// çıktı sınırı aşılınca aracın bütün süreç ağacı sonlandırılır.
func Run(parent context.Context, path string, args ...string) Result {
	return RunInput(parent, path, nil, nil, args...)
}

// RunInput, Run gibidir; env'i süzülmüş ortama ekler, input'u standart girdiden verir. Gizli değer
// argümana değil buraya yazılır: argümanları aynı makinedeki süreçler görür.
func RunInput(parent context.Context, path string, env []string, input []byte, args ...string) Result {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	dir, e := os.MkdirTemp("", "kadran-tool-")
	if e != nil {
		return Result{Err: errStart}
	}
	defer os.RemoveAll(dir)
	cmd := command(ctx, path, args)
	if cmd == nil {
		return Result{Err: errStart}
	}
	cmd.Dir = dir
	cmd.Env = append(environment(), env...)
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	out, diag := capture{limit: outputLimit, stop: cancel}, capture{limit: diagnosticLimit, stop: cancel}
	cmd.Stdout, cmd.Stderr = &out, &diag
	e = execute(ctx, cmd)
	return Result{Out: out.buf.Bytes(), Diag: diag.buf.Bytes(), Started: cmd.Process != nil, Overflow: out.overflow || diag.overflow, Err: e}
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
