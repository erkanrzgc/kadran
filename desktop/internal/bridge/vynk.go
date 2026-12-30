package bridge

import (
	"context"
	"errors"
	"time"

	"github.com/erkanrzgc/kadran/desktop/internal/console"
	"github.com/erkanrzgc/kadran/desktop/internal/guard"
	"github.com/erkanrzgc/kadran/desktop/internal/vynkapp"
	"github.com/erkanrzgc/kadran/internal/client"
	"github.com/erkanrzgc/kadran/internal/localsecret"
	"github.com/erkanrzgc/kadran/internal/vaultcopy"
	"github.com/erkanrzgc/kadran/internal/vynk"
)

// VynkClient, bu bilgisayardaki parola yöneticisi (K-207).
type VynkClient interface {
	Installed() bool
	Create(ctx context.Context, r vynk.Record) error
	EnvRecords(ctx context.Context) ([]vynk.Entry, error)
	Values(ctx context.Context, id string, fields []string) (map[string]string, error)
	Open(ctx context.Context) error
	Stop(ctx context.Context) error
	// Mağaza kartının durumu ve Kadran'ın kurduğu kopya (vynkapp).
	Status(ctx context.Context) vynkapp.Status
	Install(ctx context.Context) error
	Update(ctx context.Context) error
	Remove(ctx context.Context) error
}

// Vynk, gerçek istemci; kurulumu gömülü App yapar.
type Vynk struct{ *vynkapp.App }

// NewVynk, bu bilgisayardaki Vynk.
func NewVynk() Vynk { return Vynk{App: vynkapp.New()} }

// Installed, `vynk` komutunun bulunduğunu söyler.
func (Vynk) Installed() bool { return vynk.Installed() }

// Create, Vynk'te yeni kayıt açar.
func (Vynk) Create(ctx context.Context, r vynk.Record) error { return vynk.Create(ctx, r) }

// EnvRecords, köprüye açık ortam değişkeni kayıtlarını listeler.
func (Vynk) EnvRecords(ctx context.Context) ([]vynk.Entry, error) { return vynk.EnvRecords(ctx) }

// Values, bir kaydın istenen değerlerini tek onayla okur.
func (Vynk) Values(ctx context.Context, id string, fields []string) (map[string]string, error) {
	return vynk.Values(ctx, id, fields)
}

// Open, Vynk'i arka planda başlatır ve penceresini açar.
func (Vynk) Open(ctx context.Context) error { return vynk.Open(ctx) }

// Stop, arka plandaki Vynk'i kapatır.
func (Vynk) Stop(ctx context.Context) error { return vynk.Stop(ctx) }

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
	{vynkapp.ErrBusy, "working"},
	{vynkapp.ErrUnsupported, "unsupported"},
	{vynkapp.ErrInstalled, "installed"},
	{vynkapp.ErrNotManaged, "not_managed"},
	{vynkapp.ErrDownload, "download"},
	{vynkapp.ErrPackage, "package"},
	{vynkapp.ErrInUse, "in_use"},
	{vynkapp.ErrRolledBack, "rolled_back"},
	{vynkapp.ErrDisk, "disk"},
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

// VynkStatus, mağaza kartının durumu.
func (b *Bridge) VynkStatus() vynkapp.Status {
	if b.deps.Vynk == nil {
		return vynkapp.Status{State: vynk.StateMissing}
	}
	return b.deps.Vynk.Status(context.Background())
}

// VynkInstall, Kadran'a gömülü sürümü bu bilgisayara kurar. Arayüz adres ya
// da sürüm vermez.
func (b *Bridge) VynkInstall() error { return b.vynkDo(VynkClient.Install) }

// VynkUpdate, Kadran'ın kurduğu Vynk'i gömülü sürüme geçirir.
func (b *Bridge) VynkUpdate() error { return b.vynkDo(VynkClient.Update) }

// VynkRemove, Kadran'ın kurduğu Vynk'i siler; kasa kalır.
func (b *Bridge) VynkRemove() error { return b.vynkDo(VynkClient.Remove) }

// VynkOpen, Vynk'i başlatır ve kendi penceresini açar.
func (b *Bridge) VynkOpen() error { return b.vynkDo(VynkClient.Open) }

// VynkStop, Vynk'i kapatır.
func (b *Bridge) VynkStop() error { return b.vynkDo(VynkClient.Stop) }

func (b *Bridge) vynkDo(work func(VynkClient, context.Context) error) error {
	if b.deps.Vynk == nil {
		return vynkError(vynk.ErrNotInstalled)
	}
	return vynkError(work(b.deps.Vynk, context.Background()))
}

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

// vaultNotes, testlerin kendi dizinini koyması için değişken.
var vaultNotes = localsecret.Default

// VaultCopies, kasa anahtarı Vynk'e kaydedilmiş sunucular: hedef → tarih
// (RFC 3339). Okunamayan not kaydedilmemiş sayılır; komut sebebini söyler.
func (b *Bridge) VaultCopies() (map[string]string, error) {
	list, err := b.ListServers()
	if err != nil {
		return nil, err
	}
	store, err := vaultNotes()
	if err != nil {
		return nil, err
	}
	saved := map[string]string{}
	for _, s := range list {
		t, err := client.ParseTarget(s.admin)
		if err != nil || t.IsLocal() {
			continue
		}
		if c, ok, err := vaultcopy.Load(store, t.SSHHost, t.SSHPort); err == nil && ok {
			saved[s.Target] = c.Saved.Format(time.RFC3339)
		}
	}
	return saved, nil
}
