package console

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync"

	"github.com/erkanrzgc/kadran/internal/vynk"
)

// ── Karttaki değerlerin kayıtları (K-207) ────────────────────────────
//
// Kart açıkken değerlerin parola yöneticisine gidecek hâli burada, bellekte
// durur. Arayüz kaydı görmez ve göndermez: yalnız hangi çalışmanınkinin
// kaydedileceğini söyler.

// Kaydetme hataları.
var (
	ErrNoSecret   = errors.New("there is nothing left to save: the card was closed")
	ErrSecretBusy = errors.New("this is already being saved: answer the request in Vynk")
)

// secretBox, son kartın kayıtları. Kart aynı anda bir tanedir.
type secretBox struct {
	mu      sync.Mutex
	run     string
	seen    []vynk.Record // karta giden her kayıt
	pending []vynk.Record // Vynk'e henüz yazılmamış olanlar
	stop    context.CancelFunc
}

func sameRecord(a, b vynk.Record) bool {
	return a.Type == b.Type && a.Title == b.Title && a.App == b.App && a.Server == b.Server && maps.Equal(a.Fields, b.Fields)
}

// add, kaydı ekler; aynı değer karta zaten gittiyse false. Kurulum parolayı
// hem başta hem sonda yazar.
func (b *secretBox) add(run string, rec vynk.Record) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.run != run {
		b.clear()
		b.run = run
	}
	for _, old := range b.seen {
		if sameRecord(old, rec) {
			return false
		}
	}
	b.seen, b.pending = append(b.seen, rec), append(b.pending, rec)
	return true
}

func (b *secretBox) clear() {
	if b.stop != nil {
		b.stop()
	}
	b.run, b.seen, b.pending, b.stop = "", nil, nil, nil
}

// drop, çalışmanın kayıtlarını siler ve süren kaydetmeyi durdurur. run boşsa
// hangisi olduğuna bakılmaz.
func (b *secretBox) drop(run string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if run == "" || b.run == run {
		b.clear()
	}
}

// save, bekleyen kayıtları sırayla create'e verir. Yazılan kayıt listeden
// çıkar: hatadan sonraki deneme onu ikinci kez açmaz.
func (b *secretBox) save(run string, create func(context.Context, vynk.Record) error) error {
	b.mu.Lock()
	if run == "" || b.run != run {
		b.mu.Unlock()
		return ErrNoSecret
	}
	if b.stop != nil {
		b.mu.Unlock()
		return ErrSecretBusy
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.stop = cancel
	b.mu.Unlock()
	defer cancel()
	for {
		b.mu.Lock()
		if ctx.Err() != nil { // kart kapandı; b artık başka bir çalışmanın olabilir
			b.mu.Unlock()
			return ErrNoSecret
		}
		if len(b.pending) == 0 {
			b.stop = nil
			b.mu.Unlock()
			return nil
		}
		next := b.pending[0]
		b.mu.Unlock()
		err := create(ctx, next)
		b.mu.Lock()
		if ctx.Err() != nil {
			b.mu.Unlock()
			return ErrNoSecret
		}
		if err != nil {
			b.stop = nil
			b.mu.Unlock()
			return err
		}
		b.pending = b.pending[1:]
		b.mu.Unlock()
	}
}

// SaveSecret, çalışmanın karttaki değerlerini create ile kaydeder.
func (r *Runner) SaveSecret(runID string, create func(context.Context, vynk.Record) error) error {
	return r.secrets.save(runID, create)
}

// DropSecret, kart kapanınca çalışmanın kayıtlarını siler.
func (r *Runner) DropSecret(runID string) {
	if runID != "" {
		r.secrets.drop(runID)
	}
}

// revealHook, cli.Env.Reveal: metni karta, kaydı kutuya verir.
func (r *Runner) revealHook(rs *runState, server string, w *secretWriter) func(string, vynk.Record) {
	return func(text string, rec vynk.Record) {
		rec.Server = server
		if !r.secrets.add(rs.id, rec) {
			return
		}
		w.keep(cardHeading(rec) + strings.TrimLeft(text, "\n"))
	}
}

// cardHeading, kartın yalnız başına anlaşılması için kaydın ne olduğunu yazar.
func cardHeading(rec vynk.Record) string {
	heading := rec.Title
	if url := rec.Fields["url"]; url != "" {
		heading += "\n  Address  : " + url
	}
	return heading + "\n"
}
