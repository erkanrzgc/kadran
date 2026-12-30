package bridge

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/erkanrzgc/kadran/desktop/internal/guard"
	"github.com/erkanrzgc/kadran/desktop/internal/jsonv"
	"github.com/erkanrzgc/kadran/internal/vynk"
)

// ── Vynk'ten al (K-207) ───────────────────────────────────────────────
//
// Arayüz yalnız kaydın kimliğini ve değişken ADLARINI bilir. Onay kutusu
// adlarla kurulur; değerler kutu onaylandıktan sonra burada okunur ve
// doğrudan sunucuya giden yüke yazılır.

// vynkPick, formda seçilen kayıt ve değişken adları.
type vynkPick struct {
	ID   string   `json:"id"`
	Keys []string `json:"keys"`
}

// parsePick, seçimi okur; seçim yoksa (boş ya da null) nil.
func parsePick(raw json.RawMessage) (*vynkPick, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var p vynkPick
	if json.Unmarshal(raw, &p) != nil || p.ID == "" || len(p.Keys) == 0 {
		return nil, errors.New("invalid Vynk selection")
	}
	return &p, nil
}

// withEnv, seçilen adları yükün env alanına ekler ve yükü yeniden doğrular.
// Elle de yazılmış bir ad reddedilir: hangisinin geçerli olduğu belli olmazdı.
func withEnv(payload json.RawMessage, mode guard.Mode, keys []string, values map[string]string) (*jsonv.Object, error) {
	body, err := jsonv.Decode(payload)
	obj, isObject := body.(*jsonv.Object)
	if err != nil || !isObject {
		return nil, errors.New("app payload must be an object")
	}
	env := jsonv.NewObject()
	if typed, _ := obj.Get("env"); typed != nil {
		if env, isObject = typed.(*jsonv.Object); !isObject {
			return nil, errors.New("env must be an object")
		}
	}
	for _, key := range keys {
		if env.Has(key) {
			return nil, errors.New("the same environment variable is given twice")
		}
		env.Set(key, values[key])
	}
	obj.Set("env", env)
	raw, err := encoded(obj)
	if err != nil {
		return nil, err
	}
	return guard.AppPayload(raw, mode)
}

// appPayload, onay kutusunun göstereceği yükü ve onaydan sonra gönderilecek
// hâlini veren işlevi döner. Seçim yoksa ikisi aynıdır.
func (b *Bridge) appPayload(payload, pick json.RawMessage, mode guard.Mode) (*jsonv.Object, func() (json.RawMessage, error), error) {
	p, err := parsePick(pick)
	if err != nil {
		return nil, nil, err
	}
	if p == nil {
		shown, err := guard.AppPayload(payload, mode)
		if err != nil {
			return nil, nil, err
		}
		raw, err := encoded(shown)
		return shown, func() (json.RawMessage, error) { return raw, nil }, err
	}
	if !b.VynkInstalled() {
		return nil, nil, vynkError(vynk.ErrNotInstalled)
	}
	shown, err := withEnv(payload, mode, p.Keys, nil)
	if err != nil {
		return nil, nil, err
	}
	return shown, func() (json.RawMessage, error) {
		values, err := b.deps.Vynk.Values(context.Background(), p.ID, p.Keys)
		if err != nil {
			return nil, vynkError(err)
		}
		full, err := withEnv(payload, mode, p.Keys, values)
		if err != nil {
			return nil, err
		}
		return encoded(full)
	}, nil
}

// VynkEnvRecords, köprüye açık ortam değişkeni kayıtları: yalnız adlar.
func (b *Bridge) VynkEnvRecords() ([]vynk.Entry, error) {
	if !b.VynkInstalled() {
		return nil, vynkError(vynk.ErrNotInstalled)
	}
	list, err := b.deps.Vynk.EnvRecords(context.Background())
	return list, vynkError(err)
}
