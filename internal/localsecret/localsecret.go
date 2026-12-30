// Package localsecret, kullanıcının bilgisayarında duran anahtarları saklar.
//
// Oturum jetonlarından (internal/client) ayrı: onlar yalnız kendi SSH
// anahtarının bağlantısında geçer, buradakiler ise eline geçen herkeste.
// Windows'ta DPAPI ile mühürlenir (yalnız aynı Windows hesabı açar), öteki
// sistemlerde yalnız sahibinin okuduğu dosyadır.
package localsecret

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// maxSize, saklanan bir değerin en uzun hâli.
const maxSize = 4 << 10

var namePat = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// Store, değerlerin tutulduğu dizindir.
type Store struct {
	Dir string
}

// Default, kullanıcının yapılandırma dizinindeki kadran/secrets'ı döner.
func Default() (Store, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return Store{}, fmt.Errorf("could not find the user config directory: %w", err)
	}
	return Store{Dir: filepath.Join(base, "kadran", "secrets")}, nil
}

func (s Store) path(name string) (string, error) {
	if s.Dir == "" || !namePat.MatchString(name) {
		return "", fmt.Errorf("invalid secret name (%q)", name)
	}
	return filepath.Join(s.Dir, name), nil
}

// Load, değeri okur; hiç kaydedilmemişse ok false. Açılamayan dosya hatadır:
// "bağlı değil" demek kullanıcıyı yanıltırdı.
func (s Store) Load(name string) (value []byte, ok bool, err error) {
	p, err := s.path(name)
	if err != nil {
		return nil, false, err
	}
	sealed, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("could not read %s: %w", p, err)
	}
	value, err = Unprotect(sealed)
	if err != nil {
		return nil, false, fmt.Errorf("could not open %s (was it saved by another user of this computer?): %w", p, err)
	}
	return value, true, nil
}

// Save, değeri mühürleyip yazar; yarım kalan yazma eskisini bozmaz.
func (s Store) Save(name string, value []byte) error {
	p, err := s.path(name)
	if err != nil {
		return err
	}
	if len(value) == 0 || len(value) > maxSize {
		return fmt.Errorf("the value must be 1 to %d bytes", maxSize)
	}
	sealed, err := Protect(value)
	if err != nil {
		return fmt.Errorf("could not encrypt the value: %w", err)
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("could not create %s: %w", s.Dir, err)
	}
	// CreateTemp dosyayı 0600 açar.
	tmp, err := os.CreateTemp(s.Dir, ".secret-*")
	if err != nil {
		return fmt.Errorf("could not create a temporary file: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	if _, err := tmp.Write(sealed); err != nil {
		return fmt.Errorf("could not write %s: %w", p, err)
	}
	if err := errors.Join(tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("could not write %s: %w", p, err)
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		return fmt.Errorf("could not save %s: %w", p, err)
	}
	return nil
}

// Delete, değeri siler; olmayanı silmek hata değildir.
func (s Store) Delete(name string) error {
	p, err := s.path(name)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("could not delete %s: %w", p, err)
	}
	return nil
}
