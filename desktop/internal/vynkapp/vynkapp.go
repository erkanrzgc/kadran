// Package vynkapp, Vynk'i mağazadan bu bilgisayara kurar, günceller ve
// kaldırır (K-207).
//
// Program %LOCALAPPDATA%\Programs\Vynk\<sürüm> altındadır, kasa ayrı durur;
// buradaki hiçbir işlem kasanın dizinine yazmaz ve onu silmez.
package vynkapp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/erkanrzgc/kadran/internal/toolrun"
	"github.com/erkanrzgc/kadran/internal/vynk"
)

// Dönen hatalar; arayüz çevirisini bunlara göre seçer.
var (
	ErrBusy        = errors.New("Vynk is already being installed, updated or removed") //nolint:staticcheck // ürün adı
	ErrUnsupported = errors.New("Vynk can be installed here only on 64-bit Windows")   //nolint:staticcheck // ürün adı
	ErrInstalled   = errors.New("Vynk is already installed on this computer")          //nolint:staticcheck // ürün adı
	ErrRolledBack  = errors.New("the new Vynk did not start; the old version is back") //nolint:staticcheck // ürün adı
	ErrInUse       = errors.New("Vynk could not be stopped; close it and try again")   //nolint:staticcheck // ürün adı
	ErrDisk        = errors.New("Vynk could not be written to this computer")          //nolint:staticcheck // ürün adı
	ErrNotManaged  = errors.New("this Vynk was not installed by Kadran")
)

// Status, mağaza kartının gösterdiği durum.
type Status struct {
	State vynk.State `json:"state"`
	// Managed: Kadran kurdu. Değilse PATH'teki, kullanıcının kendi kopyasıdır.
	Managed bool   `json:"managed"`
	Version string `json:"version,omitempty"`
	// Available: kurulabilecek ya da güncellenebilecek sürüm; yoksa boş.
	Available string `json:"available,omitempty"`
	// Data: kasanın dizini; yalnız Kadran'ın kurduğu kopyada.
	Data string `json:"data,omitempty"`
	Busy bool   `json:"busy"`
}

// control, kurulu Vynk'i çalıştıran parça; testler sahtesini koyar.
type control interface {
	State(ctx context.Context) vynk.State
	Open(ctx context.Context) error
	Stop(ctx context.Context) error
	OnPath() bool
	// Check, dizindeki kopyanın çalıştığını ve sürümünü doğrular.
	Check(ctx context.Context, command, version string) error
}

// App, bu bilgisayardaki kurulum.
type App struct {
	root, data string
	pkg        Package
	ctl        control
	mu         sync.Mutex
}

// New, bu kullanıcının kurulumunu yönetir.
func New() *App {
	root := vynk.ManagedRoot()
	if runtime.GOARCH != "amd64" {
		root = ""
	}
	return &App{root: root, data: vynk.ManagedData(), pkg: Pinned, ctl: realControl{}}
}

// Status, kurulu Vynk'i ve bu Kadran'ın kurabileceği sürümü söyler.
func (a *App) Status(ctx context.Context) Status {
	busy := !a.mu.TryLock()
	if !busy {
		defer a.mu.Unlock()
	}
	s := Status{Busy: busy, Version: vynk.Current(a.root)}
	if !busy {
		s.State = a.ctl.State(ctx)
	} else {
		s.State = vynk.StateUnknown
	}
	if s.Version != "" {
		s.Managed, s.Data = true, a.data
		if older(s.Version, a.pkg.Version) {
			s.Available = a.pkg.Version
		}
		return s
	}
	if a.root != "" && !a.ctl.OnPath() {
		s.Available = a.pkg.Version
	}
	return s
}

// Install, sabit paketi indirip kurar. Kullanıcının kendi Vynk'i varsa
// kurmaz: ikinci kopya ikinci bir kasa demektir.
func (a *App) Install(ctx context.Context) error {
	if !a.mu.TryLock() {
		return ErrBusy
	}
	defer a.mu.Unlock()
	switch {
	case a.root == "":
		return ErrUnsupported
	case vynk.Current(a.root) != "" || a.ctl.OnPath():
		return ErrInstalled
	}
	if err := a.place(ctx); err != nil {
		return err
	}
	return disk(vynk.SetCurrent(a.root, a.pkg.Version))
}

// Update, yeni sürümü eskisinin yanına kurup ona geçer. Çalışan Vynk yeniden
// başlatılır; yenisi açılmazsa eskisi geri gelir.
func (a *App) Update(ctx context.Context) error {
	if !a.mu.TryLock() {
		return ErrBusy
	}
	defer a.mu.Unlock()
	old := vynk.Current(a.root)
	if old == "" {
		return ErrNotManaged
	}
	if !older(old, a.pkg.Version) {
		return ErrInstalled
	}
	if err := a.place(ctx); err != nil {
		return err
	}
	running, err := a.stop(ctx)
	if err != nil {
		return err
	}
	if err := vynk.SetCurrent(a.root, a.pkg.Version); err != nil {
		if running {
			_ = a.ctl.Open(ctx)
		}
		return ErrDisk
	}
	if running && a.ctl.Open(ctx) != nil {
		_ = a.ctl.Stop(ctx)
		if vynk.SetCurrent(a.root, old) != nil || a.ctl.Open(ctx) != nil {
			return ErrDisk
		}
		return ErrRolledBack
	}
	a.sweep(a.pkg.Version)
	return nil
}

// Remove, programı siler. Kasa olduğu yerde kalır: yeniden kurulan Vynk onu
// bulur.
func (a *App) Remove(ctx context.Context) error {
	if !a.mu.TryLock() {
		return ErrBusy
	}
	defer a.mu.Unlock()
	if vynk.Current(a.root) == "" {
		return ErrNotManaged
	}
	if _, err := a.stop(ctx); err != nil {
		return err
	}
	if err := vynk.SetCurrent(a.root, ""); err != nil {
		return ErrDisk
	}
	a.sweep("")
	_ = os.Remove(a.root) // yalnız boşsa silinir
	return nil
}

// stop, Vynk'i kapatır; önceden çalıştığını döner. Durumunu söylemeyen de
// kapatılır: çalışan programın dosyaları değiştirilemez.
func (a *App) stop(ctx context.Context) (bool, error) {
	before := a.ctl.State(ctx)
	if before == vynk.StateStopped {
		return false, nil
	}
	if a.ctl.Stop(ctx) != nil || a.ctl.State(ctx) == vynk.StateRunning {
		return false, ErrInUse
	}
	return before == vynk.StateRunning, nil
}

// place, paketi indirir, açar, çalıştığını görür ve sürüm dizinine koyar.
// Hiçbir adımı kullanılan sürümü değiştirmez.
func (a *App) place(ctx context.Context) error {
	if err := os.MkdirAll(a.root, 0o700); err != nil {
		return ErrDisk
	}
	a.sweep(vynk.Current(a.root))
	file, err := os.CreateTemp(a.root, tempPrefix+"*.zip")
	if err != nil {
		return ErrDisk
	}
	defer os.Remove(file.Name())
	err = download(ctx, a.pkg, file)
	if closeErr := file.Close(); err == nil && closeErr != nil {
		err = ErrDisk
	}
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(a.root, tempPrefix)
	if err != nil {
		return ErrDisk
	}
	defer os.RemoveAll(dir)
	if err := unpack(file.Name(), dir); err != nil {
		return disk(err)
	}
	if err := a.ctl.Check(ctx, filepath.Join(dir, "vynk.cmd"), a.pkg.Version); err != nil {
		return ErrPackage
	}
	return disk(retry(func() error { return os.Rename(dir, filepath.Join(a.root, a.pkg.Version)) }))
}

// tempPrefix, yarım kalabilecek indirme ve açma adları.
const tempPrefix = ".new-"

// sweep, keep dışındaki sürümleri ve yarım kalmış kurulumları siler. Başka
// ada dokunmaz. Silinemeyen (hâlâ açık) dosya sonraki kuruluma kalır.
func (a *App) sweep(keep string) {
	entries, err := os.ReadDir(a.root)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if name == keep || !strings.HasPrefix(name, tempPrefix) && !vynk.VersionPattern.MatchString(name) {
			continue
		}
		_ = retry(func() error { return os.RemoveAll(filepath.Join(a.root, name)) })
	}
}

// retry, yeni yazılmış dosyayı kısa süre açık tutan virüs taramasını bekler.
func retry(f func() error) error {
	var err error
	for range 20 {
		if err = f(); err == nil {
			return nil
		}
		time.Sleep(retryWait)
	}
	return err
}

var retryWait = 150 * time.Millisecond

// disk, bilinmeyen dosya hatasını ErrDisk yapar: metni yerel yol taşır.
func disk(err error) error {
	if err == nil || errors.Is(err, ErrPackage) {
		return err
	}
	return ErrDisk
}

// older, a sürümü b'den eski mi? İkisi de VersionPattern'e uyar.
func older(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(x), len(y)) {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m < n
		}
	}
	return false
}

type realControl struct{}

func (realControl) State(ctx context.Context) vynk.State { return vynk.CurrentState(ctx) }
func (realControl) Open(ctx context.Context) error       { return vynk.Open(ctx) }
func (realControl) Stop(ctx context.Context) error       { return vynk.Stop(ctx) }
func (realControl) OnPath() bool                         { return vynk.OnPath() }

func (realControl) Check(ctx context.Context, command, version string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	res := toolrun.RunInput(ctx, command, vynk.ManagedEnv(), nil, "version")
	if res.Err != nil || strings.TrimSpace(string(res.Out)) != "vynk "+version {
		return ErrPackage
	}
	return nil
}
