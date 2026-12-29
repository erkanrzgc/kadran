# Alarm delivery (Telegram, Gmail, Discord, Slack)

kadrand detects alarms but cannot send them anywhere: it runs with
`IPAddressDeny=any`, on purpose. This unit reads the alarms from kadrand's
journal and forwards them to the channels you set up. It also reports when a core service
(kadrand, kadran-exec, kadran-caddy) crashes or stops. Details and
measurements: `docs/decisions.md`, K-108, K-110, K-185 and K-190.

## What gets sent

| event | source |
|---|---|
| 🔴 CRITICAL / 🟡 WARNING opened | kadrand `msg=ALARM state=opened` |
| 🔴 WORSE | `state=escalated` |
| ✅ RESOLVED | `state=closed` |
| 🔴 UNIT FAILED | `OnFailure=` — currently `kadran-offsite.service` |
| 🟠 CRASHED | a core service crashed (systemd's "Failed with result" event) |
| 🔴 CRASH LOOP | still crashing at the next check; no new message while the loop lasts |
| 🔴 NOT RUNNING | no process for two checks in a row (`exit 0`, `stop`, gave up) |
| ✅ RECOVERED / RUNNING AGAIN | the crash or the stop is over |

The channels run side by side and do not wait for each other: if one fails or is
slow, the others still get the event, and the failed one gets it later.

Delay is at most ~1 minute. If sending fails, the event is NOT lost; the
next run tries again.

Alarm lines written before K-150 used Turkish keys (`durum=acildi` and so
on). The sender still reads them, so events written just before an upgrade
are delivered too.

Service messages carry only systemd's fields (result: `signal`,
`exit-code`, `oom-kill`…). The service's own output, such as a panic
message, is not sent.

## Security model

- The sender is NOT `kadran`; it is a temporary user for each run
  (`DynamicUser`).
- The token file is `0600 root:root`. systemd reads it as root and hands it
  only to this unit (`LoadCredential`). **kadrand cannot read the token**;
  even a compromised kadrand cannot send messages in your name.
- The same holds for the Gmail app password. The mail goes to
  `smtp.gmail.com:587`, always encrypted.
- A Discord or Slack webhook URL is a secret too: whoever has it can post to that
  channel. Only `https://discord.com/api/webhooks/…` (or `discordapp.com`) and
  `https://hooks.slack.com/services/…` are accepted, redirects are not followed, and
  the URL never appears in arguments, logs or errors. `@everyone`, `@here` and
  `<!channel>` in an alarm text notify nobody.
- `/run/kadran-notify.status` shows the time of the last run and, per channel,
  the result and the last delivery. It holds no address, chat id or secret.
- Network: outbound only. The server itself (localhost), link-local addresses
  and multicast are closed; the DNS resolver is the only exception (K-107).
  Private ranges such as 10.0.0.0/8 stay open, as for any outbound service.
- ⚠ The sender can read the whole system journal (`systemd-journal` group).
  A deliberate trade-off; the reasoning is in the unit file.

## Setup

The short way, from your own computer (CLI v0.28 or newer, server upgraded to the same version):

```bash
kadran notify telegram root@your-server   # asks for the bot token, finds the chat by itself
kadran notify gmail root@your-server      # asks for the address and a Google app password
kadran notify discord root@your-server    # asks for the webhook URL
kadran notify slack root@your-server      # asks for the webhook URL
kadran notify test gmail root@your-server
kadran notify off telegram root@your-server
```

Add `-sudo` for a user with passwordless sudo. The keys are typed at a hidden prompt and travel
through ssh's standard input, never as an argument. A test message is sent first; if it fails,
nothing on the server changes. The steps below do the same by hand.

### 1. Create a bot (in Telegram)

1. Message **@BotFather** in Telegram → `/newbot` → give it a name.
2. Copy the token it gives you (`123456789:ABC…`). **Do not share it.**
3. Send your new bot any message from Telegram (for example `hello`).
   A bot can only message you after you have written to it first.

### 2. Put the token on the server (root)

```bash
sudo install -m 0600 -o root -g root /dev/null /etc/kadran/notify.conf
sudo nano /etc/kadran/notify.conf
```

```ini
TELEGRAM_TOKEN=123456789:ABC…
TELEGRAM_CHAT_ID=
```

For Gmail, add these lines (with or without the Telegram ones). Google shows
the 16-letter app password only once and only for accounts with 2-Step
Verification: <https://myaccount.google.com/apppasswords>. Never put your
account password here.

```ini
GMAIL_USER=you@gmail.com
GMAIL_APP_PASSWORD=abcd efgh ijkl mnop
GMAIL_TO=you@gmail.com
```

For Discord: channel settings → Integrations → Webhooks → New Webhook → Copy
Webhook URL. For Slack: create an app at <https://api.slack.com/apps>, turn on
Incoming Webhooks, add one to a channel and copy its URL. Both need Python 3 on the
server, which Debian and Ubuntu cloud images have.

```ini
DISCORD_WEBHOOK_URL=https://discord.com/api/webhooks/…
SLACK_WEBHOOK_URL=https://hooks.slack.com/services/…
```

### 3. Find the chat id (Telegram)

```bash
sudo /usr/local/lib/kadran/notify/kadran-notify.sh sohbet-bul
```

Put the number from `chat id: 123456789` on the `TELEGRAM_CHAT_ID=` line.

### 4. Test it — with the real unit

```bash
sudo systemctl start kadran-notify-failure@test.service
```

A "UNIT FAILED — test" message should arrive in every channel you set up. This is an
end-to-end test under the real unit's restrictions (temporary user,
credential, network).

### 5. Turn it on

```bash
sudo systemctl enable --now kadran-notify.timer
```

The first run sets the cursor to "now"; alarms from before the setup are not
sent.

## Known limits

- **If the sender itself goes down**, nothing on the server catches it. The
  external heartbeat check ([`deploy/nabiz`](../nabiz/README.md), K-109)
  reports when it has heard nothing for 15 minutes.
- **A hang is caught only in kadrand.** kadrand has `WatchdogSec` (K-115) and
  systemd restarts it when it stops reporting liveness; that restart is sent
  as 🟠 CRASHED (`watchdog`). kadran-exec and kadran-caddy have no watchdog:
  a hung process keeps running and looks "running".
- Stopping a core service for maintenance for more than two minutes also
  produces a "🔴 NOT RUNNING" message. That is correct: the service really is
  not running.
- `kadran bootstrap` installs the script and the units on every server and
  refreshes them on every upgrade, but never turns the timer on or off
  (K-138, K-185). Older versions installed them only where they already were.
