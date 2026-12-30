package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/bootstrap"
)

// ── `kadran notify`: bildirim kanalları (K-185, K-190) ───────────
//
// Anahtarları sunucuda yalnız root okuyor, bu yüzden komut `key` gibi
// bootstrap'ın yetki yolunu kullanıyor. Gizli değerler sorulur, bayrak
// değildir: kabuk geçmişine ve süreç listesine düşerdi.

const notifyUsage = "usage:\n" +
	"  kadran notify telegram [-chat id] [-sudo] root@server\n" +
	"  kadran notify gmail    [-to address] [-sudo] root@server\n" +
	"  kadran notify discord  [-sudo] root@server\n" +
	"  kadran notify slack    [-sudo] root@server\n" +
	"  kadran notify test     [-sudo] <telegram|gmail|discord|slack> root@server\n" +
	"  kadran notify off      [-sudo] <telegram|gmail|discord|slack> root@server"

// notifyTimeout: en çok iki deneme koşusu (sohbeti bulma, deneme mesajı).
const notifyTimeout = 3 * time.Minute

// notifier, sunucudaki bildirim işlemleri; testler sahtesini koyuyor.
type notifier interface {
	ConnectTelegram(ctx context.Context, opts bootstrap.KeyOptions, t bootstrap.TelegramSettings) error
	ConnectGmail(ctx context.Context, opts bootstrap.KeyOptions, g bootstrap.GmailSettings) error
	ConnectWebhook(ctx context.Context, opts bootstrap.KeyOptions, ch bootstrap.NotifyChannel, url string) error
	Test(ctx context.Context, opts bootstrap.KeyOptions, ch bootstrap.NotifyChannel) error
	Off(ctx context.Context, opts bootstrap.KeyOptions, ch bootstrap.NotifyChannel) error
}

type realNotifier struct{}

func (realNotifier) ConnectTelegram(ctx context.Context, o bootstrap.KeyOptions, t bootstrap.TelegramSettings) error {
	return bootstrap.ConnectTelegram(ctx, o, t)
}

func (realNotifier) ConnectGmail(ctx context.Context, o bootstrap.KeyOptions, g bootstrap.GmailSettings) error {
	return bootstrap.ConnectGmail(ctx, o, g)
}

func (realNotifier) ConnectWebhook(ctx context.Context, o bootstrap.KeyOptions, ch bootstrap.NotifyChannel, url string) error {
	return bootstrap.ConnectWebhook(ctx, o, ch, url)
}

func (realNotifier) Test(ctx context.Context, o bootstrap.KeyOptions, ch bootstrap.NotifyChannel) error {
	return bootstrap.SendTestNotification(ctx, o, ch)
}

func (realNotifier) Off(ctx context.Context, o bootstrap.KeyOptions, ch bootstrap.NotifyChannel) error {
	return bootstrap.DisconnectNotify(ctx, o, ch)
}

func (c *cli) notifier() notifier {
	if c.notify != nil {
		return c.notify
	}
	return realNotifier{}
}

// channelNames, kanalın kullanıcıya görünen adı.
var channelNames = map[bootstrap.NotifyChannel]string{
	bootstrap.NotifyTelegram: "Telegram",
	bootstrap.NotifyGmail:    "Gmail",
	bootstrap.NotifyDiscord:  "Discord",
	bootstrap.NotifySlack:    "Slack",
}

// CheckSecretArgs, yanlışlıkla komuta yapıştırılmış webhook adresini ya da
// GitLab anahtarını, konsol geçmişi yazılmadan ve CLI bayrakları
// ayrıştırılmadan reddeder.
func CheckSecretArgs(args []string) error {
	if len(args) == 0 {
		return nil
	}
	for _, arg := range args[1:] {
		a := strings.ToLower(arg)
		switch {
		case args[0] == "notify" && (strings.Contains(a, "https://") || strings.Contains(a, "http://")):
			return errors.New("enter the webhook URL only at the hidden prompt")
		case args[0] == "gitlab" && strings.Contains(a, "glpat-"):
			return errors.New("enter the GitLab token only at the hidden prompt")
		}
	}
	return nil
}

func (c *cli) runNotify(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return c.usageError("%s", notifyUsage)
	}
	switch args[0] {
	case "telegram":
		return c.runNotifyTelegram(ctx, args[1:])
	case "gmail":
		return c.runNotifyGmail(ctx, args[1:])
	case "discord", "slack":
		return c.runNotifyWebhook(ctx, bootstrap.NotifyChannel(args[0]), args[1:])
	case "test":
		return c.runNotifyChannel(ctx, "test", args[1:])
	case "off":
		return c.runNotifyChannel(ctx, "off", args[1:])
	default:
		return c.usageError("unknown notify subcommand %q — telegram, gmail, discord, slack, test or off", args[0])
	}
}

// notifyTarget, son argümanı root yetkili SSH hedefi olarak çözer.
func (c *cli) notifyTarget(raw string, sudo bool) (bootstrap.KeyOptions, error) {
	if err := c.checkServerTarget(raw); err != nil {
		return bootstrap.KeyOptions{}, err
	}
	opts, err := rootTarget("notify", raw, sudo, c.notify != nil || c.command != nil)
	opts.Command = c.command
	return opts, err
}

// notifyConnectOpts, bağlama komutlarının bayrak değerleri. to: Gmail'de
// alıcı, Telegram'da sohbet kimliği.
type notifyConnectOpts struct {
	to   *string
	sudo *bool
}

func (c *cli) notifyTelegramFlags() (*flag.FlagSet, *notifyConnectOpts) {
	fs := c.newFlagSet("notify telegram")
	to := fs.String("chat", "", "chat id to write to (default: the one chat that wrote to the bot)")
	return fs, &notifyConnectOpts{to: to, sudo: sudoFlag(fs)}
}

func (c *cli) notifyGmailFlags() (*flag.FlagSet, *notifyConnectOpts) {
	fs := c.newFlagSet("notify gmail")
	to := fs.String("to", "", "address that receives the alarms (default: the same Gmail address)")
	return fs, &notifyConnectOpts{to: to, sudo: sudoFlag(fs)}
}

func (c *cli) notifyChannelFlags(name string) (*flag.FlagSet, *bool) {
	fs := c.newFlagSet("notify " + name)
	return fs, sudoFlag(fs)
}

func sudoFlag(fs *flag.FlagSet) *bool {
	return fs.Bool("sudo", false, "through the target user's PASSWORDLESS sudo (never asks for a password)")
}

func (c *cli) runNotifyTelegram(ctx context.Context, args []string) int {
	fs, o := c.notifyTelegramFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 1 {
		return c.argCountError("%s", notifyUsage)
	}
	opts, err := c.notifyTarget(fs.Arg(0), *o.sudo)
	if err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.stderr, "In Telegram, create a bot with @BotFather (/newbot) and send your new bot any message.")
	token, err := c.promptSecret("bot token")
	if err != nil {
		return c.fail(err)
	}
	ctx, cancel := context.WithTimeout(ctx, notifyTimeout)
	defer cancel()
	if err := c.notifier().ConnectTelegram(ctx, opts, bootstrap.TelegramSettings{Token: token, ChatID: *o.to}); err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.stdout, "Telegram is connected: a test message was sent. Alarms arrive within about a minute.")
	return ExitOK
}

func (c *cli) runNotifyGmail(ctx context.Context, args []string) int {
	fs, o := c.notifyGmailFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 1 {
		return c.argCountError("%s", notifyUsage)
	}
	opts, err := c.notifyTarget(fs.Arg(0), *o.sudo)
	if err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.stderr, "Kadran needs an app password, not your account password. Create one at\n"+
		"https://myaccount.google.com/apppasswords (2-Step Verification must be on).")
	user, err := c.prompt("Gmail address")
	if err != nil {
		return c.fail(err)
	}
	secret, err := c.promptSecret("app password")
	if err != nil {
		return c.fail(err)
	}
	to := *o.to
	if to == "" {
		to = user
	}
	ctx, cancel := context.WithTimeout(ctx, notifyTimeout)
	defer cancel()
	if err := c.notifier().ConnectGmail(ctx, opts, bootstrap.GmailSettings{User: user, AppPassword: secret, To: to}); err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.stdout, "Gmail is connected: a test e-mail was sent. Alarms arrive within about a minute.")
	return ExitOK
}

func (c *cli) runNotifyWebhook(ctx context.Context, ch bootstrap.NotifyChannel, args []string) int {
	fs, sudo := c.notifyChannelFlags(string(ch))
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 1 {
		return c.argCountError("%s", notifyUsage)
	}
	opts, err := c.notifyTarget(fs.Arg(0), *sudo)
	if err != nil {
		return c.fail(err)
	}
	name := channelNames[ch]
	url, err := c.promptSecret(name + " incoming webhook URL")
	if err != nil {
		return c.fail(err)
	}
	ctx, cancel := context.WithTimeout(ctx, notifyTimeout)
	defer cancel()
	if err := c.notifier().ConnectWebhook(ctx, opts, ch, url); err != nil {
		return c.fail(err)
	}
	fmt.Fprintf(c.stdout, "%s is connected: a test message was sent. Alarms arrive within about a minute.\n", name)
	return ExitOK
}

func (c *cli) runNotifyChannel(ctx context.Context, verb string, args []string) int {
	fs, sudo := c.notifyChannelFlags(verb)
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 2 {
		return c.argCountError("%s", notifyUsage)
	}
	ch := bootstrap.NotifyChannel(fs.Arg(0))
	name, ok := channelNames[ch]
	if !ok {
		return c.usageError("unknown channel %q — telegram, gmail, discord or slack", fs.Arg(0))
	}
	opts, err := c.notifyTarget(fs.Arg(1), *sudo)
	if err != nil {
		return c.fail(err)
	}
	ctx, cancel := context.WithTimeout(ctx, notifyTimeout)
	defer cancel()
	if verb == "off" {
		if err := c.notifier().Off(ctx, opts, ch); err != nil {
			return c.fail(err)
		}
		fmt.Fprintf(c.stdout, "%s is off: its keys were deleted from the server.\n", name)
		return ExitOK
	}
	if err := c.notifier().Test(ctx, opts, ch); err != nil {
		return c.fail(err)
	}
	fmt.Fprintf(c.stdout, "A test message was sent through %s.\n", name)
	return ExitOK
}
