<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/kadran-wordmark.svg" />
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/kadran-wordmark-dark.svg" />
  <img src="docs/assets/kadran-wordmark-dark.svg" alt="KΛDRΛN" width="480" />
</picture>

### Run your apps on your own server, with a control panel that never runs as root.

Deploy from Git, install ready-made apps, and manage every server from one desktop app or the command line.

[![CI](https://github.com/erkanrzgc/kadran/actions/workflows/ci.yml/badge.svg)](https://github.com/erkanrzgc/kadran/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/erkanrzgc/kadran?color=F59E0B)](https://github.com/erkanrzgc/kadran/releases)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache_2.0-0E1116.svg)](LICENSE)
[![Go 1.26.12+](https://img.shields.io/badge/Go-1.26.12%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/dl/)

[Quick start](#quick-start) · [Features](#features) · [Security](#why-it-is-different) · [Documentation](#documentation) · [Known gaps](#known-gaps) · [Changelog](CHANGELOG.md)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/desktop-overview-dark.png" />
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/desktop-overview-light.png" />
  <img src="docs/assets/desktop-overview-light.png" alt="The Kadran desktop app: two servers, eight apps, live traffic and recent deployments" width="880" height="564" />
</picture>

<sub>The Kadran desktop app with sample data.</sub>

</div>

## Quick start

You need a Linux server with systemd and Docker, and SSH access to it ([requirements](docs/guides/install.md#requirements)).

**1. Install Kadran on your computer.** No administrator rights needed.

```bash
curl -fsSL https://raw.githubusercontent.com/erkanrzgc/kadran/main/scripts/get-kadran.sh | sh   # Linux, macOS
```

```powershell
irm https://raw.githubusercontent.com/erkanrzgc/kadran/main/scripts/get-kadran.ps1 | iex          # Windows
```

**2. Prepare the server, once.** Connect to it with plain `ssh` first and accept its host key: Kadran never prompts for it.

```bash
kadran bootstrap root@your-server          # or: kadran bootstrap -sudo you@your-server
```

**3. Put something on it.** Point the domain at the server, then install a ready-made app or deploy your own repository.

```bash
kadran app install -domain status.example.com uptime-kuma kadran-client@your-server

kadran app create -repo github.com/you/site -domain site.example.com -port 8080 site kadran-client@your-server
kadran deploy site kadran-client@your-server
```

No domain yet? `-domain auto` gives the app a free HTTPS address for testing.

**Prefer a window?** Download [`Kadran-Setup.exe`](https://github.com/erkanrzgc/kadran/releases/latest/download/Kadran-Setup.exe) for Windows
10 and 11; it can install the `kadran` command too. It is not code-signed yet, so Windows may warn about an unknown publisher; compare it with the release's `SHA256SUMS`. Homebrew, building
from source and upgrades are in the [install guide](docs/guides/install.md).

## Features

### 332 ready-made apps

Pick n8n, Grafana, Nextcloud, Vaultwarden or one of the others, give it an address, and Kadran installs it with the Postgres or Redis it needs. Every
app in the list was installed and opened before it was added, and runs as a non-root user. Apps without a login of their own open behind a password.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/desktop-store-dark.png" />
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/desktop-store-light.png" />
  <img src="docs/assets/desktop-store-light.png" alt="The app store with 332 apps in categories" width="880" height="564" />
</picture>

### From a push to a live site

Kadran builds your `Dockerfile`, or writes one for a Go, Python, Node.js or static project that has none, and moves traffic only after the new release answers its health check. If it does not, the old one keeps serving.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/desktop-app-dark.png" />
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/desktop-app-light.png" />
  <img src="docs/assets/desktop-app-light.png" alt="An app's page: live release, automatic deploys, branch previews and deploy commands" width="880" height="564" />
</picture>

| Deploying | What you get |
|---|---|
| **Automatic deploys** | Watch a GitHub or GitLab branch, or deploy from CI with a key that can only deploy the apps you name |
| **Branch previews** | The three newest matching branches get their own address. Previews never receive the app's secrets, disks or databases |
| **Rollback** | Back to the previous release without rebuilding |
| **Deploy commands** | Run a migration before the new release takes over; if it fails, nothing changes |
| **Private repositories** | Connect GitHub with a code or GitLab with a token, read-only, for the repositories you select |
| **Docker images** | Publish a public image without a repository or a Dockerfile |
| **HTTPS** | Let's Encrypt certificates by themselves, `www` redirects, and missing DNS records added at Cloudflare if you connect it |

### Data that stays safe

| Data | What you get |
|---|---|
| **Databases** | Each app can have its own Postgres and Redis, reachable by that app only and backed up every night |
| **37 ready-made services** | Add MySQL, MongoDB, a search server or a queue next to an app with `kadran service add` |
| **App backups** | Back up and restore an app together with its disks, side services and databases |
| **Offsite copies** *(optional)* | Encrypted before they leave, with a key the server does not have |

### Know what is going on

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/desktop-traffic-dark.png" />
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/desktop-traffic-light.png" />
  <img src="docs/assets/desktop-traffic-light.png" alt="Live traffic: requests per second, answer time, most opened pages and answer codes" width="880" height="564" />
</picture>

| Operations | What you get |
|---|---|
| **Live traffic** | Requests, errors, answer times and most opened pages of the last minute, never written to disk |
| **Alerts** | Crashing apps, failed backups, low disk and more, on Telegram, Gmail, Discord or Slack |
| **Self-healing** | Stopped apps start again by themselves, also after a reboot |
| **Server security** | Rejected sign-ins, fail2ban, waiting updates and open ports; close a port without locking yourself out |
| **Request limit** | Stop one visitor from sending an app too many requests; real visitors are counted behind Cloudflare too |
| **Sleeping apps** | Idle apps stop to free memory and wake up on the next visit |
| **AI assistants** | Claude, ChatGPT, Gemini and open models read a server over MCP; you choose if they may deploy, roll back or back up, and in which apps |

## Why it is different

Most self-hosted panels hold the Docker socket, and access to that socket is root access. One bug in such a panel, in a template or in an npm
dependency can hand over the whole server.

Kadran splits the work. The part that talks to you cannot reach Docker, and the part that can reach Docker accepts only a short list of typed requests.

```
 YOUR COMPUTER            YOUR SERVER

 desktop app  ┐           ┌──────────────────────┐  typed   ┌──────────────────────┐
 kadran CLI   ┴── SSH ──► │ kadrand              │ requests │ kadran-exec          │
                          │ not root, no Docker, │ ───────► │ root, small, accepts │ ──► Docker
                          │ no network access    │          │ only its schema      │
                          └──────────────────────┘          └──────────────────────┘
```

- **The schema is the whitelist.** There is no field for `privileged`, a host path or a free-form command, so a compromised daemon cannot even ask.
- **The privileged part stays small.** CI fails the build if it grows past 3000 lines.
- **No control port and no web panel.** The way in is SSH, with a key that can run a single command. Two-step sign-in is optional.
- **Secrets are sealed.** The daemon stores them but cannot read them back. A running container still sees its own.
- **Both sides keep an audit log** whose entries are chained, and `kadran audit verify` checks them.
- **Claims are measured.** Tests and measurements on real servers, including the ones that proved us wrong, are in [`docs/decisions.md`](docs/decisions.md) (Turkish).

Read the full [architecture and security model](docs/guides/security-model.md).

## Documentation

| Guide | What is in it |
|---|---|
| [Install and upgrade](docs/guides/install.md) | Requirements, client, server, building from source, upgrading |
| [Deploy apps](docs/guides/deploying.md) | Repositories, images, the app store, automatic deploys, GitHub Actions |
| [Commands](docs/guides/commands.md) | Every CLI command, databases, Redis, saved servers |
| [Domains and HTTPS](docs/guides/domains.md) | DNS steps for about 50 providers, Cloudflare, `www` and other names |
| [Private repositories](docs/guides/private-git.md) | GitHub and GitLab access, using your own GitHub App |
| [Monitoring and alerts](docs/guides/monitoring.md) | Measurements, alerts, security checks, AI assistants |
| [Offsite backups](deploy/offsite/README.md) | Encrypted copies outside the server, and how to restore them |
| [Two-step sign-in](docs/guides/totp.md) | Turning on TOTP, session length, recovery |
| [Security model](docs/guides/security-model.md) | Processes, privileges, sealed secrets, audit log |
| [Desktop app](docs/guides/desktop.md) · [Daily operations](docs/guides/operations.md) | Turkish |

## Known gaps

> [!NOTE]
> Kadran serves real sites, but it is young and maintained by one person. Read this list before you rely on it.

- **One server per app.** You can manage many servers, but an app does not spread over several of them.
- **Some parts have not run on a live server yet.** App databases, Redis, sleeping apps and branch previews were tested with real Docker on test machines.
- **ARM servers** are covered by CI on real ARM hardware, but nobody has installed one yet.
- **Without a Dockerfile, five kinds of project.** Go, Python, Node.js, single-page and static sites on GitHub or GitLab. Others need a Dockerfile or an image.
- **Backing up an app stops it** while its disks are copied. Database backups do not.
- **The desktop app is for Windows.** On macOS and Linux, use the CLI.

The [full list](docs/guides/known-gaps.md) has the details, and [SECURITY.md](SECURITY.md) says what is out of scope.

## Roadmap

Done: the deploy loop, app store, databases and services, backups, previews, alerts, security checks and the desktop app.
Later: running one app on several servers, scheduled jobs, a standby server. A web panel is deliberately **not** planned.

## Contributing

Contributions are welcome. Start with [CONTRIBUTING.md](CONTRIBUTING.md) and the [development guide](docs/guides/development.md).
Found a security issue? **Do not open a public issue**; follow [SECURITY.md](SECURITY.md).

If Kadran is useful to you, a star or a report from your own server helps a lot. You can also [support it on Ko-fi](https://ko-fi.com/erkanrzgc).

## License

[Apache License 2.0](LICENSE) © 2026 [erkanrzgc](https://github.com/erkanrzgc). Third-party licenses ship with every release.
