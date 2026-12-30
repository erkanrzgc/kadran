// Package vynk, bu bilgisayardaki Vynk parola yöneticisiyle `vynk` komutu
// üzerinden konuşur (K-207).
//
// Değerler araca yalnız standart girdiden gider, ondan yalnız standart
// çıktıdan gelir. Her kayıt ve her okuma Vynk'in kendi ekranında onay ister.
// Aracın yazdığı metin hatalara konmaz: gizli değer taşıyabilir.
package vynk

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/toolrun"
)

// Dönen hatalar. Arayüz çevirisini bunlara göre seçer.
var (
	ErrNotInstalled = errors.New("Vynk is not installed on this computer")                    //nolint:staticcheck // ürün adı
	ErrLocked       = errors.New("Vynk is locked: open it, unlock it and turn on its bridge") //nolint:staticcheck // ürün adı
	ErrDenied       = errors.New("the request was denied in Vynk")
	ErrExpired      = errors.New("nobody approved the request in Vynk in time")
	ErrNotFound     = errors.New("Vynk has no such record, or it is not shared through its bridge") //nolint:staticcheck // ürün adı
	ErrFailed       = errors.New("Vynk could not do this")                                          //nolint:staticcheck // ürün adı
)

const (
	// approvalTimeout, onay beklenen çağrıların sınırı. Vynk 60 saniyede kendisi
	// vazgeçer; süre onunkinden uzun ki "süre doldu" cevabı okunabilsin.
	approvalTimeout = 75 * time.Second
	listTimeout     = 15 * time.Second
	switchTimeout   = 30 * time.Second // aç ve durdur
)

// Vynk'in alan sınırları; uzun değeri sessizce kestiği için burada reddedilir.
const (
	maxField = 2048
	maxNotes = 20000
)

// recordFields, Kadran'ın açabildiği kayıt türleri ve alanları.
var recordFields = map[string][]string{
	"login": {"username", "password", "url", "notes"},
	"ssh":   {"sshHost", "agePublicKey", "ageSecretKey", "notes"},
	"note":  {"notes"},
}

// Araç .cmd ise argümanlar kabuktan geçer: yalnız bu karakterler gider.
var (
	idPattern    = regexp.MustCompile(`\A[A-Za-z0-9_][A-Za-z0-9_-]{0,127}\z`)
	fieldPattern = regexp.MustCompile(`\A[A-Za-z_][A-Za-z0-9_]{0,127}\z`)
)

// Record, Vynk'te açılacak yeni kayıt. Köprüye kapalı açılır: başka
// programlar onu Vynk'ten isteyemez.
type Record struct {
	// Type: "login", "ssh" ya da "note".
	Type, Title string
	// App ve Server, kaydın ait olduğu Kadran uygulaması ve sunucusu.
	App, Server string
	Fields      map[string]string
}

func (r Record) valid() bool {
	allowed := recordFields[r.Type]
	if strings.TrimSpace(r.Title) == "" || len(r.Fields) == 0 {
		return false
	}
	for name, value := range r.Fields {
		limit := maxField
		if name == "notes" {
			limit = maxNotes
		}
		// Vynk uzunluğu UTF-16 birimiyle ölçer; bayt sayısı ondan küçük olamaz.
		if !slices.Contains(allowed, name) || value == "" || len(value) > limit {
			return false
		}
	}
	return true
}

// Entry, köprüye açık bir ortam değişkeni kaydı; değer taşımaz.
type Entry struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	App    string   `json:"app"`
	Server string   `json:"server"`
	Fields []string `json:"fields"`
}

// Installed, `vynk` komutunun bulunduğunu söyler.
func Installed() bool {
	_, err := toolrun.Find("vynk")
	return err == nil
}

// Create, Vynk'te yeni bir kayıt açar; kullanıcı Vynk'te onaylayana kadar bekler.
func Create(ctx context.Context, r Record) error {
	if !r.valid() {
		return ErrFailed
	}
	body := map[string]string{"type": r.Type, "title": r.Title}
	if r.App != "" {
		body["kadranApp"] = r.App
	}
	if r.Server != "" {
		body["kadranServer"] = r.Server
	}
	for name, value := range r.Fields {
		body[name] = value
	}
	input, err := json.Marshal(body)
	if err != nil {
		return ErrFailed
	}
	_, err = run(ctx, approvalTimeout, input, "create", "--stdin-json")
	return err
}

// EnvRecords, köprüye açık ortam değişkeni kayıtlarını listeler. Onay istemez.
func EnvRecords(ctx context.Context) ([]Entry, error) {
	out, err := run(ctx, listTimeout, nil, "list", "--json", "--type", "env")
	if errors.Is(err, ErrExpired) {
		return nil, ErrFailed // liste onay beklemez: süre dolduysa araç yanıt vermemiştir
	}
	if err != nil {
		return nil, err
	}
	var list struct {
		Records []struct {
			ID     string `json:"id"`
			Type   string `json:"type"`
			Title  string `json:"title"`
			App    string `json:"projectApp"`
			Server string `json:"projectTarget"`
			Fields []struct {
				Name        string `json:"name"`
				Unsupported bool   `json:"unsupported"`
			} `json:"fields"`
		} `json:"records"`
	}
	if json.Unmarshal(out, &list) != nil || list.Records == nil {
		return nil, ErrFailed
	}
	entries := []Entry{}
	for _, r := range list.Records {
		e := Entry{ID: r.ID, Title: r.Title, App: r.App, Server: r.Server}
		for _, f := range r.Fields {
			if !f.Unsupported && fieldPattern.MatchString(f.Name) {
				e.Fields = append(e.Fields, f.Name)
			}
		}
		if r.Type == "env" && idPattern.MatchString(r.ID) && len(e.Fields) > 0 {
			entries = append(entries, e)
		}
	}
	return entries, nil
}

// Values, bir kaydın istenen değerlerini tek onayla okur. Cevap istenen
// adların tam karşılığı değilse hiçbir değer dönmez.
func Values(ctx context.Context, id string, fields []string) (map[string]string, error) {
	if !idPattern.MatchString(id) || len(fields) == 0 {
		return nil, ErrFailed
	}
	for i, name := range fields {
		if !fieldPattern.MatchString(name) || slices.Contains(fields[:i], name) {
			return nil, ErrFailed
		}
	}
	out, err := run(ctx, approvalTimeout, nil, "get", id, "--fields", strings.Join(fields, ","), "--json")
	if err != nil {
		return nil, err
	}
	var got struct {
		Values map[string]string `json:"values"`
	}
	if json.Unmarshal(out, &got) != nil || len(got.Values) != len(fields) {
		return nil, ErrFailed
	}
	for _, name := range fields {
		if _, ok := got.Values[name]; !ok {
			return nil, ErrFailed
		}
	}
	return got.Values, nil
}

// State, bu bilgisayardaki Vynk'in durumu.
type State string

// Bilinmeyen durum: kurulu Vynk `status --json` anlamıyor ya da yanıt vermedi.
const (
	StateMissing State = "missing"
	StateRunning State = "running"
	StateStopped State = "stopped"
	StateUnknown State = "unknown"
)

// CurrentState, Vynk'in çalışıp çalışmadığını kendi komutuna sorar.
func CurrentState(ctx context.Context) State {
	out, err := run(ctx, listTimeout, nil, "status", "--json")
	if errors.Is(err, ErrNotInstalled) {
		return StateMissing
	}
	var status struct {
		Running *bool `json:"running"`
	}
	if err != nil || json.Unmarshal(out, &status) != nil || status.Running == nil {
		return StateUnknown
	}
	if *status.Running {
		return StateRunning
	}
	return StateStopped
}

// Open, Vynk'i arka planda başlatır ve penceresini açar; çalışıyorsa yalnız
// penceresini açar. Kadran kapansa da çalışmaya devam eder.
func Open(parent context.Context) error {
	path, err := toolrun.Find("vynk")
	if errors.Is(err, toolrun.ErrNotFound) {
		return ErrNotInstalled
	}
	if err != nil {
		return ErrFailed
	}
	ctx, cancel := context.WithTimeout(parent, switchTimeout)
	defer cancel()
	if toolrun.Start(ctx, path, "up") != nil {
		return ErrFailed
	}
	return nil
}

// Stop, arka plandaki Vynk'i kapatır; kasa da kilitlenir.
func Stop(ctx context.Context) error {
	_, err := run(ctx, switchTimeout, nil, "down")
	if err != nil && !errors.Is(err, ErrNotInstalled) {
		return ErrFailed
	}
	return err
}

// exits, Vynk'in çıkış kodu sözleşmesi (protokol 1).
var exits = map[int]error{10: ErrLocked, 11: ErrDenied, 12: ErrExpired, 13: ErrNotFound, 14: ErrNotFound}

func run(parent context.Context, limit time.Duration, input []byte, args ...string) ([]byte, error) {
	path, err := toolrun.Find("vynk")
	if errors.Is(err, toolrun.ErrNotFound) {
		return nil, ErrNotInstalled
	}
	if err != nil {
		return nil, ErrFailed
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	res := toolrun.RunInput(ctx, path, input, args...)
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if res.Err == nil && !res.Overflow {
		return res.Out, nil
	}
	if ctx.Err() != nil {
		return nil, ErrExpired
	}
	var exit *exec.ExitError
	if errors.As(res.Err, &exit) {
		if known := exits[exit.ExitCode()]; known != nil {
			return nil, known
		}
	}
	return nil, ErrFailed
}
