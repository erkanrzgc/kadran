package bootstrap

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ── Bildirim kanalını bağlama: uzak betik gerçek bash'te (K-185) ──────
//
// systemctl, systemd-run ve gönderici sahte; dosya işleri gerçek. Yalnız
// Linux: betik kök dosya izinlerini ve `mv`nin yerinde değiştirmesini kullanıyor.

// sahteGonderici: `kanallar`, `sohbet-bul` ve `dene`. Gördüğü yapılandırmayı
// ve kipini günlüğe yazar; $K/dene.rc varsa deneme o kodla düşer.
const sahteGonderici = `#!/usr/bin/env bash
case "$1" in
kanallar) [ -e "$K/eski" ] && exit 1; echo "telegram gmail discord slack" ;;
sohbet-bul) cat "$K/sohbetler" 2>/dev/null || { echo "no messages" >&2; exit 1; } ;;
dene) echo "dene $2" >> "$K/gunluk"; cp "$KADRAN_NOTIFY_CONF" "$K/denenen"
      echo x > "$K/deniyor"; while [ -e "$K/dene.bekle" ]; do sleep 0.05; done
      [ -e "$K/dene.rc" ] && { echo "kadran-notify: $2: send failed (curl=67):  curl: (67) Login denied" >&2; exit 1; }
      exit 0 ;;
esac`

type notifyOrtami struct {
	t   *testing.T
	kok string
}

func yeniNotifyOrtami(t *testing.T, conf string) notifyOrtami {
	t.Helper()
	k := t.TempDir()
	yaz := func(yol, icerik string, izin os.FileMode) {
		t.Helper()
		tam := filepath.Join(k, yol)
		if err := os.MkdirAll(filepath.Dir(tam), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tam, []byte(icerik), izin); err != nil {
			t.Fatal(err)
		}
	}
	yaz("lib/notify/kadran-notify.sh", sahteGonderici, 0o755)
	yaz("bin/systemctl", "#!/bin/sh\necho \"systemctl $*\" >> \"$K/gunluk\"\n", 0o755)
	// systemd-run: seçenekleri atar, LoadCredential'ı göndericiye yapılandırma diye verir.
	yaz("bin/systemd-run", `#!/usr/bin/env bash
while [ $# -gt 0 ]; do case "$1" in
  -p) case "$2" in LoadCredential=notify:*) export KADRAN_NOTIFY_CONF="${2#*:}" ;; esac; echo "$2" >> "$K/kisitlar"; shift 2 ;;
  -*) shift ;; *) break ;; esac; done
exec "$@"`, 0o755)
	yaz("bin/chown", "#!/bin/sh\necho \"chown $1\" >> \"$K/gunluk\"\n", 0o755)
	if err := os.MkdirAll(filepath.Join(k, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if conf != "" {
		yaz("etc/notify.conf", conf, 0o600)
	}
	for _, f := range []string{"imlec", "servis-imlec", "servisler", "son-gonderim", "son-nabiz", "gmail/imlec"} {
		yaz("durum/"+f, "x", 0o600)
	}
	yaz("run.status", "v1 1 telegram:ok:1", 0o644)
	return notifyOrtami{t: t, kok: k}
}

// kos, betiği sahte kökte çalıştırır; çıkış kodu, stdout ve stderr.
func (o notifyOrtami) kos(stdin string, args ...string) (int, string, string) {
	o.t.Helper()
	betik := strings.NewReplacer(
		"/etc/kadran", o.kok+"/etc",
		"/usr/local/lib/kadran", o.kok+"/lib",
		"/var/lib/private/kadran-notify", o.kok+"/durum",
		"/run/kadran-notify.status", o.kok+"/run.status",
	).Replace(remoteNotify)
	cmd := exec.Command("bash", append([]string{"-c", betik, "bash"}, args...)...)
	cmd.Env = append(os.Environ(), "K="+o.kok, "PATH="+o.kok+"/bin:"+os.Getenv("PATH"))
	cmd.Stdin = strings.NewReader(stdin)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	err := cmd.Run()
	var cikis *exec.ExitError
	if err != nil && !errors.As(err, &cikis) {
		o.t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), out.String(), stderr.String()
}

func (o notifyOrtami) oku(yol string) string {
	b, err := os.ReadFile(filepath.Join(o.kok, yol))
	if err != nil {
		return ""
	}
	return string(b)
}

const (
	eskiTelegram = "TELEGRAM_TOKEN=1:a\nTELEGRAM_CHAT_ID=42\n"
	nabizSatiri  = "HEARTBEAT_URL=https://n.example.org/ping\nHEARTBEAT_TOKEN=" + "0123456789abcdef0123456789abcdef\n"
	yeniGmail    = "GMAIL_USER=a@example.com\nGMAIL_APP_PASSWORD=abcdefghijklmnop\nGMAIL_TO=b@example.com\n"
)

func TestNotifyConnectKeepsOtherChannels(t *testing.T) {
	o := yeniNotifyOrtami(t, eskiTelegram+nabizSatiri)
	kod, _, hata := o.kos(yeniGmail, "connect", "gmail")
	if kod != 0 {
		t.Fatalf("çıkış %d: %s", kod, hata)
	}
	if got, want := o.oku("etc/notify.conf"), eskiTelegram+nabizSatiri+yeniGmail; got != want {
		t.Fatalf("yapılandırma:\n%s\nbeklenen:\n%s", got, want)
	}
	bilgi, err := os.Stat(filepath.Join(o.kok, "etc/notify.conf"))
	if err != nil || bilgi.Mode().Perm() != 0o600 {
		t.Fatalf("izin %v (%v), beklenen 0600", bilgi.Mode().Perm(), err)
	}
	gunluk := o.oku("gunluk")
	dene, ac := strings.Index(gunluk, "dene gmail"), strings.Index(gunluk, "systemctl enable --now kadran-notify.timer")
	if dene < 0 || ac < dene {
		t.Fatalf("önce deneme, sonra zamanlayıcı beklenirdi:\n%s", gunluk)
	}
	// Yeni kanal eski imleçle başlarsa kapalı kaldığı sürenin alarmlarını topluca yollar.
	if o.oku("durum/gmail/imlec") != "" || o.oku("durum/imlec") == "" {
		t.Fatal("yalnız bağlanan kanalın eski imleci silinmeliydi")
	}
}

// Parolası yenilenen kanal kaçırdıklarını almalı: imleci silinmez.
func TestNotifyReconnectReplacesTheKeysAndKeepsTheCursor(t *testing.T) {
	o := yeniNotifyOrtami(t, " GMAIL_USER = eski@example.com\nGMAIL_APP_PASSWORD=eski\n"+eskiTelegram)
	if kod, _, hata := o.kos(yeniGmail, "connect", "gmail"); kod != 0 {
		t.Fatalf("çıkış %d: %s", kod, hata)
	}
	if got, want := o.oku("etc/notify.conf"), eskiTelegram+yeniGmail; got != want {
		t.Fatalf("yapılandırma:\n%s\nbeklenen:\n%s", got, want)
	}
	if o.oku("durum/gmail/imlec") == "" {
		t.Fatal("bağlı kanalın imleci silindi: kapalı kaldığı sürenin alarmları kaybolur")
	}
}

// Başarısız deneme sunucuda hiçbir iz bırakmaz: çalışan kurulum bozulmaz.
func TestNotifyConnectFailureChangesNothing(t *testing.T) {
	o := yeniNotifyOrtami(t, eskiTelegram)
	if err := os.WriteFile(filepath.Join(o.kok, "dene.rc"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	kod, _, hata := o.kos(yeniGmail, "connect", "gmail")
	if kod != notifySendFailed || !strings.Contains(hata, "curl=67") {
		t.Fatalf("çıkış %d, stderr %q", kod, hata)
	}
	if got := o.oku("etc/notify.conf"); got != eskiTelegram {
		t.Fatalf("yapılandırma değişti:\n%s", got)
	}
	if strings.Contains(o.oku("gunluk"), "enable") || o.oku("durum/gmail/imlec") == "" {
		t.Fatalf("başarısız deneme iz bıraktı:\n%s", o.oku("gunluk"))
	}
	kalan, _ := filepath.Glob(filepath.Join(o.kok, "etc", ".notify.*"))
	if len(kalan) != 0 {
		t.Fatalf("anahtarlı geçici dosya kaldı: %v", kalan)
	}
}

func TestNotifyConnectFindsTheTelegramChat(t *testing.T) {
	for _, tc := range []struct {
		ad, sohbetler, stdin string
		kod                  int
		chat                 string
	}{
		{"tek sohbet", "chat id: 77   (Erkan)\n", "TELEGRAM_TOKEN=1:b\n", 0, "TELEGRAM_CHAT_ID=77\n"},
		{"sohbet yok", "", "TELEGRAM_TOKEN=1:b\n", notifyNoChat, ""},
		{"birden çok", "chat id: 77   (Erkan)\nchat id: -5   (Grup)\n", "TELEGRAM_TOKEN=1:b\n", notifyManyChats, ""},
		{"verilmiş", "", "TELEGRAM_TOKEN=1:b\nTELEGRAM_CHAT_ID=-5\n", 0, "TELEGRAM_CHAT_ID=-5\n"},
	} {
		t.Run(tc.ad, func(t *testing.T) {
			o := yeniNotifyOrtami(t, "")
			if tc.sohbetler != "" {
				if err := os.WriteFile(filepath.Join(o.kok, "sohbetler"), []byte(tc.sohbetler), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			kod, _, hata := o.kos(tc.stdin, "connect", "telegram")
			if kod != tc.kod {
				t.Fatalf("çıkış %d, beklenen %d: %s", kod, tc.kod, hata)
			}
			want := ""
			if tc.kod == 0 {
				want = "TELEGRAM_TOKEN=1:b\n" + tc.chat
			}
			if got := o.oku("etc/notify.conf"); got != want {
				t.Fatalf("yapılandırma %q, beklenen %q", got, want)
			}
			if tc.kod == notifyManyChats && !strings.Contains(hata, "-5   (Grup)") {
				t.Fatalf("sohbetler listelenmedi: %q", hata)
			}
		})
	}
}

// Eski gönderici Gmail'i tanımaz ama `dene`ye Telegram'dan yanıt verirdi.
func TestNotifyRefusesAnOldOrMissingSender(t *testing.T) {
	o := yeniNotifyOrtami(t, eskiTelegram)
	if err := os.WriteFile(filepath.Join(o.kok, "eski"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"connect", "gmail"}, {"test", "telegram"}} {
		if kod, _, hata := o.kos(yeniGmail, args...); kod != notifyOldServer || !strings.Contains(hata, "kadran bootstrap") {
			t.Fatalf("%v: çıkış %d, stderr %q", args, kod, hata)
		}
	}
	if err := os.Remove(filepath.Join(o.kok, "lib/notify/kadran-notify.sh")); err != nil {
		t.Fatal(err)
	}
	if kod, _, _ := o.kos(yeniGmail, "connect", "gmail"); kod != notifyOldServer {
		t.Fatalf("gönderici yokken çıkış %d", kod)
	}
	if o.oku("gunluk") != "" || o.oku("etc/notify.conf") != eskiTelegram {
		t.Fatal("eski sunucuda bir şey değişti")
	}
}

func TestNotifyTestAndOff(t *testing.T) {
	o := yeniNotifyOrtami(t, eskiTelegram+nabizSatiri+yeniGmail)
	if kod, _, hata := o.kos("", "test", "gmail"); kod != 0 || o.oku("gunluk") != "dene gmail\n" {
		t.Fatalf("test: çıkış %d %s, günlük %q", kod, hata, o.oku("gunluk"))
	}
	if kod, _, hata := o.kos("", "off", "gmail"); kod != 0 {
		t.Fatalf("off gmail: çıkış %d %s", kod, hata)
	}
	if got := o.oku("etc/notify.conf"); got != eskiTelegram+nabizSatiri {
		t.Fatalf("öbür satırlar korunmadı:\n%s", got)
	}
	if strings.Contains(o.oku("gunluk"), "disable") {
		t.Fatal("Telegram açıkken zamanlayıcı kapatıldı")
	}
	if kod, _, _ := o.kos("", "off", "gmail"); kod != notifyNotSetUp {
		t.Fatalf("kapalı kanal: çıkış %d", kod)
	}
	if kod, _, _ := o.kos("", "test", "gmail"); kod != notifyNotSetUp {
		t.Fatalf("kapalı kanalı deneme: çıkış %d", kod)
	}
	if kod, _, hata := o.kos("", "off", "telegram"); kod != 0 {
		t.Fatalf("off telegram: çıkış %d %s", kod, hata)
	}
	// Son kanal da kapandı: zamanlayıcı durur, eski durum satırı "çalışıyor" demez.
	if !strings.Contains(o.oku("gunluk"), "systemctl disable --now kadran-notify.timer") || o.oku("run.status") != "" {
		t.Fatalf("günlük:\n%s\ndurum: %q", o.oku("gunluk"), o.oku("run.status"))
	}
	if got := o.oku("etc/notify.conf"); got != nabizSatiri {
		t.Fatalf("nabız satırları silindi: %q", got)
	}
}

// Deneme, ağa root olarak çıkmaz: göndericinin kendi kısıtlarını taşır.
func TestNotifyProbeRunsConfined(t *testing.T) {
	o := yeniNotifyOrtami(t, eskiTelegram)
	if kod, _, hata := o.kos("", "test", "telegram"); kod != 0 {
		t.Fatalf("çıkış %d: %s", kod, hata)
	}
	kisitlar := strings.Split(strings.TrimSpace(o.oku("kisitlar")), "\n")
	// systemd-run birden çok adres adını tek seferde kabul etmiyor (255'te ölçüldü,
	// K-185); burada birimin satırıyla karşılaştırmak için birleştiriliyor.
	kisitlar = append(kisitlar, birlestir("IPAddressDeny=", kisitlar))
	birim := unitOku(t, "kadran-notify.service")
	for _, k := range []string{"DynamicUser=yes", "NoNewPrivileges=yes", "ProtectSystem=strict", "ProtectHome=yes", "PrivateTmp=yes",
		"CapabilityBoundingSet=", "SystemCallFilter=@system-service", "IPAddressDeny=localhost link-local multicast", "IPAddressAllow=127.0.0.53",
		"RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX"} {
		if !strings.Contains("\n"+birim, "\n"+k+"\n") {
			t.Errorf("birimde %q yok: liste birimle ayrıştı", k)
		}
		bulundu := false
		for _, v := range kisitlar {
			bulundu = bulundu || v == k
		}
		if !bulundu {
			t.Errorf("deneme %q olmadan koşuyor: %v", k, kisitlar)
		}
	}
	for _, v := range kisitlar[:len(kisitlar)-1] {
		if strings.HasPrefix(v, "IPAddressDeny=") && strings.Contains(v, " ") {
			t.Errorf("%q systemd-run'da \"Failed to parse IP address prefix\" ile düşer", v)
		}
	}
}

// birlestir, aynı önekle ayrı ayrı verilmiş değerleri birimdeki gibi tek satıra koyar.
func birlestir(onek string, satirlar []string) string {
	var d []string
	for _, s := range satirlar {
		if v, ok := strings.CutPrefix(s, onek); ok {
			d = append(d, v)
		}
	}
	return onek + strings.Join(d, " ")
}

// Yarım kalmış bir kanal da kapatılabilir: parolası diskte unutulmaz.
func TestNotifyOffRemovesAHalfWrittenChannel(t *testing.T) {
	o := yeniNotifyOrtami(t, eskiTelegram+"GMAIL_APP_PASSWORD=abcdefghijklmnop\n")
	if kod, _, hata := o.kos("", "off", "gmail"); kod != 0 {
		t.Fatalf("çıkış %d %s", kod, hata)
	}
	if got := o.oku("etc/notify.conf"); got != eskiTelegram {
		t.Fatalf("parola kaldı:\n%s", got)
	}
}

// Aynı anda bağlanan ve kapatılan iki kanal birbirinin yazdığını ezmez.
func TestNotifyChangesWaitForEachOther(t *testing.T) {
	o := yeniNotifyOrtami(t, eskiTelegram)
	// Gmail'in denemesi sürerken Telegram kapatılıyor.
	if err := os.WriteFile(filepath.Join(o.kok, "dene.bekle"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	type sonuc struct {
		kod  int
		hata string
	}
	bagla := make(chan sonuc, 1)
	go func() {
		kod, _, hata := o.kos(yeniGmail, "connect", "gmail")
		bagla <- sonuc{kod, hata}
	}()
	for i := 0; o.oku("deniyor") == ""; i++ {
		if i > 200 {
			t.Fatal("deneme başlamadı")
		}
		time.Sleep(20 * time.Millisecond)
	}
	kapat := make(chan sonuc, 1)
	go func() {
		kod, _, hata := o.kos("", "off", "telegram")
		kapat <- sonuc{kod, hata}
	}()
	time.Sleep(300 * time.Millisecond)
	if err := os.Remove(filepath.Join(o.kok, "dene.bekle")); err != nil {
		t.Fatal(err)
	}
	if s := <-bagla; s.kod != 0 {
		t.Fatalf("bağlama: %+v", s)
	}
	if s := <-kapat; s.kod != 0 {
		t.Fatalf("kapatma: %+v", s)
	}
	if got := o.oku("etc/notify.conf"); got != yeniGmail {
		t.Fatalf("kapatılan kanal geri geldi ya da yenisi kayboldu:\n%s", got)
	}
}

func TestNotifyWebhookLifecycle(t *testing.T) {
	for ch, line := range map[string]string{
		"discord": "DISCORD_WEBHOOK_URL=https://discord.com/api/webhooks/1/GIZLI\n",
		"slack":   "SLACK_WEBHOOK_URL=https://hooks.slack.com/services/T1/B2/GIZLI\n",
	} {
		t.Run(ch, func(t *testing.T) {
			const old = eskiTelegram + yeniGmail + nabizSatiri
			o := yeniNotifyOrtami(t, old)
			rc := filepath.Join(o.kok, "dene.rc")
			if err := os.WriteFile(rc, nil, 0600); err != nil {
				t.Fatal(err)
			}
			if code, _, _ := o.kos(line, "connect", ch); code != notifySendFailed || o.oku("etc/notify.conf") != old || strings.Contains(o.oku("gunluk"), "enable") {
				t.Fatal("deneme hatasında kayıt değişti")
			}
			if err := os.Remove(rc); err != nil {
				t.Fatal(err)
			}
			if code, out, e := o.kos(line, "connect", ch); code != 0 || o.oku("etc/notify.conf") != old+line || strings.Contains(out+e+o.oku("gunluk"), "GIZLI") {
				t.Fatal("bağlama ya da gizlilik hatası")
			}
			if code, _, _ := o.kos("", "test", ch); code != 0 || !strings.HasSuffix(o.oku("gunluk"), "dene "+ch+"\n") {
				t.Fatal("yanlış kanal denendi")
			}
			for _, other := range []string{"gmail", "telegram"} {
				if code, _, _ := o.kos("", "off", other); code != 0 || strings.Contains(o.oku("gunluk"), "disable") {
					t.Fatal("zamanlayıcı erken kapandı")
				}
			}
			if code, _, _ := o.kos("", "off", ch); code != 0 || o.oku("etc/notify.conf") != nabizSatiri || !strings.Contains(o.oku("gunluk"), "disable") {
				t.Fatal("son kanal kapatılamadı")
			}
		})
	}
}
