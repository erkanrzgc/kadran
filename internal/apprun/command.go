package apprun

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/store"
)

// ExitError, komutun 0'dan farklı bir kodla bittiğini bildirir.
type ExitError struct{ Code int }

func (e ExitError) Error() string { return fmt.Sprintf("it exited with code %d", e.Code) }

// Command, komutu uygulamanın ortamı, sınırları ve ağıyla bir kez çalıştırır.
// İş imajının kullanıcısını tabanın ONBUILD adımları değiştirebilir.
// Diskler BAĞLANMAZ: eski sürüm aynı diske yazıyor olabilir.
func (r Runner) Command(ctx context.Context, app store.App, commit, command string, output execclient.LogSink) error {
	return r.command(ctx, app, commit, command, CommandTimeout, output)
}

func (r Runner) command(parent context.Context, app store.App, commit, command string, limit time.Duration, output execclient.LogSink) error {
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	res, err := r.run(ctx, app, job{
		name: commandJob, base: imageTag(app.ID, commit), port: app.ContainerPort,
		env:    map[string]string{"KADRAN_MODE": "run", "KADRAN_COMMAND": command},
		sealed: app.Env, output: output,
		limits: limits(app.MemoryBytes, app.CPUMillis, app.BlkioWeight),
	})
	if err != nil {
		if parent.Err() == nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("it did not finish in %s: %w", limit, err)
		}
		return err
	}
	if res.code != 0 {
		return ExitError{Code: res.code}
	}
	return nil
}
