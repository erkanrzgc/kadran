// refresh, mağazadaki tariflerin imajlarını tazeler (K-225).
//
//	go run ./internal/catalog/refresh images                      sabitlenen her imaj kayıt deposunda duruyor mu
//	go run ./internal/catalog/refresh find   <güncellemeler>      etiketi yeni bir imajı gösteren tarifler
//	go run ./internal/catalog/refresh try    <güncellemeler> <sonuçlar> [pay/payda | ad …]
//	go run ./internal/catalog/refresh apply  <güncellemeler> <özet.md> <sonuçlar> …
//
// try Linux'ta root ve docker ister. apply yalnız denemesi geçen tarifleri
// değiştirir. Deponun kökünden çalıştırılır; hiçbir adım git'e yazmaz.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/erkanrzgc/kadran/internal/catalog"
)

const (
	// Aynı anda sorulan imaj ve denenen tarif sayısı.
	askAtOnce   = 8
	askAttempts = 3
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "refresh:", err)
		os.Exit(1) //nolint:gocritic // stop yalnız sinyali bırakır
	}
}

func run(ctx context.Context, args []string) error {
	switch {
	case len(args) == 1 && args[0] == "images":
		return checkImages(ctx, newRegistry(), recipes())
	case len(args) == 2 && args[0] == "find":
		updates, err := find(ctx, newRegistry(), recipes())
		return errors.Join(save(args[1], updates), err)
	case len(args) >= 3 && args[0] == "try":
		var updates []Update
		if err := load(args[1], &updates); err != nil {
			return err
		}
		chosen, err := choose(updates, args[3:])
		if err != nil {
			return err
		}
		results := []Result{}
		for _, u := range chosen {
			r := try(ctx, ".", u)
			fmt.Printf("%s %s (%d s) %s\n", map[bool]string{true: "ok  ", false: "FAIL"}[r.OK], u.ID, r.Seconds, r.Note)
			results = append(results, r)
			// Yarıda kesilen iş, bittiği yere kadarını bırakır.
			if err := save(args[2], results); err != nil {
				return err
			}
		}
		return save(args[2], results)
	case len(args) >= 4 && args[0] == "apply":
		var updates []Update
		if err := load(args[1], &updates); err != nil {
			return err
		}
		var results []Result
		for _, path := range args[3:] {
			var part []Result
			if err := load(path, &part); err != nil {
				return err
			}
			results = append(results, part...)
		}
		results, err := trusted(updates, results)
		if err != nil {
			return err
		}
		return apply(".", args[2], results)
	}
	return errors.New("usage: refresh images | find <updates> | try <updates> <results> [share/shares | id …] | apply <updates> <summary> <results> …")
}

func load(path string, into any) error {
	raw, err := os.ReadFile(path) //nolint:gosec // adı işi başlatan verir
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

func save(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644) //nolint:gosec // gizli değil
}

// choose, "2/8" için sekiz paydan ikincisini, adlar için o tarifleri seçer.
func choose(updates []Update, args []string) ([]Update, error) {
	if len(args) == 0 {
		return updates, nil
	}
	if share, shares, ok := strings.Cut(args[0], "/"); ok && !strings.HasPrefix(args[0], "services/") {
		n, err := strconv.Atoi(share)
		of, err2 := strconv.Atoi(shares)
		if err != nil || err2 != nil || n < 1 || n > of || len(args) > 1 {
			return nil, fmt.Errorf("%q is not a share such as 2/8", args[0])
		}
		var out []Update
		for i := n - 1; i < len(updates); i += of {
			out = append(out, updates[i])
		}
		return out, nil
	}
	var out []Update
	for _, id := range args {
		i := slices.IndexFunc(updates, func(u Update) bool { return u.ID == id })
		if i < 0 {
			return nil, fmt.Errorf("%s has no update", id)
		}
		out = append(out, updates[i])
	}
	return out, nil
}

// again, geçici ağ hatasında yeniden sorar; silinmiş imaj hemen döner.
func again[T any](ctx context.Context, ask func() (T, error)) (T, error) {
	var value T
	var err error
	for attempt := range askAttempts {
		if value, err = ask(); err == nil || errors.Is(err, errGone) {
			return value, err
		}
		select {
		case <-ctx.Done():
			return value, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 2 * time.Second):
		}
	}
	return value, err
}

// each, işleri sınırlı sayıda yan yana koşar ve hataları sırasıyla birleştirir.
func each[T any](items []T, work func(int, T) error) error {
	errs := make([]error, len(items))
	slots := make(chan struct{}, askAtOnce)
	var group sync.WaitGroup
	for i, item := range items {
		group.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			errs[i] = work(i, item)
		})
	}
	group.Wait()
	return errors.Join(errs...)
}

// checkImages, silinmiş bir imajı adıyla söyler. Aynı imaj bir kez sorulur.
func checkImages(ctx context.Context, r *registry, apps []catalog.App) error {
	users := map[string][]string{}
	var all []pinned
	for _, app := range apps {
		for _, p := range images(app) {
			key := p.image + p.pin.Digest
			if users[key] == nil {
				all = append(all, p)
			}
			users[key] = append(users[key], app.ID)
		}
	}
	err := each(all, func(_ int, p pinned) error {
		_, err := again(ctx, func() (string, error) { return r.digest(ctx, p.image, p.pin.Digest) })
		if err != nil {
			return fmt.Errorf("%s: %s@%s: %w", strings.Join(users[p.image+p.pin.Digest], ", "), p.image, p.pin.Digest, err)
		}
		return nil
	})
	fmt.Printf("asked for %d images of %d recipes\n", len(all), len(apps))
	return err
}

// find, etiketi başka bir özete geçmiş imajları bulur. Sorulamayan imaj hata
// olarak döner ama ötekilerin bulunmasını engellemez.
func find(ctx context.Context, r *registry, apps []catalog.App) ([]Update, error) {
	found := make([]Update, len(apps))
	err := each(apps, func(i int, app catalog.App) error {
		u := Update{ID: app.ID}
		for _, p := range images(app) {
			change, err := again(ctx, func() (*Change, error) { return newer(ctx, r, p) })
			if err != nil {
				return fmt.Errorf("%s: %s: %w", app.ID, p.image, err)
			}
			if change != nil {
				u.Changes = append(u.Changes, *change)
			}
		}
		found[i] = u
		return nil
	})
	updates := slices.DeleteFunc(found, func(u Update) bool { return len(u.Changes) == 0 })
	fmt.Printf("%d of %d recipes have a newer image\n", len(updates), len(apps))
	return updates, err
}

func newer(ctx context.Context, r *registry, p pinned) (*Change, error) {
	digest, err := r.digest(ctx, p.image, "")
	if err != nil || digest == p.pin.Digest {
		return nil, err
	}
	fresh, err := r.inspect(ctx, p.image, digest)
	if err != nil {
		return nil, err
	}
	pin := fresh.pin
	for _, processor := range p.pin.Arch {
		if !slices.Contains(pin.Arch, processor) {
			return nil, fmt.Errorf("the new image has no %s version", processor)
		}
	}
	_, err = r.digest(ctx, p.image, p.pin.Digest)
	gone := errors.Is(err, errGone)
	if err != nil && !gone {
		return nil, err
	}
	change := &Change{Gone: gone, Image: p.image, Old: p.pin.Digest, OldVersion: p.pin.Version, Pin: pin, Download: fresh.size}
	if gone {
		return change, nil
	}
	old, err := r.inspect(ctx, p.image, p.pin.Digest)
	if err != nil {
		return nil, err
	}
	change.Download = grownBy(p.download, old.size, fresh.size)
	if pin.Version == "" {
		change.Pin.Version = sameVariable(old.env, fresh.env, p.pin.Version)
	}
	return change, nil
}

// grownBy: tarifteki boyut, Kadran'ın eklediği katmanları da sayar; onlar imajı
// kurmadan bilinmez. Bu yüzden yalnız taban imajın farkı eklenir.
func grownBy(listed, before, after uint64) uint64 {
	if listed+after <= before {
		return after
	}
	return listed + after - before
}

// sameVariable, etiketi olmayan imajın sürümünü eskisinin durduğu değişkenden
// okur (Joomla'da JOOMLA_VERSION); öyle bir değişken yoksa boş döner.
func sameVariable(before, after []string, version string) string {
	if version == "" {
		return ""
	}
	for _, entry := range before {
		name, value, _ := strings.Cut(entry, "=")
		if value != version {
			continue
		}
		for _, candidate := range after {
			if found, ok := strings.CutPrefix(candidate, name+"="); ok {
				return found
			}
		}
	}
	return ""
}
