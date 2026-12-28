// Package fleet, son başarılı okumaları sunucu başına ayrı tutar.
package fleet

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type cipherFunc = func([]byte) ([]byte, error)
type Store struct {
	mu         sync.Mutex
	path       string
	seal, open cipherFunc
}

// New, dir içindeki dosyayı işletim sisteminin şifrelemesiyle açar. Şifreleme
// yoksa (Windows dışında) hiçbir şey saklanmaz.
func New(dir string) *Store {
	if dir == "" {
		return &Store{}
	}
	return NewWith(dir, platform)
}

// NewWith, şifrelemesi verilen depo.
func NewWith(dir string, cipher func() (seal, open func([]byte) ([]byte, error))) *Store {
	s := &Store{path: filepath.Join(dir, "fleet.json")}
	s.seal, s.open = cipher()
	return s
}

// errInvalid: dosya okundu ama içeriği kullanılamaz. Okuyan yok sayar, yazan
// baştan başlar; yoksa bozuk bir dosya saklamayı kalıcı olarak durdururdu.
var errInvalid = errors.New("invalid fleet data")

type disk struct {
	Version int                 `json:"version"`
	Servers map[string]Snapshot `json:"servers"`
}

func key(t string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(t))) }

func (s *Store) load(now time.Time) (disk, bool, error) {
	empty := disk{1, map[string]Snapshot{}}
	b, e := os.ReadFile(s.path)
	if errors.Is(e, os.ErrNotExist) {
		return empty, false, nil
	}
	if e != nil {
		return empty, false, e
	}
	b, e = s.open(b)
	if e != nil {
		return empty, false, errInvalid
	}
	var d disk
	if json.Unmarshal(b, &d) != nil || d.Version != 1 || d.Servers == nil {
		return empty, false, errInvalid
	}
	// Yazıcının üretmediği alan, yinelenen anahtar veya eksik değer kabul edilmez.
	canonical, e := json.Marshal(d)
	if e != nil || !bytes.Equal(b, canonical) {
		return empty, false, errInvalid
	}
	dirty := false
	cutoff := now.Add(-30 * 24 * time.Hour)
	for k, v := range d.Servers {
		if len(k) != 64 || !hexKey(k) || !v.valid(now) {
			return disk{1, map[string]Snapshot{}}, false, errInvalid
		}
		if v.Apps != nil && v.Apps.Seen.Before(cutoff) {
			v.Apps = nil
			dirty = true
		}
		if v.Databases != nil && v.Databases.Seen.Before(cutoff) {
			v.Databases = nil
			dirty = true
		}
		if v.Alarms != nil && v.Alarms.Seen.Before(cutoff) {
			v.Alarms = nil
			dirty = true
		}
		if v == (Snapshot{}) {
			delete(d.Servers, k)
			dirty = true
		} else {
			d.Servers[k] = v
		}
	}
	return d, dirty, nil
}

func hexKey(k string) bool {
	for _, c := range k {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func remove(path string) error {
	e := os.Remove(path)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	return e
}

func (s *Store) write(d disk) error {
	if len(d.Servers) == 0 {
		return remove(s.path)
	}
	b, e := json.Marshal(d)
	if e != nil {
		return e
	}
	b, e = s.seal(b)
	if e != nil {
		return e
	}
	dir := filepath.Dir(s.path)
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, "fleet-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), s.path)
}

func (s *Store) enabled() bool {
	if s.seal == nil {
		return false
	}
	_, e := os.Stat(s.path + ".off")
	return errors.Is(e, os.ErrNotExist)
}

func (s *Store) Enabled() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.enabled() }

func (s *Store) Enable(on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seal == nil {
		return nil
	}
	if on {
		return remove(s.path + ".off")
	}
	if e := os.MkdirAll(filepath.Dir(s.path), 0700); e != nil {
		return e
	}
	if e := os.WriteFile(s.path+".off", nil, 0600); e != nil {
		return e
	}
	return remove(s.path)
}

func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seal == nil {
		return nil
	}
	return remove(s.path)
}

func (s *Store) Read(target string) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled() {
		return Snapshot{}
	}
	d, dirty, e := s.load(time.Now())
	if e != nil {
		return Snapshot{}
	}
	if dirty {
		_ = s.write(d)
	}
	return d.Servers[key(target)]
}

func (s *Store) Save(target, method string, value any, listed func() bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled() {
		return nil
	}
	b, e := json.Marshal(value)
	if e != nil {
		return e
	}
	now := time.Now().UTC()
	d, _, e := s.load(now)
	if e != nil && !errors.Is(e, errInvalid) {
		return e
	}
	k := key(target)
	v := d.Servers[k]
	if !v.project(method, b, now) || !listed() {
		return nil
	}
	d.Servers[k] = v
	return s.write(d)
}

func (s *Store) Remove(target string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled() {
		return nil
	}
	d, _, e := s.load(time.Now())
	if e != nil && !errors.Is(e, errInvalid) {
		return e
	}
	delete(d.Servers, key(target))
	return s.write(d)
}
