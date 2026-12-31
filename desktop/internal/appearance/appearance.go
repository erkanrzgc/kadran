// Package appearance, kullanıcı ayarları (dil, tema, yazı tipleri) ve
// pencerenin yerel görünümü. Tema iki tanedir: açık ve koyu. Cam ayrı bir
// tema değil, her temada çerçevede (K-163).
//
// Dosya elle düzenlenebilir ya da bozulabilir. Her alan TEK TEK doğrulanır;
// geçersiz alan varsayılana döner, geçerli alanlar korunur. Kurallar
// arayüzdeki src/shared/appearance.ts ile aynı.
package appearance

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"unicode/utf16"
)

// Version, ayar dosyasının biçim sürümü.
const Version = 2

// MaxFontFamily, yazı tipi adının en fazla uzunluğu (UTF-16 birimi).
const MaxFontFamily = 200

// Konsol paneli yüksekliği (px): varsayılan ve doğrulama sınırları. Pencerenin
// %70'i sınırı arayüzde uygulanır; burada yalnız kaba üst sınır var.
const (
	DefaultConsoleHeight = 340
	// oldConsoleHeight, v0.27.0 ve öncesinin varsayılanı. Kayıtta aynen duruyorsa
	// kullanıcı paneli hiç boyutlandırmamıştır; yeni varsayılan geçer.
	oldConsoleHeight = 240
	MinConsoleHeight = 120
	MaxConsoleHeight = 4000
)

var (
	languages = []string{"en", "tr"}
	themes    = []string{"dark", "light"}
)

// Font, seçilen yazı tipi; boş aile gömülü Geist demek.
type Font struct {
	Family string `json:"family"`
	Weight int    `json:"weight"`
}

// Appearance, kayıtlı ayarlar. Alan sırası dosyadaki sıradır.
type Appearance struct {
	Version  int    `json:"version"`
	Language string `json:"language"`
	Theme    string `json:"theme"`
	UIFont   Font   `json:"uiFont"`
	CodeFont Font   `json:"codeFont"`
	// ConsoleOpen ve ConsoleHeight, konsol panelinin açık/kapalı durumu ve yüksekliği.
	ConsoleOpen   bool `json:"consoleOpen"`
	ConsoleHeight int  `json:"consoleHeight"`
	// Notifications, yeni alarmda Windows bildirimi (K-179).
	Notifications bool `json:"notifications"`
	// VisitorIPs, Traffic sayfasında ziyaretçi adresleri istenir ve gösterilir (K-180).
	VisitorIPs bool `json:"visitorIps"`
	// MutedAlarms, Windows bildirimi istenmeyen alarm türleri; sıralı ve tekil (K-223).
	MutedAlarms []string   `json:"mutedAlarms"`
	QuietHours  QuietHours `json:"quietHours"`
}

// QuietHours, yalnız kritik alarmın bildirildiği aralık; gece yarısından
// dakika. From, To'dan büyükse aralık gece yarısını aşar.
type QuietHours struct {
	Enabled bool `json:"enabled"`
	From    int  `json:"from"`
	To      int  `json:"to"`
}

// Defaults, varsayılan ayarlar: İngilizce, açık tema, gömülü yazı tipleri.
func Defaults() Appearance {
	return Appearance{
		Version:  Version,
		Language: "en",
		Theme:    "light",
		UIFont:   Font{Family: "", Weight: 400},
		CodeFont: Font{Family: "", Weight: 400},

		ConsoleOpen:   false,
		ConsoleHeight: DefaultConsoleHeight,
		Notifications: true,
		VisitorIPs:    true,
		MutedAlarms:   []string{},
		QuietHours:    QuietHours{From: 23 * 60, To: 8 * 60},
	}
}

func units(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func pick(v any, allowed []string, fallback string) string {
	if s, ok := v.(string); ok && slices.Contains(allowed, s) {
		return s
	}
	return fallback
}

// clampWeight: JavaScript'teki Math.round ile yuvarlar (.5 yukarı), 100–900.
func clampWeight(v any, fallback int) int {
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return fallback
	}
	r := math.Floor(f + 0.5)
	return int(math.Min(900, math.Max(100, r)))
}

// clampConsoleHeight: sayı değilse ya da eski varsayılansa varsayılan; yuvarlanır, 120–4000 arasına sıkıştırılır.
func clampConsoleHeight(v any) int {
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f == oldConsoleHeight {
		return DefaultConsoleHeight
	}
	return int(math.Min(MaxConsoleHeight, math.Max(MinConsoleHeight, math.Floor(f+0.5))))
}

// choseOldDefault: kullanıcı paneli tam eski varsayılana getirdi. Dosyada o sayı
// "hiç boyutlandırılmadı" demek; Save bir piksel fazlasını yazar, seçim kaybolmaz.
func choseOldDefault(raw []byte) bool {
	var v struct {
		ConsoleHeight float64 `json:"consoleHeight"`
	}
	return json.Unmarshal(raw, &v) == nil && math.Floor(v.ConsoleHeight+0.5) == oldConsoleHeight
}

func font(v any, fallback Font) Font {
	o, ok := v.(map[string]any)
	if !ok {
		return fallback
	}
	family := fallback.Family
	if s, isText := o["family"].(string); isText && units(s) <= MaxFontFamily {
		family = s
	}
	return Font{Family: family, Weight: clampWeight(o["weight"], fallback.Weight)}
}

// Sanitize, güvenilmez bir JSON değerinden geçerli ayarlar üretir. Eski
// sürümün dosyasından yalnız dil taşınır; kaldırılan cam teması ("glass")
// bilinmeyen değer gibi varsayılana (açık) döner.
func Sanitize(raw json.RawMessage) Appearance {
	d := Defaults()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return d
	}
	o, ok := v.(map[string]any)
	if !ok {
		return d
	}
	language := pick(o["language"], languages, d.Language)
	if version, isNumber := o["version"].(float64); !isNumber || version != Version {
		d.Language = language
		return d
	}
	return Appearance{
		Version:  Version,
		Language: language,
		Theme:    pick(o["theme"], themes, d.Theme),
		UIFont:   font(o["uiFont"], d.UIFont),
		CodeFont: font(o["codeFont"], d.CodeFont),

		ConsoleOpen:   o["consoleOpen"] == true,
		ConsoleHeight: clampConsoleHeight(o["consoleHeight"]),
		// Alanı olmayan eski dosyada açık: yalnız açık bir "false" kapatır.
		Notifications: o["notifications"] != false,
		VisitorIPs:    o["visitorIps"] != false,
		MutedAlarms:   alarmKinds(o["mutedAlarms"]),
		QuietHours:    quietHours(o["quietHours"], d.QuietHours),
	}
}

// alarmKind, sunucudaki tür adlarının biçimi. Bilinen türlerin listesi burada
// tutulmaz: yeni sunucunun türü de kapatılabilsin.
var alarmKind = regexp.MustCompile(`^[a-z][a-z_]{1,39}$`)

const maxMuted = 64

func alarmKinds(v any) []string {
	list, _ := v.([]any)
	out := []string{}
	for _, item := range list {
		if s, ok := item.(string); ok && alarmKind.MatchString(s) && !slices.Contains(out, s) && len(out) < maxMuted {
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return out
}

func quietHours(v any, fallback QuietHours) QuietHours {
	o, ok := v.(map[string]any)
	if !ok {
		return fallback
	}
	minute := func(v any, fallback int) int {
		if f, ok := v.(float64); ok && f >= 0 && f < 24*60 && f == math.Trunc(f) {
			return int(f)
		}
		return fallback
	}
	return QuietHours{Enabled: o["enabled"] == true, From: minute(o["from"], fallback.From), To: minute(o["to"], fallback.To)}
}
