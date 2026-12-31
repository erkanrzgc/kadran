package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/erkanrzgc/kadran/desktop/internal/appearance"
	"github.com/erkanrzgc/kadran/desktop/internal/redact"
)

// Ayarları dışa ve içe aktarma (K-223). Dosyada yalnız sunucu adları, adresleri
// ve görünüm ayarları var. Oturum, anahtar, kod, yönetici hedefi ve ajan izni
// girmez: dosya başka bir bilgisayara taşınmak için var.

const (
	transferName    = "kadran-settings.json"
	transferKind    = "kadran-settings"
	transferVersion = 1
	// maxTransfer, okunacak dosyanın en büyük boyu.
	maxTransfer = 256 << 10
)

type transferServer struct {
	Name     string `json:"name"`
	Target   string `json:"target"`
	Provider string `json:"provider,omitempty"`
}

type transferFile struct {
	Kind       string           `json:"kind"`
	Version    int              `json:"version"`
	Servers    []transferServer `json:"servers"`
	Appearance json.RawMessage  `json:"appearance,omitempty"`
}

// SkippedServer, dosyadan alınamayan kayıt ve sebebi.
type SkippedServer struct {
	Target string `json:"target"`
	Reason string `json:"reason"`
}

// ImportPreview, dosyanın yapacağı değişiklik; onaydan önce gösterilir.
type ImportPreview struct {
	Cancelled bool `json:"cancelled"`
	// Added, eklenecek sunucular; adı çakışan kayıt burada yeni adıyla durur.
	Added []Profile `json:"added"`
	// Known, adresi zaten kayıtlı olan sunucu sayısı; bunlara dokunulmaz.
	Known      int             `json:"known"`
	Skipped    []SkippedServer `json:"skipped"`
	Appearance bool            `json:"appearance"`
}

// ImportResult, uygulanan içe aktarmanın sonucu.
type ImportResult struct {
	Servers    []Profile              `json:"servers"`
	Appearance *appearance.Appearance `json:"appearance"`
}

type transferPage struct {
	sync.Mutex
	pending *transferFile
}

// ExportSettings, kaydedilecek yeri sorar ve dosyayı yazar; false: vazgeçildi.
func (b *Bridge) ExportSettings() (bool, error) {
	profiles, err := b.ListServers()
	if err != nil {
		return false, err
	}
	look, err := json.Marshal(b.deps.Settings.Load(b.warn))
	if err != nil {
		return false, errors.New("could not encode the settings")
	}
	list := make([]transferServer, 0, len(profiles))
	for _, p := range profiles {
		list = append(list, transferServer{Name: p.Name, Target: p.Target, Provider: p.Provider})
	}
	body, err := json.MarshalIndent(transferFile{Kind: transferKind, Version: transferVersion, Servers: list, Appearance: look}, "", "  ")
	if err != nil {
		return false, errors.New("could not encode the settings")
	}
	saved, err := b.deps.Host.SaveFile(transferName, append(body, '\n'))
	if err != nil {
		return false, errors.New(redact.Error(err))
	}
	return saved, nil
}

// ReadSettingsFile, dosyayı sorar, doğrular ve ne değişeceğini döner. Hiçbir
// şeyi değiştirmez: değişikliği ImportSettings yapar.
func (b *Bridge) ReadSettingsFile() (ImportPreview, error) {
	b.transfer.Lock()
	defer b.transfer.Unlock()
	b.transfer.pending = nil
	raw, err := b.deps.Host.OpenFile(maxTransfer)
	if err != nil {
		return ImportPreview{}, errors.New(redact.Error(err))
	}
	if raw == nil {
		return ImportPreview{Cancelled: true, Added: []Profile{}, Skipped: []SkippedServer{}}, nil
	}
	file, err := parseTransfer(raw)
	if err != nil {
		return ImportPreview{}, err
	}
	before, err := b.ListServers()
	if err != nil {
		return ImportPreview{}, err
	}
	after, skipped, err := b.importServers(file, true)
	if err != nil {
		return ImportPreview{}, err
	}
	if len(after) < len(before) {
		return ImportPreview{}, errors.New("the server list changed, try again")
	}
	added := after[len(before):]
	b.transfer.pending = file
	return ImportPreview{Added: added, Known: len(file.Servers) - len(added) - len(skipped), Skipped: skipped, Appearance: file.Appearance != nil}, nil
}

// ImportSettings, son okunan dosyayı uygular. Dosyanın içeriği arayüzden
// alınmaz: gösterilenle uygulanan aynı kalır.
func (b *Bridge) ImportSettings(withAppearance bool) (ImportResult, error) {
	b.transfer.Lock()
	defer b.transfer.Unlock()
	file := b.transfer.pending
	if file == nil {
		return ImportResult{}, errors.New("choose the file again")
	}
	list, _, err := b.importServers(file, false)
	if err != nil {
		return ImportResult{}, err
	}
	b.transfer.pending = nil
	result := ImportResult{Servers: list}
	if !withAppearance || file.Appearance == nil {
		return result, nil
	}
	saved, err := b.SaveAppearance(file.Appearance)
	if err != nil {
		return ImportResult{}, err
	}
	result.Appearance = &saved
	return result, nil
}

func parseTransfer(raw []byte) (*transferFile, error) {
	var file transferFile
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&file); err != nil || file.Kind != transferKind {
		return nil, errors.New("this is not a Kadran settings file")
	}
	if file.Version != transferVersion {
		return nil, errors.New("this file was written by a newer Kadran, update this app first")
	}
	if string(file.Appearance) == "null" {
		file.Appearance = nil
	}
	return &file, nil
}

// importServers, kayıtları tek tek doğrulayan servers.import'u çağırır; preview
// listeyi yazmaz. Var olan kaydın adı ve adresi değişmez.
func (b *Bridge) importServers(file *transferFile, preview bool) ([]Profile, []SkippedServer, error) {
	list := file.Servers
	if list == nil {
		list = []transferServer{}
	}
	raw, err := b.dispatch("servers.import", map[string]any{"profiles": list, "preview": preview})
	if err != nil {
		return nil, nil, err
	}
	profiles, err := toProfiles(raw)
	if err != nil {
		return nil, nil, err
	}
	body, err := json.Marshal(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid server list: %w", err)
	}
	var out struct {
		Skipped []SkippedServer `json:"skipped"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, nil, errors.New("invalid server list")
	}
	skipped := make([]SkippedServer, 0, len(out.Skipped))
	for _, s := range out.Skipped {
		skipped = append(skipped, SkippedServer{Target: redact.Text(s.Target, ""), Reason: redact.Text(s.Reason, "")})
	}
	return profiles, skipped, nil
}
