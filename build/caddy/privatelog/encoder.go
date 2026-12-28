// Package privatelog, Caddy günlüğünden ziyaretçi adreslerini çıkarır (K-180).
//
// "request" alanını silmek yetmiyor: Go'nun HTTP sunucusu çöken isteğin,
// CertMagic doğrulama isteğinin, ters vekil de kopan bağlantının adresini
// iletinin ya da hata metninin içine yazıyor.
package privatelog

import (
	"net/netip"
	"regexp"
	"strings"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/logging"
	"go.uber.org/zap/buffer"
	"go.uber.org/zap/zapcore"
)

func init() { caddy.RegisterModule(new(Encoder)) }

const masked = "[ip]"

// containers, uygulama konteynerlerinin havuzu. Bu adresler ziyaretçinin
// değildir ve ulaşılamayan arka ucu söyler; olduğu gibi kalır.
var containers = netip.MustParsePrefix("172.16.0.0/12")

var (
	ipv6 = regexp.MustCompile(`[0-9A-Fa-f]*:[0-9A-Fa-f:]*:[0-9A-Fa-f]*(?:\.[0-9]{1,3}){0,3}`)
	ipv4 = regexp.MustCompile(`[0-9]{1,3}(?:\.[0-9]{1,3}){3}`)
)

// Encoder, Caddy'nin JSON biçimi; biten satırdaki adresler [ip] olur. Satırın
// bütününe bakılır: adresin hangi alanda geldiği fark etmez.
type Encoder struct{ logging.JSONEncoder }

// CaddyModule, modülün kaydı.
func (*Encoder) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{ID: "caddy.logging.encoders.kadran", New: func() caddy.Module { return new(Encoder) }}
}

// Clone, With ile eklenen alanları taşıyan kopya.
func (e *Encoder) Clone() zapcore.Encoder {
	return &Encoder{logging.JSONEncoder{Encoder: e.Encoder.Clone(), LogEncoderConfig: e.LogEncoderConfig}}
}

// EncodeEntry, satırı yazar ve adresleri siler.
func (e *Encoder) EncodeEntry(entry zapcore.Entry, fields []zapcore.Field) (*buffer.Buffer, error) {
	line, err := e.Encoder.EncodeEntry(entry, fields)
	if err != nil {
		return nil, err
	}
	clean := mask(line.Bytes())
	line.Reset()
	_, _ = line.Write(clean)
	return line, nil
}

func mask(line []byte) []byte {
	line = ipv6.ReplaceAllFunc(line, func(found []byte) []byte {
		// Saat (12:34:56) adres değildir. "::" bütün adresleri dinlemektir.
		if s := string(found); s == "::" || !strings.Contains(s, "::") && strings.Count(s, ":") < 7 {
			return found
		}
		return []byte(masked)
	})
	return ipv4.ReplaceAllFunc(line, func(found []byte) []byte {
		ip, err := netip.ParseAddr(string(found))
		if err == nil && (ip.IsUnspecified() || containers.Contains(ip)) {
			return found
		}
		return []byte(masked)
	})
}

var _ caddy.Provisioner = (*Encoder)(nil)
