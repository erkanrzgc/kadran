package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// ── Bildirim kanalını bağlama (K-185) ─────────────────────────────────
//
// Anahtarları yalnız root okuyor (/etc/kadran/notify.conf, 0600; K-108), bu
// yüzden onları yazan da yönetici SSH'ı: kadrand hiçbir kanalın
// anahtarını hiç görmüyor. Değerler ssh'ın standart girdisinden gider,
// argümana yazılmaz.

// Uzak betiğin çıkış kodları.
const (
	notifyOldServer  = 3
	notifyNoChat     = 4
	notifyManyChats  = 5
	notifySendFailed = 6
	notifyNotSetUp   = 7
)

const remoteNotify = `set -euo pipefail
umask 077
verb="$1"; channel="$2"
conf=/etc/kadran/notify.conf
sender=/usr/local/lib/kadran/notify/kadran-notify.sh
state=/var/lib/private/kadran-notify
case "$channel" in
telegram) keys='TELEGRAM_TOKEN|TELEGRAM_CHAT_ID'; first=TELEGRAM_TOKEN ;;
gmail)    keys='GMAIL_USER|GMAIL_APP_PASSWORD|GMAIL_TO'; first=GMAIL_USER ;;
discord)  keys=DISCORD_WEBHOOK_URL; first=$keys ;;
slack)    keys=SLACK_WEBHOOK_URL; first=$keys ;;
*) exit 2 ;;
esac

# Two changes at once would each write back the other's old lines. A probe may take 60 s.
exec 9< /etc/kadran
flock -w 90 9 || { echo "another notification change is still running on this server" >&2; exit 1; }

known="$([ -x "$sender" ] && "$sender" kanallar 2>/dev/null || true)"
if [ "$verb" != off ]; then
    case " $known " in
    *" $channel "*) ;;
    *) echo "this server's alarm sender does not know $channel yet: upgrade the server with kadran bootstrap" >&2; exit 3 ;;
    esac
fi

others() { [ ! -e "$conf" ] || grep -vE "^[[:space:]]*($keys)[[:space:]]*=" "$conf" || [ $? -eq 1 ]; }
is_set() { [ -e "$conf" ] && grep -qE "^[[:space:]]*$first[[:space:]]*=[[:space:]]*[^[:space:]]" "$conf"; }
has_keys() { [ -e "$conf" ] && grep -qE "^[[:space:]]*($keys)[[:space:]]*=" "$conf"; }

# probe <config> <mode…>: the sender under the limits of its own unit, not as root.
probe() {
    local file="$1"; shift
    systemd-run --quiet --wait --pipe --collect -p DynamicUser=yes -p "LoadCredential=notify:$file" \
        -p NoNewPrivileges=yes -p ProtectSystem=strict -p ProtectHome=yes -p PrivateTmp=yes \
        -p CapabilityBoundingSet= -p SystemCallFilter=@system-service \
        -p IPAddressDeny=localhost -p IPAddressDeny=link-local -p IPAddressDeny=multicast -p IPAddressAllow=127.0.0.53 \
        -p "RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX" -p RuntimeMaxSec=60 \
        "$sender" "$@" </dev/null
}

# A channel that comes back must not send everything it missed while it was off.
forget() {
    if [ "$channel" = telegram ]; then
        rm -f "$state/imlec" "$state/servis-imlec" "$state/servisler" "$state/son-gonderim"
    else
        rm -rf "${state:?}/$channel"
    fi
}

case "$verb" in
connect)
    tmp="$(mktemp /etc/kadran/.notify.XXXXXX)"
    trap 'rm -f "$tmp"' EXIT
    { others; cat; } > "$tmp"
    if [ "$channel" = telegram ] && ! grep -q '^TELEGRAM_CHAT_ID=' "$tmp"; then
        chats="$(probe "$tmp" sohbet-bul)" || exit 4
        [ "$(printf '%s\n' "$chats" | wc -l)" -eq 1 ] || { printf '%s\n' "$chats" >&2; exit 5; }
        id="$(printf '%s\n' "$chats" | sed -nE 's/^chat id: (-?[0-9]+)( .*)?$/\1/p')"
        [ -n "$id" ] || exit 4
        printf 'TELEGRAM_CHAT_ID=%s\n' "$id" >> "$tmp"
    fi
    probe "$tmp" dene "$channel" >&2 || exit 6
    is_set || forget
    chown root:root "$tmp"
    mv -f "$tmp" "$conf"
    systemctl enable --now kadran-notify.timer >&2
    ;;
test)
    is_set || exit 7
    probe "$conf" dene "$channel" >&2 || exit 6
    ;;
off)
    has_keys || exit 7
    tmp="$(mktemp /etc/kadran/.notify.XXXXXX)"
    trap 'rm -f "$tmp"' EXIT
    others > "$tmp"
    chown root:root "$tmp"
    mv -f "$tmp" "$conf"
    forget
    if ! grep -qE '^[[:space:]]*(TELEGRAM_TOKEN|GMAIL_USER|DISCORD_WEBHOOK_URL|SLACK_WEBHOOK_URL)[[:space:]]*=[[:space:]]*[^[:space:]]' "$conf"; then
        systemctl disable --now kadran-notify.timer >&2
        rm -f /run/kadran-notify.status
    fi
    ;;
*) exit 2 ;;
esac`

// NotifyChannel, Kadran'ın bildirim gönderebildiği bir hizmet.
type NotifyChannel string

// Göndericinin tanıdığı kanallar (deploy/notify/kadran-notify.sh, TANINAN_KANALLAR).
const (
	NotifyTelegram NotifyChannel = "telegram"
	NotifyGmail    NotifyChannel = "gmail"
	NotifyDiscord  NotifyChannel = "discord"
	NotifySlack    NotifyChannel = "slack"
)

// webhook, kanalın anahtarı bir gelen webhook adresi mi?
func (ch NotifyChannel) webhook() bool { return ch == NotifyDiscord || ch == NotifySlack }

// TelegramSettings, bir Telegram kanalı. ChatID boşsa sunucu bota yazan tek
// sohbeti kendisi bulur.
type TelegramSettings struct{ Token, ChatID string }

// GmailSettings, bir Gmail kanalı. AppPassword hesap parolası DEĞİL,
// Google'ın verdiği 16 harfli uygulama parolasıdır.
type GmailSettings struct{ User, AppPassword, To string }

// Biçimler göndericinin `yapilandirma_oku`sundakiyle aynı: burada geçen
// orada reddedilirse kullanıcı sebebi ancak sunucu günlüğünde görürdü.
var (
	telegramToken  = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)
	telegramChat   = regexp.MustCompile(`^-?[0-9]+$`)
	gmailAddress   = regexp.MustCompile(`^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$`)
	discordURL     = regexp.MustCompile(`^https://discord(app)?\.com/api/webhooks/[0-9]+/[A-Za-z0-9_-]+$`)
	slackURL       = regexp.MustCompile(`^https://hooks\.slack\.com/services/T[A-Z0-9]+/B[A-Z0-9]+/[A-Za-z0-9_-]+$`)
	gmailAppSecret = regexp.MustCompile(`^[a-z]{16}$`)
)

func (t TelegramSettings) lines() (string, error) {
	if !telegramToken.MatchString(t.Token) {
		return "", errors.New("that is not a bot token: @BotFather gives one that looks like 123456789:ABC…")
	}
	if t.ChatID == "" {
		return "TELEGRAM_TOKEN=" + t.Token + "\n", nil
	}
	if !telegramChat.MatchString(t.ChatID) {
		return "", errors.New("the chat id must be a number (a group's id starts with -)")
	}
	return "TELEGRAM_TOKEN=" + t.Token + "\nTELEGRAM_CHAT_ID=" + t.ChatID + "\n", nil
}

func (g GmailSettings) lines() (string, error) {
	if !gmailAddress.MatchString(g.User) || !gmailAddress.MatchString(g.To) {
		return "", errors.New("that is not an e-mail address")
	}
	// Google parolayı dörtlü gruplar hâlinde gösteriyor.
	secret := strings.ReplaceAll(g.AppPassword, " ", "")
	if !gmailAppSecret.MatchString(secret) {
		return "", errors.New("that is not an app password: it has 16 letters and comes from " +
			"https://myaccount.google.com/apppasswords (never use your account password here)")
	}
	return "GMAIL_USER=" + g.User + "\nGMAIL_APP_PASSWORD=" + secret + "\nGMAIL_TO=" + g.To + "\n", nil
}

// ConnectTelegram, botu bağlar: deneme mesajı gitmezse sunucuda bir şey değişmez.
func ConnectTelegram(ctx context.Context, opts KeyOptions, t TelegramSettings) error {
	lines, err := t.lines()
	if err != nil {
		return err
	}
	return runNotify(ctx, opts, "connect", NotifyTelegram, lines)
}

// ConnectGmail, Gmail'i bağlar: deneme e-postası gitmezse sunucuda bir şey değişmez.
func ConnectGmail(ctx context.Context, opts KeyOptions, g GmailSettings) error {
	lines, err := g.lines()
	if err != nil {
		return err
	}
	return runNotify(ctx, opts, "connect", NotifyGmail, lines)
}

func webhookLines(ch NotifyChannel, url string) (string, error) {
	switch {
	case ch == NotifyDiscord && discordURL.MatchString(url):
		return "DISCORD_WEBHOOK_URL=" + url + "\n", nil
	case ch == NotifySlack && slackURL.MatchString(url):
		return "SLACK_WEBHOOK_URL=" + url + "\n", nil
	default:
		return "", errors.New("invalid incoming webhook URL: copy the full URL from the selected service without query parameters")
	}
}

// ConnectWebhook, adresi yalnız yönetici bağlantısının standart girdisine verir.
func ConnectWebhook(ctx context.Context, opts KeyOptions, ch NotifyChannel, url string) error {
	lines, err := webhookLines(ch, url)
	if err != nil {
		return err
	}
	return runNotify(ctx, opts, "connect", ch, lines)
}

// SendTestNotification, bağlı bir kanala deneme mesajı gönderir.
func SendTestNotification(ctx context.Context, opts KeyOptions, ch NotifyChannel) error {
	return runNotify(ctx, opts, "test", ch, "")
}

// DisconnectNotify, kanalın anahtarlarını sunucudan siler; son kanalsa
// zamanlayıcıyı da kapatır.
func DisconnectNotify(ctx context.Context, opts KeyOptions, ch NotifyChannel) error {
	return runNotify(ctx, opts, "off", ch, "")
}

func runNotify(ctx context.Context, opts KeyOptions, verb string, ch NotifyChannel, stdin string) error {
	if err := opts.validate(); err != nil {
		return err
	}
	var stderr bytes.Buffer
	o := opts.options()
	o.Stderr = &stderr
	// Zorlanmış komutlu bir hesap (ssh yapılandırmasındaki bir takma ad da
	// olabilir) anahtarı betik yerine kadrand'ın soketine taşırdı.
	if stdin != "" {
		if err := checkPrivilege(ctx, o); err != nil {
			return err
		}
	}
	code, err := sshRun(ctx, o, privileged(o, remoteNotify, verb, string(ch)), strings.NewReader(stdin), io.Discard)
	if err != nil {
		return fmt.Errorf("notify %s: %w", verb, err)
	}
	msg := strings.TrimSpace(stderr.String())
	// Uzak uç girdiyi hataya geri yazsa bile adresi göstermeyelim.
	if ch.webhook() {
		if _, url, ok := strings.Cut(strings.TrimSpace(stdin), "="); ok && url != "" {
			msg = strings.ReplaceAll(msg, url, "[hidden]")
		}
	}
	return notifyError(ch, opts.Sudo, code, msg)
}

var errBotToken = errors.New("this bot token is unknown to Telegram: copy it again from @BotFather")

// notifyError, uzak betiğin çıkışını kullanıcının yapacağı şeye çevirir.
func notifyError(ch NotifyChannel, sudo bool, code int, msg string) error {
	switch code {
	case 0:
		return nil
	case notifyOldServer:
		return errors.New(msg)
	case notifyNoChat:
		if strings.Contains(msg, "http=401") || strings.Contains(msg, "http=404") {
			return errBotToken
		}
		return fmt.Errorf("no chat found: send your bot any message in Telegram, then run this again (%s)", msg)
	case notifyManyChats:
		return fmt.Errorf("several chats wrote to this bot; run this again with -chat and one of these ids:\n%s", msg)
	case notifySendFailed:
		return sendFailure(ch, msg)
	case notifyNotSetUp:
		return fmt.Errorf("%s is not connected on this server", ch)
	default:
		return remoteFailure("notify", sudo, code, msg)
	}
}

// sendFailure, gitmeyen deneme mesajının sebebi.
func sendFailure(ch NotifyChannel, msg string) error {
	switch {
	case ch == NotifyGmail && strings.Contains(msg, "curl=67"):
		return errors.New("the address or the app password was rejected by Gmail: create a new one at " +
			"https://myaccount.google.com/apppasswords")
	case ch == NotifyTelegram && (strings.Contains(msg, "http=401") || strings.Contains(msg, "http=404")):
		return errBotToken
	case ch.webhook() && (strings.Contains(msg, "http=401") || strings.Contains(msg, "http=403") || strings.Contains(msg, "http=404")):
		return fmt.Errorf("%s refused this webhook URL: it was deleted or copied incompletely. Copy it again or create a new one", ch)
	case ch.webhook() && strings.Contains(msg, "http=000"):
		return fmt.Errorf("%s could not be reached from the server", ch)
	default:
		return fmt.Errorf("the test message could not be sent: %s", msg)
	}
}
