package privatelog

import (
	"errors"
	"strings"
	"testing"

	"github.com/caddyserver/caddy/v2"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func TestMask(t *testing.T) {
	for in, want := range map[string]string{
		"write tcp 10.0.0.4:443->203.0.113.7:51234: write: broken pipe": "write tcp [ip]:443->[ip]:51234: write: broken pipe",
		"dial tcp 172.18.0.5:8080: connect: connection refused":         "dial tcp 172.18.0.5:8080: connect: connection refused",
		"http: panic serving [2001:db8::1]:443: boom":                   "http: panic serving [[ip]]:443: boom",
		`"remote":"::ffff:203.0.113.7"`:                                 `"remote":"[ip]"`,
		`\f2001:db8:1:2:3:4:5:6`:                                        `\[ip]`,
		"fe80::1%eth0":                                                  "[ip]%eth0",
		"listening on [::]:443 and 0.0.0.0:80 at 12:34:56":              "listening on [::]:443 and 0.0.0.0:80 at 12:34:56",
		`{"level":"info","ts":1798444800.123,"v":"2.11.7"}`:             `{"level":"info","ts":1798444800.123,"v":"2.11.7"}`,
	} {
		if got := string(mask([]byte(in))); got != want {
			t.Errorf("%s\n  → %s\n  beklenen %s", in, got, want)
		}
	}
}

// Adres iletide, hatada, alanda, iç içe nesnede ya da With ile gelse de silinir.
func TestEveryPartOfTheLineIsMasked(t *testing.T) {
	const ip = "203.0.113.7"
	e := new(Encoder)
	if err := e.Provision(caddy.Context{}); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	log := zap.New(zapcore.NewCore(e, zapcore.AddSync(&out), zap.InfoLevel)).With(zap.String("with", ip))
	log.Error("panic serving "+ip+":5000", zap.Error(errors.New("write to "+ip)), zap.String("remote", ip),
		zap.Dict("nested", zap.Strings("list", []string{ip})))
	log.Info("ikinci satır", zap.Int("status", 502))
	if got := out.String(); strings.Contains(got, ip) || strings.Count(got, "[ip]") != 6 || strings.Count(got, "\n") != 2 || !strings.Contains(got, `"status":502`) {
		t.Fatal(got)
	}
}
