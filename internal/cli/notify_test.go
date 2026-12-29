package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/bootstrap"
)

// sahteBildirim, sunucuya giden bağlama isteğini kaydeder.
type sahteBildirim struct {
	opts  bootstrap.KeyOptions
	tg    bootstrap.TelegramSettings
	gm    bootstrap.GmailSettings
	url   string
	kanal bootstrap.NotifyChannel
	is    string
	hata  error
}

func (s *sahteBildirim) ConnectTelegram(_ context.Context, o bootstrap.KeyOptions, t bootstrap.TelegramSettings) error {
	s.opts, s.tg, s.is = o, t, "telegram"
	return s.hata
}

func (s *sahteBildirim) ConnectGmail(_ context.Context, o bootstrap.KeyOptions, g bootstrap.GmailSettings) error {
	s.opts, s.gm, s.is = o, g, "gmail"
	return s.hata
}

func (s *sahteBildirim) Test(_ context.Context, o bootstrap.KeyOptions, ch bootstrap.NotifyChannel) error {
	s.opts, s.kanal, s.is = o, ch, "test"
	return s.hata
}

func (s *sahteBildirim) Off(_ context.Context, o bootstrap.KeyOptions, ch bootstrap.NotifyChannel) error {
	s.opts, s.kanal, s.is = o, ch, "off"
	return s.hata
}

func bildirimKos(t *testing.T, s *sahteBildirim, stdin string, args ...string) (int, string, string) {
	t.Helper()
	c, out, errOut := newTestCLI(stdin)
	c.notify = s
	kod := c.run(context.Background(), append([]string{"notify"}, args...))
	return kod, out.String(), errOut.String()
}

func TestNotifyConnectsWithPromptedSecrets(t *testing.T) {
	s := &sahteBildirim{}
	kod, out, errOut := bildirimKos(t, s, "123:gizli\n", "telegram", "-chat", "-5", "-sudo", "erkan@srv:2222")
	if kod != ExitOK || s.tg != (bootstrap.TelegramSettings{Token: "123:gizli", ChatID: "-5"}) {
		t.Fatalf("çıkış %d, ayar %+v, stderr %q", kod, s.tg, errOut)
	}
	if s.opts.Host != "erkan@srv" || s.opts.Port != 2222 || !s.opts.Sudo {
		t.Fatalf("hedef %+v", s.opts)
	}
	if !strings.Contains(out, "Telegram is connected") || strings.Contains(out+errOut, "gizli") {
		t.Fatalf("çıktı %q / %q", out, errOut)
	}

	s = &sahteBildirim{}
	kod, out, errOut = bildirimKos(t, s, "a@gmail.com\nabcd efgh ijkl mnop\n", "gmail", "root@srv")
	if kod != ExitOK || s.gm != (bootstrap.GmailSettings{User: "a@gmail.com", AppPassword: "abcd efgh ijkl mnop", To: "a@gmail.com"}) {
		t.Fatalf("çıkış %d, ayar %+v, stderr %q", kod, s.gm, errOut)
	}
	if !strings.Contains(out, "Gmail is connected") || strings.Contains(out+errOut, "abcd") {
		t.Fatalf("çıktı %q / %q", out, errOut)
	}
	if !strings.Contains(errOut, "https://myaccount.google.com/apppasswords") || !strings.Contains(errOut, "not your account password") {
		t.Fatalf("uygulama parolasının nereden alınacağı söylenmedi: %q", errOut)
	}

	s = &sahteBildirim{}
	if kod, _, errOut = bildirimKos(t, s, "a@gmail.com\nx\n", "gmail", "-to", "b@example.org", "root@srv"); kod != ExitOK || s.gm.To != "b@example.org" {
		t.Fatalf("-to: çıkış %d, alıcı %q, stderr %q", kod, s.gm.To, errOut)
	}
}

func TestNotifyTestAndOffNameTheChannel(t *testing.T) {
	for _, is := range []string{"test", "off"} {
		s := &sahteBildirim{}
		kod, out, errOut := bildirimKos(t, s, "", is, "gmail", "root@srv")
		if kod != ExitOK || s.is != is || s.kanal != bootstrap.NotifyGmail || !strings.Contains(out, "Gmail") {
			t.Fatalf("%s: çıkış %d, %+v, %q / %q", is, kod, s, out, errOut)
		}
	}
	s := &sahteBildirim{hata: errors.New("sebep")}
	if kod, out, errOut := bildirimKos(t, s, "", "test", "telegram", "root@srv"); kod != ExitError || out != "" || !strings.Contains(errOut, "sebep") {
		t.Fatalf("hata: çıkış %d, %q / %q", kod, out, errOut)
	}
}

// Kullanım hatası sunucuya hiç gitmez ve anahtar sorulmaz.
func TestNotifyUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{}, {"unknown", "root@srv"}, {"telegram"}, {"gmail"}, {"telegram", "a", "root@srv"},
		{"test", "root@srv"}, {"test", "unknown", "root@srv"}, {"off", "gmail"},
	} {
		s := &sahteBildirim{}
		kod, _, errOut := bildirimKos(t, s, "123:gizli\n", args...)
		if kod != ExitUsage || s.is != "" || strings.Contains(errOut, "bot token:") {
			t.Errorf("%v: çıkış %d, iş %q, stderr %q", args, kod, s.is, errOut)
		}
	}
}

// Yerel soket ve boş yanıt: sunucuya gidilmez.
func TestNotifyNeedsARemoteTargetAndAnAnswer(t *testing.T) {
	for _, tc := range []struct {
		stdin string
		args  []string
	}{
		{"123:gizli\n", []string{"telegram", "/run/kadran/api.sock"}},
		{"\n", []string{"telegram", "root@srv"}},
		{"a@gmail.com\n\n", []string{"gmail", "root@srv"}},
	} {
		s := &sahteBildirim{}
		if kod, _, _ := bildirimKos(t, s, tc.stdin, tc.args...); kod == ExitOK || s.is != "" {
			t.Errorf("%v: çıkış %d, iş %q", tc.args, kod, s.is)
		}
	}
}

func (s *sahteBildirim) ConnectWebhook(_ context.Context, o bootstrap.KeyOptions, ch bootstrap.NotifyChannel, url string) error {
	s.opts, s.kanal, s.url, s.is = o, ch, url, "connect"
	return s.hata
}

func TestNotifyWebhook(t *testing.T) {
	for ch, name := range map[string]string{"discord": "Discord", "slack": "Slack"} {
		s := &sahteBildirim{}
		kod, out, errOut := bildirimKos(t, s, "GIZLI\n", ch, "-sudo", "ops@srv")
		if kod != ExitOK || s.is != "connect" || string(s.kanal) != ch || !s.opts.Sudo || s.url != "GIZLI" ||
			!strings.HasSuffix(errOut, HiddenPrompt) || strings.Contains(out+errOut, "GIZLI") || !strings.Contains(out, name) {
			t.Errorf("%s: %d, %q / %q", ch, kod, out, errOut)
		}
		for _, verb := range []string{"test", "off"} {
			s = &sahteBildirim{}
			kod, out, _ = bildirimKos(t, s, "", verb, ch, "root@srv")
			if kod != ExitOK || s.is != verb || string(s.kanal) != ch || !strings.Contains(out, name) {
				t.Errorf("%s %s: %d", verb, ch, kod)
			}
		}
		const url = "https://discord.com/api/webhooks/1/GIZLI"
		for _, args := range [][]string{{ch, url}, {ch, url, "root@srv"}, {ch, "-sudo=" + url, "root@srv"}, {ch, "-s", url}, {"test", url, "root@srv"}} {
			s = &sahteBildirim{}
			kod, out, errOut = bildirimKos(t, s, "x\n", args...)
			if kod != ExitUsage || s.is != "" || strings.Contains(out+errOut, "GIZLI") {
				t.Errorf("%s: adres kabul edildi ya da gösterildi", ch)
			}
		}
	}
}
