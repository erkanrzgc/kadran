package bootstrap

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Biçimi bozuk değer sunucuya hiç gitmez; hata, yazılan değeri göstermez (K-185).
func TestNotifySettingsAreCheckedBeforeSending(t *testing.T) {
	iyiTG, iyiGM := TelegramSettings{Token: "123:ab-C_9"}, GmailSettings{User: "a@gmail.com", AppPassword: "abcd efgh ijkl mnop", To: "b@example.org"}
	if got, err := iyiTG.lines(); err != nil || got != "TELEGRAM_TOKEN=123:ab-C_9\n" {
		t.Fatalf("telegram: %q, %v", got, err)
	}
	if got, err := iyiGM.lines(); err != nil || got != "GMAIL_USER=a@gmail.com\nGMAIL_APP_PASSWORD=abcdefghijklmnop\nGMAIL_TO=b@example.org\n" {
		t.Fatalf("gmail: %q, %v", got, err)
	}
	for ad, satirlar := range map[string]func() (string, error){
		"anahtar değil":        TelegramSettings{Token: "GIZLI"}.lines,
		"anahtarda satır sonu": TelegramSettings{Token: "1:GIZLI\nHEARTBEAT_URL=x"}.lines,
		"sohbet sayı değil":    TelegramSettings{Token: "1:a", ChatID: "GIZLI"}.lines,
		"adres değil":          GmailSettings{User: "GIZLI", AppPassword: iyiGM.AppPassword, To: iyiGM.To}.lines,
		"alıcıda tırnak":       GmailSettings{User: iyiGM.User, AppPassword: iyiGM.AppPassword, To: `b@c.org"GIZLI`}.lines,
		"hesap parolası":       GmailSettings{User: iyiGM.User, AppPassword: "GIZLI-Parola1", To: iyiGM.To}.lines,
		"parolada satır sonu":  GmailSettings{User: iyiGM.User, AppPassword: "abcdefghijklmnop\nX=GIZLI", To: iyiGM.To}.lines,
	} {
		got, err := satirlar()
		if err == nil || got != "" {
			t.Errorf("%s: kabul edildi (%q)", ad, got)
		} else if strings.Contains(err.Error(), "GIZLI") {
			t.Errorf("%s: hata yazılan değeri gösteriyor: %v", ad, err)
		}
	}
}

// Çıkış kodu, kullanıcının yapacağı şeye çevrilir.
func TestNotifyErrorsSayWhatToDo(t *testing.T) {
	for _, tc := range []struct {
		ch   NotifyChannel
		kod  int
		msg  string
		want string
	}{
		{NotifyGmail, notifyOldServer, "upgrade the server with kadran bootstrap", "kadran bootstrap"},
		{NotifyGmail, notifySendFailed, "gmail: send failed (curl=67):", "myaccount.google.com/apppasswords"},
		{NotifyGmail, notifySendFailed, "gmail: send failed (curl=28):", "curl=28"},
		{NotifyTelegram, notifySendFailed, "send failed (http=401)", "@BotFather"},
		{NotifyTelegram, notifyNoChat, "getUpdates failed (http=401)", "@BotFather"},
		{NotifyDiscord, notifySendFailed, "discord: send failed (http=404)", "refused this webhook URL"},
		{NotifySlack, notifySendFailed, "slack: send failed (http=403)", "refused this webhook URL"},
		{NotifySlack, notifySendFailed, "slack: send failed (http=000)", "could not be reached from the server"},
		{NotifyDiscord, notifySendFailed, "discord: send failed (http=429)", "http=429"},
		{NotifyTelegram, notifyNoChat, "no messages", "send your bot any message"},
		{NotifyTelegram, notifyManyChats, "chat id: 7   (a)", "-chat"},
		{NotifyGmail, notifyNotSetUp, "", "gmail is not connected"},
		{NotifyGmail, sshTransportFailure, "refused", "could not connect to the server"},
	} {
		if err := notifyError(tc.ch, false, tc.kod, tc.msg); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s/%d: %v, beklenen parça %q", tc.ch, tc.kod, err, tc.want)
		}
	}
	if err := notifyError(NotifyGmail, false, 0, "uyarı"); err != nil {
		t.Errorf("başarı hata oldu: %v", err)
	}
}

// Anahtar ancak uzakta root olunduğu görüldükten sonra yollanır: zorlanmış
// komutlu bir hesap standart girdiyi olduğu gibi kadrand'ın soketine taşırdı.
func TestNotifyKeysAreSentOnlyToRoot(t *testing.T) {
	telegram := TelegramSettings{Token: "1:a", ChatID: "42"}
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv(fakeSSHEnv, "1")
	t.Setenv(fakeSSHLogEnv, log)
	opts := KeyOptions{Host: "root@sunucu", Command: func(ctx context.Context, _ string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, os.Args[0], args...) //nolint:gosec // test ikilisi kendini ssh yerine koşturur
	}}
	calls := func() string {
		b, _ := os.ReadFile(log) //nolint:gosec // testin kendi dosyası
		_ = os.Remove(log)
		return string(b)
	}

	if err := ConnectTelegram(t.Context(), opts, telegram); err != nil {
		t.Fatal(err)
	}
	if got := calls(); !strings.HasPrefix(got, "yetki\n") || !strings.Contains(got, "bildirim connect telegram ") {
		t.Fatalf("çağrılar:\n%s", got)
	}

	t.Setenv(fakeSSHUIDEnv, "998")
	if err := ConnectTelegram(t.Context(), opts, telegram); err == nil || !strings.Contains(err.Error(), "is not root") {
		t.Fatalf("hata: %v", err)
	}
	if got := calls(); strings.Contains(got, "bildirim") {
		t.Fatalf("root olmayan hesaba anahtar gitti:\n%s", got)
	}

	for _, host := range []string{"kadran-client@sunucu", "ssh://kadran-client@sunucu", "SSH://kadran-client@sunucu:22", "ssh://kadran-client;x=y@sunucu"} {
		opts.Host = host
		if err := ConnectTelegram(t.Context(), opts, telegram); err == nil || !strings.Contains(err.Error(), "unprivileged client account") {
			t.Errorf("%s: %v", host, err)
		}
		if got := calls(); got != "" {
			t.Errorf("%s: ssh çağrıldı: %s", host, got)
		}
	}
}

func TestNotifyWebhookLines(t *testing.T) {
	const discord = "https://discord.com/api/webhooks/12/GIZLI_-9"
	const slack = "https://hooks.slack.com/services/T01/B2Z/GIZLIabc123"
	for _, tc := range []struct {
		ch       NotifyChannel
		url, key string
	}{
		{"discord", discord, "DISCORD_WEBHOOK_URL"},
		{"discord", strings.Replace(discord, "discord.", "discordapp.", 1), "DISCORD_WEBHOOK_URL"},
		{"slack", slack, "SLACK_WEBHOOK_URL"},
	} {
		if got, err := webhookLines(tc.ch, tc.url); err != nil || got != tc.key+"="+tc.url+"\n" {
			t.Errorf("%s: geçerli adres reddedildi", tc.ch)
		}
		for _, u := range []string{
			"", tc.url + "?x", tc.url + "#x", tc.url + "/..", tc.url + "\nGMAIL_TO=x", tc.url + "=", tc.url + "%20",
			strings.Replace(tc.url, "https:", "http:", 1), strings.Replace(tc.url, "//", "//x@", 1),
			strings.Replace(tc.url, ".com/", ".com:443/", 1), strings.Replace(tc.url, ".com/", ".com.x/", 1),
			strings.Replace(discord, "/12/", "/abc/", 1), strings.Replace(slack, "/B", "/A", 1),
			strings.Replace(slack, "/T", "/X", 1),
		} {
			if got, err := webhookLines(tc.ch, u); err == nil || got != "" || strings.Contains(err.Error(), "GIZLI") {
				t.Errorf("%s: bozuk adres kabul edildi ya da gösterildi", tc.ch)
			}
		}
	}
	for ch, u := range map[NotifyChannel]string{"discord": slack, "slack": discord, "telegram": discord} {
		if _, err := webhookLines(ch, u); err == nil {
			t.Errorf("%s: yanlış hizmet", ch)
		}
	}
}
