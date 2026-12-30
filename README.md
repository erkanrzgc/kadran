<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/kadran-wordmark.svg" />
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/kadran-wordmark-dark.svg" />
  <img src="docs/assets/kadran-wordmark-dark.svg" alt="KΛDRΛN" width="480" />
</picture>

### Self-hosted Git deployments, with a control panel that never runs as root.

[![CI](https://github.com/erkanrzgc/kadran/actions/workflows/ci.yml/badge.svg)](https://github.com/erkanrzgc/kadran/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/erkanrzgc/kadran?color=F59E0B)](https://github.com/erkanrzgc/kadran/releases)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache_2.0-0E1116.svg)](LICENSE)
[![Go 1.26.12+](https://img.shields.io/badge/Go-1.26.12%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/dl/)

[Quick start](#quick-start) · [Why](#why-kadran) · [Features](#what-it-does) · [Security model](#security-model) · [Upgrading](#upgrading-from-v030) · [Known gaps](#known-gaps)

</div>

---

> [!NOTE]
> **Pre-release.** The core deployment loop is complete and serves a real site on a live
> server. App databases and Redis servers are tested against real Docker but have not run on
> a live server yet. Kadran is maintained by one person, some server-side messages are still in
> Turkish, and the [known gaps](#known-gaps) matter for production use. Read them first.
>
> The project was called Panely until October 2026. Since v0.4.0 every name on the server
> is `kadran` too, and `bootstrap` migrates an existing install in place
> ([Upgrading](#upgrading-from-v030)).

## Why Kadran

Coolify, Dokploy, CapRover and friends do their job well. Kadran exists because of one
design decision they all share and Kadran rejects:

**Every mainstream self-hosted panel gives itself the Docker socket.**

Access to `/var/run/docker.sock` is root access, not "almost root". Anyone holding it can
start a `--privileged` container, bind-mount `/` and write to the host as uid 0. So **any
remote code execution bug in the panel is a full host compromise**, including one in a
template, a webhook parser or a transitive npm dependency.

Kadran takes the opposite approach. The panel daemon is unprivileged and cannot reach
Docker at all. Everything privileged happens in a separate, deliberately small binary that
accepts only typed, schema-whitelisted requests. CI enforces that binary's size as a hard
budget.

This is not a feature. It is the reason the project exists.

<table>
<tr>
<td width="25%" valign="top">

**Never root**

The daemon runs as its own user, outside the `docker` group, with no capabilities and no
network access.

</td>
<td width="25%" valign="top">

**The schema is the whitelist**

There is no `privileged` field, no host path, no free-form argv. A compromised daemon
cannot even encode the request.

</td>
<td width="25%" valign="top">

**No open control port**

The control plane listens on unix sockets only. The way in is sshd and a key bound to a
forced command.

</td>
<td width="25%" valign="top">

**Measured, not asserted**

Every claim here has a test or a measurement on a real server, recorded in
[`docs/decisions.md`](docs/decisions.md).

</td>
</tr>
</table>

## Quick start

```bash
# 1. Install the client, without sudo (Windows: see Install)
curl -fsSL https://raw.githubusercontent.com/erkanrzgc/kadran/main/scripts/get-kadran.sh | sh

# 2. Install on a server: once, as root or with passwordless sudo
kadran bootstrap root@your-server

# 3. Deploy: day to day, as the unprivileged kadran-client user
kadran app create -repo github.com/you/site -domain site.example.com -port 8080 site kadran-client@your-server
kadran deploy site kadran-client@your-server
```

If the installer says its directory is not on your `PATH`, run the line it prints. Connect to the
server once with plain `ssh` before step 2, to check and accept its host key: Kadran never prompts,
so an unknown host key stops it.

**Desktop app (Windows 10/11, 64-bit, from v0.19.0).** Download
[`Kadran-Setup.exe`](https://github.com/erkanrzgc/kadran/releases/latest/download/Kadran-Setup.exe) and run it.
It installs for your account only and needs no administrator rights. The file is not code-signed yet, so
Windows may warn about an unknown publisher; the [desktop guide](docs/guides/desktop.md#kurulum) shows how to
compare it with the release's `SHA256SUMS` first. The app manages servers; `bootstrap` still runs in the CLI.

Point the domain's DNS at the server first, so that Let's Encrypt can reach it. [Domain setup guide](docs/guides/domains.md) covers ~50 DNS hosts step by step. The
[install guide](#install) covers requirements, the `-sudo` mode and what `bootstrap`
checks on the way.

## What it does

The existing server measurements are in [`docs/decisions.md`](docs/decisions.md).
Current desktop/proxy/lifecycle changes have separate local regression evidence in
the [quality completion record](docs/quality/2026-10-11-completion.md).

| Capability | Notes |
|---|---|
| **Git → container deploys** | Builds a commit's `Dockerfile`. Public Git by default; [private GitHub repositories](docs/guides/private-git.md) connect with `kadran github connect` (device flow, read-only, selected repositories) |
| **Blue-green releases** | Traffic moves only after the new release answers its HTTP health check |
| **Rollback** | Back to the previous release without rebuilding: ~18 s end to end, 55 of 55 probes returned `200` during the switch |
| **Automatic HTTPS** | Let's Encrypt through a custom Caddy build with no file server compiled in. Atomic config reloads. A restarted or crashed proxy gets its routes back within 10 s (measured before the typed proxy broker of K-143: 3 s after a restart, 7 s after a crash; not yet re-measured with the broker) |
| **Ready-made services** | Browse with `kadran service list`, attach a private database with `kadran service add blog mysql`, or remove it with `kadran service remove blog mysql` and keep its data |
| **Live logs** | `kadran logs -f <app>`, `-part mysql` for a side service; container logs are capped at 3 × 10 MiB |
| **Live traffic** | The desktop's Traffic page: requests per second, errors, answer time, most opened pages and visitors' IP addresses for the last minute. Counted in the proxy's memory (about 2 µs per request, measured), never written to disk; addresses are collected only while the page shows them and up to 30 s after |
| **Health supervisor** | Restarts failed releases with backoff and works without a connected client. After a reboot the apps come back on their own (sites answer ~19 s after the kernel boots) |
| **Hang detection** | If the daemon's loops stall or its database pool runs dry, it stops pinging systemd's watchdog (`WatchdogSec=60s`); systemd restarts it and a goroutine dump lands in the journal. Measured under real systemd in CI (K-115) |
| **Scaling, env vars, volumes** | `app update -replicas/-env/-volume`. Volumes are mounted `nodev,nosuid` |
| **Pruning** | Removes old releases' containers and always keeps the rollback target |
| **Backups** | Hourly SQLite snapshots with a tested restore path. Optional [encrypted offsite copy](deploy/offsite/README.md) with `age` public-key encryption: the server cannot decrypt its own past backups |
| **Volume backups** *(optional)* | Nightly, encrypted before anything leaves the unit. It can read every volume but has no network and no sockets. An archive restored from R2 on another machine matched the original file for file (owner, mode, checksum) |
| **Alarms** | Heal exhausted, backup failed, proxy not reconciled, low disk. Edge-triggered and persisted, so a restart does not fire them again. `kadran alarms` and the journal |
| **Alarm delivery** *(optional)* | Alarms, offsite failures and core-service crashes go to [Telegram, Gmail, Discord or Slack](deploy/notify/README.md). The daemon still has no network and cannot read their keys. A real alarm arrived within 34 s; a killed daemon was reported in 69 s while the site answered 937 of 937 requests |
| **Security checks** | Rejected SSH sign-ins, whether fail2ban really blocks, waiting updates and listening ports, for every server. [Details](#security-checks) |
| **Heartbeat** *(optional)* | A free-tier Cloudflare Worker ([`deploy/nabiz`](deploy/nabiz/README.md)) tells you when the alarm sender goes silent for 15 minutes, meaning it or the whole server is down |
| **Audit log** | Hash-chained, append-only logs on both sides of the privilege boundary. `kadran audit verify` checks both |
| **Sleep idle apps** | `kadran app update -sleep-after 30m blog` stops the app and its side services when idle. The next visit wakes them up. Off by default. |
| **Automatic deploys** | [Watch a GitHub branch](#automatic-deploys-from-github) for new commits without a workflow or webhook. Off by default. |
| **CI deploys** | Deploy-only SSH keys scoped to named apps and a [GitHub Actions example](#continuous-deployment) |
| **Glass desktop management** | Apps, definitions, release history, deploy/rollback, bounded log snapshots, alarms, control-database backups, every app's Postgres and Redis, and audit details, starting from a card for every saved server. English/Turkish; light and dark themes, both with a glass sidebar that shows your desktop blurred behind it and content on opaque panels. [Download for Windows](https://github.com/erkanrzgc/kadran/releases/latest/download/Kadran-Setup.exe) (from v0.19.0) or build it in `desktop/`. [Desktop guide](docs/guides/desktop.md) |
| **Desktop console** | A floating panel (Ctrl+`) that runs the CLI's own commands. Each command is a block with its server, duration, result and copyable output, and the console suggests commands as you type. Reads run directly, changes and dangerous commands go through the same native confirmation as the buttons, root commands stay off until you enable them, and `totp enable` shows its secret in a card that is never saved. It is not a shell |
| **Typed proxy boundary** | Rootless `kadran-proxy` accepts only bounded domain/IP/port route sets. The daemon cannot reach raw Caddy admin or request file placeholders. [Upgrade guide](docs/guides/quality-upgrade.md) |
| **Serialized application operations** | Same-app deploy, rollback, update, delete, prune and heal share a cancelable queue; independent apps proceed separately. Health probes must finish reading the response body |

## Install

<details>
<summary><b>Requirements</b></summary>

- **Server:** Linux with systemd, OpenSSH and Docker Engine, reachable over SSH as root
  or as a user with passwordless sudo. On Ubuntu the distribution's Docker is enough:
  `apt-get install -y docker.io`. The installer stops early if Docker is missing.
- **Tested on** Ubuntu 24.04 (Hetzner cx23) and Debian 13 (GCP e2-micro with 1 GB RAM and
  2 GB swap, where a Node build peaked with 237 MiB free, K-121), both x86_64. arm64
  binaries are built and CI runs the tests on real ARM hardware, but no arm64 server has
  been installed yet.
- **Workstation:** an OpenSSH client and a key pair. `~/.ssh/id_ed25519.pub` is used by
  default; `-client-key` picks another. Building from source also needs Go 1.26.12+.
- **Ports 80 and 443** must be free. The installer stops if `caddy`, `nginx`, `apache2`,
  `httpd` or `lighttpd` is running.
- **`systemd-resolved`** (with its stub at `127.0.0.53`) is needed for private GitHub
  repositories only. Without it the installer warns, skips the `kadran-git` service, and public
  repositories deploy as usual. If `kadran-git` is already set up on the server, the installer
  stops instead. See the [private repositories guide](docs/guides/private-git.md#upgrading).
- **Cloud images that disable root login** (GCP's Debian ships `PermitRootLogin no`): use
  `bootstrap -sudo user@server`. Root SSH stays closed. Open 80/443 in the provider's
  firewall; on GCP, use a rule with a target tag so only this machine is exposed.
- **GCP: never add `kadran-client` to instance or project SSH metadata.** The guest agent
  manages the keys of every metadata user and puts them in the `docker` and
  `google-sudoers` groups: `kadran-client` would lose its forced command and gain root.
  Unrelated metadata users, an agent restart and a reboot were measured not to touch it
  (K-121).

</details>

### 1. Install the client

Linux and macOS, into `~/.local/bin`:

```bash
curl -fsSL https://raw.githubusercontent.com/erkanrzgc/kadran/main/scripts/get-kadran.sh | sh
```

With Homebrew (macOS and Linux):

```bash
brew tap erkanrzgc/kadran https://github.com/erkanrzgc/kadran
brew install erkanrzgc/kadran/kadran
```

Windows, into `%LOCALAPPDATA%\Programs\kadran`, added to your user `Path`:

```powershell
irm https://raw.githubusercontent.com/erkanrzgc/kadran/main/scripts/get-kadran.ps1 | iex
```

Neither needs administrator rights. Both check the download against the release's `SHA256SUMS`
and leave an existing `kadran` untouched if anything fails. `KADRAN_VERSION` picks a release and
`KADRAN_INSTALL_DIR` another directory.

<details>
<summary><b>Build from source instead</b></summary>

Generated protobuf code is not committed. The plugins are local on purpose: the schema is
the security boundary and is never uploaded to a remote code generator.

```bash
go install github.com/bufbuild/buf/cmd/buf@v1.47.2      # the version CI pins
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.4
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.5.1

git clone https://github.com/erkanrzgc/kadran && cd kadran
buf generate
scripts/build-release.sh          # bin/linux-{amd64,arm64}/… and bin/kadran
```

Then use `bin/kadran` in place of `kadran`. A source build has no release to download, so its
`bootstrap` installs from `bin/` and the current directory; `-binaries <dir>` and `-repo <dir>`
pick others.

</details>

### 2. Bootstrap the server

```bash
kadran bootstrap root@your-server          # root SSH with a key
kadran bootstrap -sudo you@your-server     # or passwordless sudo; root SSH stays closed
```

`bootstrap` downloads the server files of the client's own version from the GitHub release and
refuses them unless they match a hash built into the client (`kadran version` prints it). So you
only have to trust the client: a checksum file in the same release would catch a corrupted
download but not a forged one. `KADRAN_RELEASE_BASE` points it at a mirror, and the hash is still
checked.

It then copies the binaries and systemd units, creates the unprivileged users, installs your public
key for `kadran-client` **bound to a forced command**, and checks its own work, for example that
the daemon's user cannot reach Docker. It is idempotent, and the same command upgrades an existing
install: run the one-liner above for the new client, then `bootstrap` again. After this you never
need root day to day.

<details>
<summary><b>What bootstrap guarantees along the way</b></summary>

- **Privilege is checked before anything is uploaded,** in the exact form the install will
  use. With `-sudo`, both the check and the install run under `sudo -n` and never ask for
  a password; the upload and the log run as your user. The privilege equals a root key,
  but sshd's policy is left alone and sudo's log records the command. On Debian 13 an
  upgrade with `-sudo` passed 17/17 checks, root login stayed refused and sites answered
  throughout (K-122).
- **A dropped connection does not restart the install** (K-127). The package lands in
  `~/.kadran-upload`, named by its SHA-256; after a drop only the missing part is sent, and
  the server verifies the hash before installing. The install runs detached and logs to
  `~/.kadran-upload/<sha256>.log`; the CLI follows the log and reconnects.
- **The bundle is about 28 MiB** gzip-compressed (K-119). From a home line in Turkey to a US
  server it took 16–22 minutes. The limit is 30 minutes; raise it with `-timeout 60m`.
- **It has been re-measured on fresh servers:** fresh install, upgrades across commits, a
  same-build reinstall, proxy restart and crash recovery, and a reboot. That run found
  and fixed real problems, among them upgrades that left old binaries running
  ([K-112](docs/decisions.md)).

</details>

Optional hardening: limit builds to specific repositories with the executor's
`--allow-repo owner/name,…` flag (see the top of
[`deploy/systemd/kadran-exec.service`](deploy/systemd/kadran-exec.service)).

### 3. Deploy an app

```bash
kadran app create -repo github.com/you/site -domain site.example.com -port 8080 site kadran-client@your-server
kadran deploy site kadran-client@your-server
kadran status kadran-client@your-server
```

Without `-domain` an app is reachable only from the server's internal network.
`app create` and `app update` check the domain's DNS before they contact the server
(K-128): they stop if the A/AAAA records point elsewhere or don't exist, and warn when they
can't tell (a private or Tailscale address, a failed query). Behind a proxy such as
Cloudflare, pass `-skip-dns-check`. If your domain's DNS is at Cloudflare, run
`kadran cloudflare connect` once and Kadran adds missing records itself
([guide](docs/guides/domains.md#let-kadran-add-the-record-cloudflare), K-198). If a certificate still doesn't arrive,
`kadran domain check site.example.com kadran-client@your-server` checks DNS, ports 80/443,
the redirect and the certificate from your machine. Right after changing a record, add
`-wait 10m` (`kadran domain check -wait 10m site.example.com kadran-client@your-server`) to
wait until the DNS points at the server.

No domain yet? `-domain auto` gives the app a free test address made from the server's IP, such as
`blog.192-0-2-10.sslip.io`, with HTTPS (K-199). These names share one certificate limit with everyone
who uses the service, so move to your own domain for anything that matters.

A root domain also gets its `www` partner by default: `www.example.com` redirects (308, path and query kept) to `example.com`; `-no-www` turns that off and `-redirect <name>` adds more names ([guide](docs/guides/domains.md#www-and-other-names), K-152).

> [!TIP]
> Flags go **after the command and before positional arguments** (Go's `flag` package
> stops at the first positional one): `kadran app update -replicas 2 site host`.

**Already have a Docker image?** Publish it without a repository or a Dockerfile (K-200):

```bash
kadran app create -image ghcr.io/you/app:1.2 -domain app.example.com app
kadran deploy app
```

Kadran reads the image first and uses the port it declares. It stops before changing anything when the image would not run: it starts as root
(name another user with `-user 1000`, or look for an "unprivileged" version), or it has no version for the server's processor. Every `kadran deploy`
looks the tag up again, each version can be rolled back, and `kadran deploy -digest sha256:… app` deploys an exact one, for example from CI. Only
public images; no automatic deploys. A server with an `--allow-repo` list needs `kadran.image/<app>` on it.

On `app create` and `app update`, use `-env KEY` to read a variable from the CLI
process environment without putting its value on the command line. For example,
if `DATABASE_URL` is already exported, run `kadran app update -env DATABASE_URL site host`.
An unset variable stops the command before it connects. An empty value is sent as-is.
Repeat `-env` for different keys. The desktop console requires `-env KEY=VALUE`,
which also works in the CLI. Build arguments still require `-build-arg KEY=VALUE`.

Kadran seals values at rest. The running container receives plain environment
variables, visible through `docker inspect` on the host.

### Commands

| Command | What it does |
|---|---|
| `status` | Server and daemon status |
| `app create\|update\|list\|show\|delete` | Manage app definitions (`delete -live` for an app that is live: it needs TOTP and a new code) |
| `app auto-deploy on\|off <app> [target]` | Watch or stop watching the app’s GitHub branch. `app show <app>` reports the last attempt. |
| `deploy <app>` | Build a commit and switch traffic to it; `-commit <sha>` pins one |
| `rollback <app>` | Switch traffic back to the previous release |
| `logs [-f] [-part name] <app>` | Stream the output of the live release, or of one of its side services |
| `prune [-dry-run] <app>\|-all` | Remove old releases' containers |
| `alarms` | List active failure conditions |
| `backup create\|list` | Database snapshots |
| `app backup\|backups\|restore\|upgrade <app>` | Back up or restore app and side-service disks and managed databases, or upgrade a store app. Backups stop the app. Enable nightly backups with `app update -daily-backup <app>` (03:00–05:00 UTC) |
| `app update -previews '<pattern>' <app>` | Give the three newest matching branches their own address (`-previews off` removes them) |
| `app files <app> [/folder]` | List a folder of the live release, or download a file with `-get /path` (read-only, at most 5 MB) |
| `app update -pre-deploy\|-post-deploy '<command>' <app>` | Run a command with the new image before it takes over, or once it is live |
| `db create\|status\|backup\|backups\|restore\|upgrade\|delete <app>` | Give an app its own Postgres database ([details](#app-databases)) |
| `redis create\|status\|backup\|backups\|restore\|upgrade\|delete <app>` | Give an app its own Redis server ([details](#app-redis)) |
| `domain check <domain>` | Diagnose a missing certificate from your machine |
| `cloudflare connect\|status\|disconnect` | Let Kadran add missing DNS records at Cloudflare; the token stays on this computer |
| `audit list\|verify` | Read and verify both audit chains |
| `bootstrap root@server` | Install or upgrade the server |
| `key add\|list\|remove root@server` | Manage deploy-only keys for CI |
| `login [-recovery]` | Sign in with a TOTP code (or a recovery code) when TOTP is on |
| `session policy <ssh\|7d\|8h>` | Choose how long a sign-in lasts on a server ([guide](docs/guides/totp.md#choose-how-long-a-sign-in-lasts)) |
| `logout` | Delete the saved session on this machine |
| `totp status\|enable\|disable` | Manage two-step sign-in ([guide](docs/guides/totp.md)) |
| `totp reset root@server` | Turn TOTP off through root when the phone and recovery codes are lost |
| `server add\|list\|rm\|rename` | Manage the saved server list, shared with the desktop app |

Targets: empty means the local socket; `user@host[:port]` or `host` means SSH, with
`kadran-client` as the default user. Exit codes: `0` success · `1` error · `2` usage ·
`3` **audit chain broken**. `alarms` also exits `1` while alarms are active.

#### App databases

```bash
kadran db create -memory 512Mi site your-server
kadran deploy site your-server
```

`db create` builds a Postgres 18 image on the server, starts it on the app's own network and adds
`DATABASE_URL` to the app. The app reaches it as `db:5432`; no port is opened on the server and other
apps cannot reach it. The passwords are generated on the server, sealed, and never printed. If the
command is interrupted, run it again to finish.

- Every database is backed up at 22:30 UTC each night, and the last seven backups are kept. `db backup`
  takes one now, `db backups` lists them. A failing or overdue backup raises a `database_backup` alarm.
- **Backups are on the same disk as the database.** Set up the
  [volume backup](deploy/offsite/README.md#volume-backup--app-data-k-111) to copy them off the server.
- Backups outlive `db delete`, but a new database of the same app shares the same seven places.
- `db delete` takes a final backup first and removes nothing if that fails; `-skip-backup` skips it. The
  data files stay on disk.
- `db restore site <backup>` loads a backup next to the current data, backs the current data up, then switches
  the two. Until that short switch the app keeps using its data, and a failure leaves it as it was. What the app
  writes once the second backup has started is left behind in the replaced database. That one stays on the
  server as `app_old` until you run a restore again. Settings made with `ALTER DATABASE` are not in a backup.
- A backup loads with the app's own role and stops at the first error. A few databases that work fine cannot be
  loaded this way, for example when a `CHECK` calls a function that names tables without their schema. Try a
  restore once while the data does not matter yet: there is no dry run, it really replaces the data.
- If the database is too broken to back up: `db delete -skip-backup`, `db create`, then `db restore`.
- A server upgrade leaves databases on the Postgres image they have. `db upgrade site` moves one to the new
  image after a backup, and goes back if it does not start. It also rebuilds an image removed by hand.
- If `DATABASE_URL` was removed from the app, `db create` adds it back.
- After a server restart databases start before apps. Kadran restarts a stopped database and raises a
  `database_down` alarm if it does not stay up. One that runs but does not answer only raises the alarm.
- The defaults, 256 MB of memory and half a core, are also the minimum.
- If the executor has an `--allow-repo` list, `erkanrzgc/kadran` must be on it.

#### App Redis

```bash
kadran redis create -memory 256Mi site your-server
kadran deploy site your-server
```

`redis create` builds a [Valkey](https://valkey.io) 9 image on the server (the open-source fork of Redis, same
protocol), starts it on the app's own network and adds `REDIS_URL` to the app. The app reaches it as
`redis:6379`; no port is opened on the server and other apps cannot reach it. An app can have both a database
and a Redis server.

- Data is kept on disk and survives restarts. A crash of the server can lose about the last second of writes.
- It is backed up every night like the databases, the last seven backups are kept, and a failing or overdue backup
  raises a `redis_backup` alarm. `redis backup` takes one now, `redis backups` lists them. They are on the same
  disk; the [volume backup](deploy/offsite/README.md#volume-backup--app-data-k-111) copies them off the server.
- `redis restore site <backup>` loads a backup into a second volume, backs the current data up, then restarts Redis
  on the new volume. Until that restart the app keeps using its data; if Redis does not come up it goes back. What
  the app writes once the second backup has started is left behind in the old volume. The next restore of a valid
  backup reuses that volume, even if it does not finish; `redis delete` leaves both on disk. Keys that have expired since the backup do not come back, and jobs that were queued then are queued
  again. Loading needs free memory up to the memory limit of the Redis server.
- If Redis is too broken to back up: `redis delete -skip-backup`, `redis create`, then `redis restore`.
- A server upgrade leaves Redis on the image it has. `redis upgrade site` moves it to the new one after a backup,
  and goes back if it does not start.
- `redis delete` takes a final backup first and removes nothing if that fails; `-skip-backup` skips it. The data
  files stay on disk.
- 62.5% of the memory limit is for data. When that is full, writes fail with an `OOM` error and nothing is
  removed: queue libraries such as BullMQ need it that way. Keys with an expiry time still expire.
- The app's user cannot run admin commands such as `CONFIG SET`, `SHUTDOWN` or `MONITOR`.
- Kadran restarts a stopped Redis server and raises a `redis_down` alarm if it does not stay up.
- The defaults, 128 MB of memory and half a core, are also the minimum.

#### Saved servers

Save a server once and pick it by name with `-s` (K-162). The list lives in your config
directory (`%AppData%\kadran\servers.json`, `~/.config/kadran/servers.json`, or
`~/Library/Application Support/kadran/servers.json`) and holds no key, password or token. The
desktop app uses the same list.

```bash
kadran server add -provider Hetzner -admin root@203.0.113.10 hetzner kadran-client@203.0.113.10
kadran server add -admin ops@198.51.100.7 -sudo gcp kadran-client@198.51.100.7
kadran status -s hetzner
kadran deploy -s gcp site
kadran bootstrap -s gcp      # uses the admin target, with -sudo for gcp
```

`-s` matches the saved name exactly (no case folding, no prefixes) and cannot be combined with
a target on the same command. `bootstrap`, `key` and `totp reset` use the saved admin target;
every other command uses the client target. `server add` does not contact the server: run
`kadran status -s <name>` to check it.

## Upgrading from v0.3.0

v0.4.0 renames everything on the server from `panely` to `kadran`: services, users,
directories, the database file, Docker labels and the wire protocol (`kadran.v1`).
Run `bootstrap` with v0.4.0 as usual; it detects the old install and **migrates it in
place** (K-136):

- Users are renamed with `usermod`, so uid/gid and every file's ownership stay the same.
  The database, backups, volumes, keys, TLS certificates, audit chains and the optional
  backup and alarm units move to the new names; a timer that was off stays off.
- Your own systemd drop-ins (for example an `--allow-repo` list) follow the units, and the
  migration stops before starting the new executor if its effective allowlist differs
  from the old one.
- The old proxy and containers keep serving until the new control plane has started its
  own containers. The site is down only while the proxy switches: **about 0.6 s** on the
  live server (Ubuntu 24.04, three routed apps, read from the journal; 188 of 189 probe
  requests succeeded) and about 1.3 s in the rehearsals on Debian 13.
- During that overlap the old and new replicas of an app mount **the same volume**, as in
  any blue-green deploy, only for longer. Stop apps that keep a single-writer database
  in a volume before migrating.
- If new containers do not come up, the migration stops and the site keeps running on
  the old stack. Rerunning `bootstrap` continues where it stopped.
- A rollback script is installed before anything moves:
  `/usr/local/lib/kadran/kadran-geri-donus.sh`. It restores the old names; then run
  `bootstrap` from v0.3.0. Unlike the migration, rollback takes the site down until the
  old stack is back (~75 s in the rehearsal).

> [!IMPORTANT]
> - **CLI and server must match.** v0.3.0 and v0.4.0 cannot talk to each other (protocol 3).
>   The new CLI recognizes an old server and tells you to run `bootstrap`; a
>   `panely-client@` target is answered with the new `kadran-client@` form.
> - **CI:** change the workflow's CLI version and the `kadran-client@` target together
>   with the server, and don't push during the migration.
> - **Offsite backups:** new objects are named `kadran-…`. Add the bucket lock and
>   lifecycle rules for that prefix before migrating ([offsite guide](deploy/offsite/README.md)).
> - **Desktop app:** saved profiles move to the new app directory on first start, and their
>   targets become `kadran-client@…`.

## Architecture

```
┌─ WORKSTATION ─────────────────┐        ┌─ SERVER ──────────────────────────────────────┐
│                               │        │                                               │
│  Desktop GUI (local confirm)  │        │  kadrand            user: kadran              │
│  kadran (Go CLI)              │        │    • business logic, supervisor, SQLite       │
│    same Go client in both ────┼──SSH───┼──► • api.sock (0660, group kadran-client)     │
│                               │        │    • CANNOT reach Docker, no network access   │
└───────────────────────────────┘        │          ↕ exec.sock — typed gRPC             │
                                         │  kadran-exec        user: root                │
                                         │    • whitelisted schemas only                 │
                                         │    • Docker + constrained filesystem writes   │
                                         │                                               │
                                         │  kadran-caddy       user: kadran-caddy        │
                                         │    • :80/:443 for deployed apps               │
                                         │    • raw admin reachable only by proxy broker│
                                         │  kadran-proxy       user: kadran-proxy        │
                                         │    • typed routes only, no Docker or root    │
                                         └───────────────────────────────────────────────┘
```

| Binary | Runs as | Privilege | Responsibility |
|---|---|---|---|
| `kadrand` | `kadran` | Not in `docker`, empty capability set, `IPAddressDeny=any` | Business logic, SQLite, supervisor, alarms, backups, audit chain |
| `kadran-exec` | `root` | Privileged, but accepts **only** typed schemas | Docker Engine API, constrained filesystem writes |
| `kadran-caddy` | `kadran-caddy` | Binds 80/443; no file server compiled in | Reverse proxy and ACME |
| `kadran-proxy` | `kadran-proxy` | Unix sockets only; no Docker, vault or Caddy state access | Validates typed route sets and builds fixed Caddy config; sole raw admin client |
| `kadran-git` | `kadran-git` | No capabilities, not in `docker`; outbound-only network to GitHub, private and link-local ranges denied | Holds the GitHub token, renews it, downloads private archives (K-167) |
| `kadran-connect` | `kadran-client` | None; ~120 lines, forced command | Byte pump between sshd and `api.sock`; writes the caller's key and role first |
| `kadran` | workstation | — | CLI; the desktop app (Wails) embeds the same Go client |

## Security model

### The schema *is* the whitelist

Dangerous container options are not validated and rejected. They are **not representable**:
there is no `privileged` field, no `cap_add`, no `host_network`, no `devices`, no free-form
`argv` and no host path anywhere in the protocol. A compromised `kadrand` cannot ask for
them, because the request cannot be encoded.

```protobuf
// proto/kadran/v1/exec.proto — this file is the security boundary.
//
// Before adding a field, the question is:
//   "If kadrand were fully compromised, what would it do with this field?"
```

Each invariant below is covered by a test that has been seen to fail when the protection is
removed:

- **No container handle.** Containers are addressed as `(app_id, release_id[, replica])`,
  resolved against the executor's own `kadran.app_id=` labels. A free container ID would be
  a root-level pointer to *any* container on the host.
- **No image reference.** The tag `kadran/<app>:<commit_sha>` is *constructed* by the
  executor from validated inputs.
- **No host path, ever.** A mount takes an app-scoped *volume name* and the executor builds
  the path. Validating a supplied path is TOCTOU-prone; refusing the input deletes the class.
- **No free-form argv and no `sh -c`,** anywhere.
- **The caller is authenticated per connection** via `SO_PEERCRED`, not by socket
  permissions alone. Measured: the socket's own *owner* is refused if not in the allowed
  group.
- **No git URL.** `ImageBuild` takes `{host, owner, repo, commit_sha}` and builds
  `https://<host>/<owner>/<repo>.git#<sha>` itself: fixed scheme, no userinfo, a 40-hex ref.
  `ext::sh -c`, `ssh://`, embedded credentials and the `#ref:subdir` traversal of
  CVE-2026-33748 are unrepresentable, independently of BuildKit's own validation.
- **Every container is confined:** empty capability bounding set, `no-new-privileges`, a PID
  limit and memory/CPU/IO limits from the app definition.
- **Privileged code is size-capped** at 3000 lines, measured from the *actual import graph*
  of `cmd/kadran-exec` (not a hand-kept path list a new package could walk around), comments
  excluded. CI fails the build otherwise: a least-privilege boundary that keeps growing
  stops being one.

### The control plane has no open port

| Surface | Listens on |
|---|---|
| kadrand API | `/run/kadran/api.sock` (unix socket) |
| Executor | `/run/kadran-exec/exec.sock` (unix socket, directory `0750 root:kadran`) |
| Typed proxy capability | `/run/kadran-proxy/proxy.sock` (unix socket) |
| Raw proxy admin | `/run/kadran-caddy/admin.sock` (unix socket, broker only) |
| GUI ↔ sidecar | stdio (process pipes) |

On the live server the only listening TCP ports are 22 (sshd) and 80/443 (the proxy, for
deployed apps). There is no management endpoint to firewall and no bearer token to leak.

### The client is not root either

`bootstrap` is the only command that needs root. Day to day, the client connects as a
separate unprivileged user whose key is bound to a forced command:

```
command="/usr/local/lib/kadran/kadran-connect",restrict ssh-ed25519 AAAA... you@laptop
```

`restrict` disables port, agent and X11 forwarding, PTY allocation and `~/.ssh/rc`; the key
can only run `kadran-connect`, which connects to `api.sock` and shuttles bytes.

`restrict` does **not** disable environment processing, a common and load-bearing
misreading. The audit trail records which key acted: with `ExposeAuthInfo yes`, sshd writes
the authenticating key to a file and passes its path in `SSH_USER_AUTH`. An `environment=`
entry in `authorized_keys` could point that at a forged file. `PermitUserEnvironment no`
closes it, pinned in Kadran's sshd drop-in rather than left to a distribution default.

> [!NOTE]
> **Measured, not assumed.** Until K-134 the code read `SSH_AUTH_INFO_0`, a PAM-internal
> variable OpenSSH keeps out of the session. Tests set it themselves and passed; the live
> server's audit log showed 56 SSH records and not one fingerprint. It was found by
> reading the real server's log.

<details>
<summary><b>Design note: why a forced command and not socket forwarding</b></summary>

An earlier draft allowed unix-socket forwarding via `direct-streamlocal`. The forced
command is simpler and stricter: socket forwarding needs the `port-forwarding` permission,
which would let the client tunnel to **every TCP port on the server**. `restrict` plus a
forced command closes that class entirely.

</details>

### A stolen key is not enough: TOTP

Without TOTP, an admin key can do everything, including reading environment values through
the API. With TOTP on (`kadran totp enable`), admin calls also need a session token, which
`kadran login` exchanges for a code from an authenticator app (RFC 6238). The token lasts 8 hours,
or 7 days if you choose that for the server (`kadran session policy 7d`).
It travels in gRPC metadata, which the client controls, so the server accepts it only on a
connection whose preamble carries the same key fingerprint it was issued to.

- After 5 wrong codes, a key is locked: 1 minute, doubling up to 1 hour, with a warning alarm.
  Each attempt is counted before the code is checked, in one transaction, so parallel
  connections cannot get extra guesses.
- An accepted code cannot be used again, even by a second connection at the same moment.
- Turning TOTP off or replacing its secret needs a fresh code (or a recovery code) on top of the
  session. Replacing it also rotates the key that signs tokens, so an old copy of the database
  cannot be used to create new ones.
- 10 single-use recovery codes are shown once. They sign you in and let you set up a new phone;
  each use raises its own alarm. If they are gone too, root on the server turns TOTP off
  (`kadran totp reset`, the same root path as `bootstrap`).
- Deploy-only CI keys are not affected. Admin commands over the server's local socket are
  refused while TOTP is on, because that caller has no key to bind a token to.

The secret sits in the daemon's database, because the daemon must read it to check codes and
the vault only lets it seal values, not open them. Whoever can read `kadran.db` or a local
backup can generate codes; offsite backups are encrypted. [TOTP guide](docs/guides/totp.md),
K-155.

### Secrets are sealed with the executor's key

Environment values are sealed with [age](https://age-encryption.org) to the executor's
public key before they reach the database (v0.5.0, [K-123](docs/decisions.md)). The daemon
writes them but cannot read them; the executor opens them only while it creates a
container. A leaked disk, database or backup taken on v0.5.0 gives away no values, and a
compromised daemon cannot read past ones, **once the copies made before the upgrade are
gone**: hourly backups rotate out within a day, but the pre-migration copies
`/var/lib/kadran/kadran.db.pre-*` (the upgrade writes one more) stay until you delete
them, and the daemon can read them.

- Each value is bound to its app and variable name. The executor refuses a sealed value
  moved to another variable or app, so a compromised daemon cannot get one app's password
  opened under a name another app logs. Restrict builds with `--allow-repo` too: a daemon
  that can build an app from any repository could ship an image that prints its own
  environment.
- `bootstrap` creates the key once, as `/var/lib/kadran-exec/vault.key` (root `0600`), and
  reminds you to save it. **Keep a copy in a password manager**, not next to the offsite
  backup key: without it the values cannot be recovered. `sudo cat` that file to copy it.
  Upgrading a server that already has values: create and save the key **before**
  `bootstrap` seals them ([v0.5.0 notes](CHANGELOG.md)).
- `kadran app show --json` returns variable names only.
- To go back to v0.4.x, stop `kadrand` and run `/usr/local/lib/kadran/kadran-kasa-coz.sh`
  first; it writes the values back as plaintext using the key and `age`.

### Audit log

Both the daemon and the executor keep independent hash-chained, append-only logs:

```
hash = SHA256(canonical(seq, ts, actor, source_ip, ssh_fingerprint,
                        action, target, params, outcome) ‖ prev_hash)
```

`kadran audit verify` walks both chains and exits `3` if either is broken. Environment values
and build arguments are written as `[REDACTED]`. The executor's journal lives in a root-only
directory (`/var/lib/kadran-exec`, `0700`) that the daemon can neither read nor replace; it
used to sit in the daemon's directory, where the daemon could delete it and put its own
chain in its place. That was found by measurement and fixed ([K-100, K-102](docs/decisions.md)).

Identity is the client's **SSH key fingerprint**, written by `kadran-connect` in a connection
preamble before any remote byte is read, not taken from gRPC metadata the client controls.
Servers before v0.3.0 recorded only the source IP (K-134).

**Anchors (v0.4.1, K-126).** A compromised `kadrand` could rewrite its own chain into one
that still verifies. With offsite backups on, every daemon backup now carries an *anchor*:
the chain's head (`seq` and hash), uploaded unencrypted under the bucket-locked `kadran-`
prefix. Check the live chain against them from your own machine:

```bash
rclone copy kadran-offsite:<bucket> ./anchors --include 'kadran-*.capa'
kadran audit verify -anchors ./anchors kadran-client@your-server
```

The CLI recomputes the daemon chain itself and ignores the hashes the server sends. Any
anchor that disagrees, including a chain shorter than an anchor, exits `3`. After restoring
the database from an older backup, older anchors conflict by design; pass
`-anchors-since <restore time>`. Limits: it covers the daemon chain only, back to the lock
period (30 days) and up to the newest anchor. The daemon can read the upload token, so it
can add fake anchors, but it cannot change or delete locked ones.

### Verified, not asserted

The project has a standing rule: *if a comment about a security property can be falsified
by an experiment, write the experiment.* It has caught bugs no unit test could see: a
transport that died on connect, a unit that refused to start on a fresh host, an `ssh`
argument-injection vector that shell-less exec did not close, and mutation tests that
reported "caught" while measuring nothing because the mutant did not compile. Decisions are
retracted when a later measurement contradicts them, and the retraction stays next to the
original. All of it is in [`docs/decisions.md`](docs/decisions.md).

## Private repositories

Connect the server to GitHub once, then deploy private repositories by branch name:

```bash
kadran github connect your-server   # prints a code; enter it at github.com/login/device
kadran github status your-server
kadran deploy -branch main APP
kadran github disconnect your-server
```

- Kadran uses a GitHub App, "Kadran Deploy", with **read-only Contents** access to the
  repositories you select. Install it with **Only select repositories**; `connect` and `status`
  warn if you chose **All repositories**.
- The token is created and renewed on the server, by a separate unprivileged service
  (`kadran-git`). `kadrand`, your workstation and the root executor never see it, and the
  executor still has no network access.
- Public repositories keep the plain Git path. If `kadran-git` is down, public builds continue.
- **Trust:** the App's owner holds its private key, and whoever holds that key could read the
  selected repositories of every account that installed the App. Kadran stores no key and no
  client secret. If you do not want that trust, register your own GitHub App and give
  `kadran-git` its `--client-id` and `--app-slug`. See the
  [guide](docs/guides/private-git.md#register-your-own-github-app).
- Upgrading from the older token-file setup (K-146) needs the `kadran-exec` drop-in cleaned
  first: remove `--git-credentials` and the old network lines (`RestrictAddressFamilies=`,
  `IPAddressDeny=`, `IPAddressAllow=`), then revoke the old token on GitHub. Private repositories
  also need `systemd-resolved`. The [guide](docs/guides/private-git.md#upgrading) has the
  messages.

## Alerts on Telegram, Gmail, Discord or Slack

```bash
kadran notify telegram root@your-server   # or -sudo you@your-server
kadran notify gmail root@your-server      # a Google app password, never your account password
kadran notify discord root@your-server    # an incoming webhook URL, typed at a hidden prompt
kadran notify slack root@your-server      # the same for Slack
```

Kadran sends a test message first and changes nothing on the server if it fails. Only root can read
the keys on the server; the daemon never sees them (K-185, K-190). Details:
[deploy/notify/README.md](deploy/notify/README.md).

## Ready-made apps

```sh
kadran catalog monitoring                                   # what can be installed
kadran app install -domain status.example.com uptime-kuma   # installs it on the current server
```

Kadran builds each app from a pinned official image, creates the Postgres or Redis it needs, and prints the first sign-in. Apps never run as
root and get no access to Docker or the host. An app without a login of its own opens behind a password that Kadran creates; put the same
password in front of any other app with `kadran app update -protect <app>`.

A server that limits its Git sources with `--allow-repo` also has to allow `erkanrzgc/kadran`, where the recipes live.

## Ask an AI assistant

`kadran mcp` gives an AI assistant a read-only view of one server: status, apps, logs, alarms, traffic and backups. Add it to Claude Code with:

```sh
claude mcp add kadran -- kadran mcp -s my-server
```

It cannot change anything, and it leaves out the values of environment variables, build errors and Kadran's list of visitor addresses. Logs are
different: `app_logs` passes them on exactly as the app wrote them, so a password or an address the app prints reaches the assistant, and whoever
can write to that log can write text it will read.

## Security checks

```bash
kadran security bans root@your-server             # or -sudo you@your-server
kadran security unban 203.0.113.7 root@your-server
kadran security fail2ban root@your-server         # set it up or repair it
kadran security updates root@your-server          # add -install to install them
kadran security ports root@your-server            # listeners, Docker publications and blocks
kadran security close 3306/tcp root@your-server
kadran security open 3306/tcp root@your-server
```

A small unprivileged job on the server counts rejected SSH sign-ins, bans, waiting updates and listening ports about every 15 minutes. It
writes numbers only, never addresses. The desktop's **Security** page and `kadran status` show them; what could not be read says "unknown".

The commands above run over your own admin SSH login, so the Kadran service gets no new rights (K-188). `fail2ban` also installs `nftables` if
it is missing: without it, fail2ban reports bans that block nothing. `updates -install` refuses a plan that removes packages and never reboots.
A listening port is not always reachable: your provider's firewall may still close it.

`close` needs nftables. It blocks new external traffic for 90 seconds. A second SSH connection
confirms the block and saves it for reboot. If that connection cannot be made, the block expires.
Use `open` to remove Kadran’s block because `kadran-ports.timer` restores saved blocks at boot
and every 15 minutes, even if you delete the nftables table.
Ports 22, 80, 443 and detected SSH ports are protected for both TCP and UDP. `close` also
protects known VPN listeners and UDP ports with no visible owner. **Open a blocked port before
moving SSH or a VPN to it.** The periodic check can lift a detected SSH block but cannot
identify VPN processes. Check `ports` for `blocked, but SSH uses it` or `out of sync`.

## Continuous deployment

### Automatic deploys from GitHub

Connect GitHub through `kadran-git` even for a public github.com repository.
An admin can run `kadran app auto-deploy on site kadran-client@your-server` or prepare the command in **Applications**.
**Anyone who can push to the branch can run code on the server.**

Enabling records the current tip without deploying it. Kadran checks roughly once a minute and may skip intermediate pushes.
It skips commits with an existing release for this app, including failed builds. After an interruption, check the live release and deploy manually.
An automatic deploy is stopped after 45 minutes, and nothing is deployed if the repository name starts to point to another GitHub repository.
To watch a different branch, run `on` again after changing it. Use `off` even if GitHub is disconnected.

### Deploy from GitHub Actions

Use the workflow below when a CI job should decide when to deploy.

A CI key can be limited to deploying named apps. The role sits in the same line as the key,
so there is no second list to drift:

```
command="/usr/local/lib/kadran/kadran-connect -deploy=site,api",restrict ssh-ed25519 AAAA... ci
```

Such a key can call `Ping` and `Deploy` for `site` and `api`, nothing else. It cannot read app
definitions (they carry environment values), so CI passes the commit explicitly. An empty,
unknown or malformed role is refused at connection time instead of falling back to admin.
What the scope does and does not protect is in [SECURITY.md](SECURITY.md) (K-131).

```bash
ssh-keygen -t ed25519 -N '' -C ci@github -f ci_deploy
kadran key add -deploy site ci_deploy.pub root@your-server   # or -sudo you@your-server
kadran key list root@your-server
kadran key remove SHA256:... root@your-server
```

`key add` refuses a key that already has a line (sshd uses the first matching line, so one
key on two lines would get whichever role comes first). `key remove` refuses to delete the
last admin key. `key list` exits non-zero if any line is not forced to `kadran-connect`.

In GitHub Actions, store the private key as a secret and deploy the exact commit that
triggered the run. Trigger it only on pushes to your own branch and by hand, never from
`pull_request_target`, where secrets sit next to code from forks. This workflow deploys the
author's own site on every push to `main` (K-135):

<details>
<summary><b><code>.github/workflows/deploy.yml</code></b></summary>

```yaml
name: Deploy
on:
  push:
    branches: [main]
  workflow_dispatch:

permissions:
  contents: read

concurrency:              # deploys queue up instead of running side by side
  group: deploy-production
  cancel-in-progress: false

jobs:
  deploy:
    runs-on: ubuntu-latest
    timeout-minutes: 30
    env:
      KADRAN_VERSION: v0.31.0  # the release your server runs
    steps:
      - name: Download and verify kadran
        working-directory: ${{ runner.temp }}
        run: |
          base="https://github.com/erkanrzgc/kadran/releases/download/${KADRAN_VERSION}"
          curl -fsSLO "$base/kadran-${KADRAN_VERSION}-linux-amd64"
          curl -fsSLO "$base/SHA256SUMS"
          sha256sum -c --ignore-missing SHA256SUMS   # fails if nothing was verified
          install -m 755 "kadran-${KADRAN_VERSION}-linux-amd64" kadran

      - name: SSH identity
        env:
          KEY: ${{ secrets.KADRAN_DEPLOY_KEY }}
          HOST_KEY: ${{ secrets.KADRAN_HOST_KEY }}   # output of: ssh-keyscan your-server
        run: |
          install -m 700 -d ~/.ssh
          printf '%s\n' "$KEY" > ~/.ssh/id_ed25519 && chmod 600 ~/.ssh/id_ed25519
          printf '%s\n' "$HOST_KEY" > ~/.ssh/known_hosts

      - name: Deploy
        env:
          TARGET: ${{ secrets.KADRAN_TARGET }}       # kadran-client@your-server
        run: |
          "$RUNNER_TEMP/kadran" deploy -commit "$GITHUB_SHA" site "$TARGET"
```

</details>

This deploys whatever lands on `main`; it does not run your tests. To ship only tested
commits, run the tests in an earlier job and add `needs:` to `deploy`. Keeping the target in
a secret keeps the server address out of a public repository. The CLI must come from the
same release as the server.

> [!WARNING]
> **Skipping a deploy.** GitHub does not start push-triggered workflows when the commit
> message contains `[skip ci]` (or `[ci skip]`, `[no ci]`, `[skip actions]`,
> `[actions skip]`), and only the **last** commit of the push counts. A code commit followed
> by a `[skip ci]` commit in the same push is not deployed (measured, K-129). Use the marker
> only when the whole push is documentation; otherwise run the workflow by hand
> (Actions → Deploy → Run workflow).

## Known gaps

Tracked in the open rather than hidden. Each is a real limitation today.

- **Only the daemon chain is anchored, and only with offsite backups** (see
  [Audit log](#audit-log)). The executor's chain is verified on its own.
- **The last link is unwatched.** The heartbeat Worker reports a dead alarm sender or
  server, but if the Worker itself stops (Cloudflare outage, account problem), nobody is
  told.
- **Hang detection covers what is watched.** The daemon pings systemd's watchdog only while
  its four loops make progress and its database pool can hand out a connection. An RPC
  handler stuck on something no loop touches goes unnoticed. The hung-executor cases the
  thresholds exist for were not measured (K-115).
- **Secrets are sealed at rest, not in the container.** Environment values are sealed
  with the executor's key in the database and its backups (K-123), but a running
  container still gets them as environment variables: `docker inspect` on the host and
  every process in the container can read them. Backups from before v0.5.0 hold them in
  plaintext.
- **Volume backups are not snapshots.** Files are read while the app runs, so a database's
  files can come from different moments. Dump the database into the volume (`pg_dump`,
  `sqlite3 .backup`). Archives are full copies every night.
- **Replicas and overlapping releases share a volume.** Blue-green is suitable for
  stateless apps and apps designed for concurrent writers. A single-writer database
  on a writable volume needs an external database or a controlled maintenance
  procedure; one replica alone does not remove overlap. The desktop displays this
  boundary when configuring volumes.
- **Desktop management has explicit limits.** Every state-changing action (create,
  change, deploy, rollback, delete, backup) asks for a native confirmation in the main
  process that defaults to Cancel, one dialog at a time. Logs are bounded snapshots,
  and build output is shown after completion. The desktop prepares automatic deploy changes
  and live app deletion in the console. You run the command there. Restore, pruning and advanced integrations remain
  documented CLI/admin flows.
- **Some stored values are still in Turkish.** The CLI, the install output, the errors the
  server sends back, its journal lines and alarm texts are English. The desktop app is English
  by default and can switch to Turkish. Alarms and audit records saved by older versions keep
  their Turkish text, and a few stored state values (alarm severities in the database, the
  alarm sender's state file) stay Turkish because running servers depend on them (K-150,
  K-153).
- **Dockerfile builds only.** No buildpacks. [Private GitHub builds](docs/guides/private-git.md)
  use an archive of the exact commit, not a clone: no `.git` directory, no submodules, no
  symlinks, and Git LFS depends on the repository's GitHub archive setting. Disconnecting deletes
  the token on the server but cannot revoke it on GitHub (that needs a client secret Kadran does
  not hold); the guide lists the two revoke pages.
- **TOTP is a sign-in, not a per-action check.** With 8-hour sign-ins a session covers every admin
  call, destructive ones included; only turning TOTP off, replacing its secret, changing the
  sign-in length and deleting a live app ask for a fresh code. With 7-day sign-ins, deletes, restores, database upgrades,
  manual backups, GitHub connection changes, toggling automatic deploys and changing a watched
  branch also require a fresh code. Tokens cannot be revoked one by one: `logout` deletes the local copy, and invalidating
  all of them takes a re-enroll, a different sign-in length or `totp reset`. The desktop asks for
  codes in its console.
- **Single node.** No rate limiting on app traffic, no Cloudflare integration.

## Roadmap

| Phase | Scope | Status |
|---|---|---|
| **0** | Foundation: proto contract, store, audit chain, executor, SSH transport, bootstrap, CI | ✅ done, verified on a real server |
| **1** | Deployment loop: Docker driver, build engine, blue-green deploy, Caddy, rollback, live logs, health supervisor | ✅ done, verified on a real server |
| — | Operations: env vars, scaling, pruning, log caps | ✅ done |
| 2 | Cloudflare (DNS/WAF/DNS-01), secret vault, one-click services, volumes, TOTP | 🔨 volumes, the secret vault and TOTP done |
| 3 | Metrics, alerting, PTY bridge, file manager, editor | 🔨 alarms, Telegram delivery, crash notices and an external heartbeat done |
| 4 | Webhook receiver, deploy-on-push, cron manager | 🔨 GitHub branch polling, CI with deploy-only keys and private GitHub repositories (device flow) done |
| 5 | Offsite backups, Litestream, warm standby, DNS failover | 🔨 hourly local + encrypted offsite snapshots and volume backups done |
| 6 | Multi-node: `kadrand --mode=agent`, mTLS gRPC | ⏳ |

Deliberately **not** planned: a web panel. Management stays behind SSH, so there is no
browser-facing attack surface and no session cookie to steal.

## Development

```
proto/kadran/v1/     Single source of contract (api, exec)
cmd/kadrand/         Server daemon
cmd/kadran-exec/     Privileged executor — deliberately small
cmd/kadran-connect/  Forced-command stdio proxy
cmd/kadran/          Workstation CLI entry point (the commands and `kadran sidecar` are in internal/cli/, shared with the desktop console)
build/caddy/         Custom Caddy build (no file server)
internal/            Implementation packages
desktop/             Wails (Go) + React + Vite: one binary, light and dark themes, glass sidebar
deploy/              systemd units, offsite backup, alarm delivery, heartbeat
docs/                Architecture decision records
scripts/             Surface checks, mutation tests — and the tests for those checks
```

Requirements: Go 1.26.12+, Node 22.6+ (desktop only), [`buf`](https://buf.build/docs/installation),
Docker for integration tests.

```bash
go test -race ./...
go vet ./...
buf lint && buf generate            # after changing proto/
scripts/check-exec-surface.sh       # privileged-surface budget and invariants
scripts/check-exec-surface-test.sh  # ...and proof that the check actually fires
for s in scripts/mutate-*.sh; do bash "$s"; done   # mutation tests (also run in CI)
```

The mutation scripts break a protection on purpose and require at least one test to fail.
Each mutant must compile first; one that does not is reported as *not measured*, never as
*caught*.

<details>
<summary><b>Security checks against a live server</b></summary>

| Check | Expected | Measured |
|---|---|---|
| `sudo -u kadran docker ps` | permission denied | ✅ denied (root sees the containers) |
| `kadran` CLI as `root` or as the `kadran` user on the server | connection refused | ✅ reset by peer; `kadran-client` succeeds |
| `ssh kadran-client@server <anything>` | no shell | ✅ only gRPC protocol bytes come back — the forced command ignores the requested command |
| `systemd-analyze security <unit>` | low exposure | kadrand **1.3**, kadran-caddy 1.6, kadran-offsite 1.5, kadran-exec 2.4 |

</details>

<details>
<summary><b>Verbose logging</b></summary>

`kadrand` and `kadran-exec` take `-debug`, or read `KADRAN_DEBUG=1` (they are started by
systemd, where adding a flag means editing a unit):

```bash
sudo systemctl set-environment KADRAN_DEBUG=1 && sudo systemctl restart kadrand
```

**Keep it off outside of diagnosis.** At debug level, container environment variables,
request parameters and caller identities reach the systemd journal, where anyone who can
read `journalctl` can see them, outside the boundary [SECURITY.md](SECURITY.md) draws. Debug
level never changes what is written to the audit chain: wiring the two together would let
a switch flipped for troubleshooting write secrets into a permanent, hash-chained log.

</details>

## Contributing

Contributions are welcome; please read [CONTRIBUTING.md](CONTRIBUTING.md) first. Anything
touching `proto/kadran/v1/exec.proto` or `internal/exec` is held to a higher bar: new
privileged surface needs a written threat rationale and a test that has been **observed to
fail** when the protection is removed.

Security issues: **do not open a public issue.** See [SECURITY.md](SECURITY.md).

If Kadran is useful to you, starring the repository and reporting real-world findings help a
lot. You can also [support it on Ko-fi](https://ko-fi.com/erkanrzgc).

## License

[Apache License 2.0](LICENSE) © 2026 [erkanrzgc](https://github.com/erkanrzgc).
Third-party licenses ship with every release in `THIRD_PARTY_LICENSES.txt`, and with the
desktop app in `THIRD_PARTY_NOTICES.txt`.
