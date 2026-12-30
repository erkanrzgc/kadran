package bridge

import (
	"context"
	"errors"

	"github.com/erkanrzgc/kadran/desktop/internal/console"
	"github.com/erkanrzgc/kadran/desktop/internal/guard"
	"github.com/erkanrzgc/kadran/internal/vynk"
)

// VynkClient, bu bilgisayardaki parola yöneticisi (K-207).
type VynkClient interface {
	Installed() bool
	Create(ctx context.Context, r vynk.Record) error
}

// Vynk, gerçek istemci.
type Vynk struct{}

// Installed, `vynk` komutunun bulunduğunu söyler.
func (Vynk) Installed() bool { return vynk.Installed() }

// Create, Vynk'te yeni kayıt açar.
func (Vynk) Create(ctx context.Context, r vynk.Record) error { return vynk.Create(ctx, r) }

// vynkCodes, arayüzün kendi dilinde söylediği hatalar.
var vynkCodes = []struct {
	err  error
	code string
}{
	{vynk.ErrNotInstalled, "missing"},
	{vynk.ErrLocked, "locked"},
	{vynk.ErrDenied, "denied"},
	{vynk.ErrExpired, "expired"},
	{vynk.ErrNotFound, "not_found"},
	{console.ErrSecretBusy, "busy"},
	{console.ErrNoSecret, "closed"},
}

// vynkError, hatayı "vynk:<kod>" yapar; bilinmeyenin metni arayüze gitmez.
func vynkError(err error) error {
	if err == nil {
		return nil
	}
	for _, c := range vynkCodes {
		if errors.Is(err, c.err) {
			return errors.New("vynk:" + c.code)
		}
	}
	return errors.New("vynk:failed")
}

// VynkInstalled, "Vynk'e kaydet" düğmesinin gösterilip gösterilmeyeceği.
func (b *Bridge) VynkInstalled() bool { return b.deps.Vynk != nil && b.deps.Vynk.Installed() }

// VynkSaveSecret, çalışmanın gizli karttaki değerlerini Vynk'e kaydeder.
// Değer arayüzden gelmez; kullanıcı Vynk'te onaylayana kadar bekler.
func (b *Bridge) VynkSaveSecret(runID string) error {
	r, err := b.runner()
	if err != nil {
		return err
	}
	id, err := guard.RunID(runID)
	if err != nil {
		return err
	}
	if b.deps.Vynk == nil {
		return vynkError(vynk.ErrNotInstalled)
	}
	return vynkError(r.SaveSecret(id, b.deps.Vynk.Create))
}

// ConsoleSecretClosed, kullanıcı kartı kapatınca değerleri bellekten siler ve
// süren kaydetmeyi iptal eder.
func (b *Bridge) ConsoleSecretClosed(runID string) error {
	r, err := b.runner()
	if err != nil {
		return err
	}
	id, err := guard.RunID(runID)
	if err != nil {
		return err
	}
	r.DropSecret(id)
	return nil
}
