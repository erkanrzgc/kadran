// Package agents, MCP ile bağlanan yardımcının bir sunucuda neyi yapabildiğini
// ve ne yaptığını bu bilgisayarda tutar (K-208).
//
// İzni masaüstünün Agents sayfası yazar, `kadran mcp` her çağrıda yeniden okur.
// Bu bir MCP sınırıdır, kum havuzu değil: bu bilgisayarda komut çalıştırabilen
// bir yardımcı `kadran deploy`ı doğrudan çağırabilir ya da bu dosyayı değiştirebilir.
package agents

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/client"
)

const (
	fileVersion = 1
	maxPolicy   = 64 << 10
	maxApps     = 200
)

// Action, izne bağlı işin türü.
type Action string

// İzne bağlı işler. Silme, geri yükleme ve gizli değer okuma burada yoktur:
// onlara izin verilemez.
const (
	Read     Action = "read"
	Deploy   Action = "deploy"
	Rollback Action = "rollback"
	Backup   Action = "backup"
)

// Dosya okunamadığında dönen hatalar; ikisinde de hiçbir şeye izin yoktur.
var (
	ErrDamaged = errors.New("the agent permissions file is damaged")
	ErrNewer   = errors.New("the agent permissions file was written by a newer Kadran")
)

// Permissions, bir sunucuda yardımcıya verilen izinler.
type Permissions struct {
	Read     bool `json:"read"`
	Deploy   bool `json:"deploy"`
	Rollback bool `json:"rollback"`
	Backup   bool `json:"backup"`
	// Apps: Deploy ve Rollback yalnız bu uygulamalarda geçer; boşsa hiçbirinde.
	Apps []string `json:"apps"`
}

// Allows, iş yapılabiliyorsa nil döner; hata yardımcıya gösterilir.
func (p Permissions) Allows(action Action, app string) error {
	allowed := map[Action]bool{Read: p.Read, Deploy: p.Deploy, Rollback: p.Rollback, Backup: p.Backup}[action]
	if !allowed {
		return fmt.Errorf("the user has not allowed agents to do this (%s) on this server", action)
	}
	if (action == Deploy || action == Rollback) && !slices.Contains(p.Apps, app) {
		return fmt.Errorf("the user has not allowed agents to %s this app", action)
	}
	return nil
}

// appPattern, sunucunun uygulama adı kuralı.
var appPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

func (p Permissions) valid() bool {
	return len(p.Apps) <= maxApps && !slices.ContainsFunc(p.Apps, func(app string) bool { return !appPattern.MatchString(app) })
}

// Store, dosyaların dizinidir; sunucu başına bir izin, bir iş kaydı.
type Store struct {
	Dir string
}

// Default, kullanıcının yapılandırma dizinindeki kadran/agents.
func Default() (Store, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return Store{}, fmt.Errorf("could not find the user config directory: %w", err)
	}
	return Store{Dir: filepath.Join(base, "kadran", "agents")}, nil
}

// canonical, aynı sunucunun farklı yazılışlarını birleştirir: yoksa `HOST` ya da
// `host:22` yazan bağlantı, kapatılmış izni değil dosyasız sunucununkini alırdı.
func canonical(target string) string {
	t, err := client.ParseTarget(target)
	if err != nil {
		return target
	}
	t.SSHHost = strings.TrimSuffix(strings.ToLower(t.SSHHost), ".")
	return t.String()
}

// file: hedef, dosya adına yazılamayan karakterler taşıyabildiği için özeti.
func (s Store) file(target, suffix string) string {
	sum := sha256.Sum256([]byte(canonical(target)))
	return filepath.Join(s.Dir, hex.EncodeToString(sum[:])[:16]+suffix)
}

func (s Store) policy(target string) string { return s.file(target, ".json") }

type policyFile struct {
	Version     int         `json:"version"`
	Target      string      `json:"target"`
	Permissions Permissions `json:"permissions"`
}

// Load, hedefli `kadran mcp`nin izinleri. Dosya yoksa yalnız okuma açıktır
// (K-195'in hâli); okunamayan dosyada hiçbir şey.
func (s Store) Load(target string) (Permissions, error) {
	p, saved, err := s.LoadSaved(target)
	if err == nil && !saved {
		p.Read = true
	}
	return p, err
}

// LoadSaved, yalnız kullanıcının kaydettiği izinler; kaydedilmemişse saved=false
// ve hiçbir şeye izin yok (K-222).
func (s Store) LoadSaved(target string) (p Permissions, saved bool, err error) {
	raw, err := readFile(s.policy(target), maxPolicy)
	if errors.Is(err, fs.ErrNotExist) {
		return Permissions{}, false, nil
	}
	if err != nil {
		return Permissions{}, false, err
	}
	p, err = parsePolicy(raw, canonical(target))
	return p, err == nil, err
}

func parsePolicy(raw []byte, target string) (Permissions, error) {
	var head struct {
		Version int `json:"version"`
	}
	if len(raw) > maxPolicy || json.Unmarshal(raw, &head) != nil || head.Version < 1 {
		return Permissions{}, ErrDamaged
	}
	if head.Version > fileVersion {
		return Permissions{}, ErrNewer
	}
	// Bilinmeyen alan, elle yazılmış yanlış bir izin adı olabilir.
	var body policyFile
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || body.Target != target || !body.Permissions.valid() {
		return Permissions{}, ErrDamaged
	}
	return body.Permissions, nil
}

// Save, izinleri yazar. Bozuk dosyanın yerine geçer, yeni sürümünküne dokunmaz.
func (s Store) Save(target string, p Permissions) error {
	if !p.valid() {
		return errors.New("the app list is not valid")
	}
	if _, err := s.Load(target); err != nil && !errors.Is(err, ErrDamaged) {
		return err
	}
	apps := slices.Clone(p.Apps)
	slices.Sort(apps)
	p.Apps = append([]string{}, slices.Compact(apps)...)
	raw, err := json.MarshalIndent(policyFile{Version: fileVersion, Target: canonical(target), Permissions: p}, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(s.Dir, s.policy(target), append(raw, '\n'))
}

// writeFile, aynı dizindeki geçici dosyayı yerine taşır: okuyan yarım dosya görmez.
func writeFile(dir, path string, data []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("could not create the agents folder: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".agents-*")
	if err != nil {
		return fmt.Errorf("could not write the agent permissions: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("could not write the agent permissions: %w", err)
	}
	if err := retry(func() error { return os.Rename(tmp.Name(), path) }); err != nil {
		return fmt.Errorf("could not write the agent permissions: %w", err)
	}
	return nil
}

// readFile, en çok limit+1 bayt okur; fazlasını çağıran reddeder.
func readFile(path string, limit int64) ([]byte, error) {
	var raw []byte
	err := retry(func() error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		raw, err = io.ReadAll(io.LimitReader(f, limit+1))
		return err
	})
	return raw, err
}

// retry: Windows'ta öteki süreç dosyayı o an okuyor ya da taşıyorsa açma ve
// taşıma düşebilir (K-162). Olmayan dosya beklenmez.
func retry(work func() error) error {
	var err error
	for i := range 10 {
		if err = work(); err == nil || errors.Is(err, fs.ErrNotExist) {
			return err
		}
		time.Sleep(time.Duration(i+1) * 10 * time.Millisecond)
	}
	return err
}
