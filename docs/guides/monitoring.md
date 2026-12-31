# Monitoring, alerts and server care

What Kadran watches, what was measured, and how it tells you.

## Capabilities in detail

The existing server measurements are in [`docs/decisions.md`](../decisions.md).
Current desktop/proxy/lifecycle changes have separate local regression evidence in
the [quality completion record](../quality/2026-10-11-completion.md).

| Capability | Notes |
|---|---|
| **Git → container deploys** | Builds a commit's `Dockerfile`. Public Git by default; [private repositories](private-git.md) connect with `kadran github connect` (device flow) or `kadran gitlab connect` (a token), read-only, for the ones you select |
| **Blue-green releases** | Traffic moves only after the new release answers its HTTP health check |
| **Rollback** | Back to the previous release without rebuilding: ~18 s end to end, 55 of 55 probes returned `200` during the switch |
| **Automatic HTTPS** | Let's Encrypt through a custom Caddy build with no file server compiled in. Atomic config reloads. A restarted or crashed proxy gets its routes back within 10 s (measured before the typed proxy broker of K-143: 3 s after a restart, 7 s after a crash; not yet re-measured with the broker) |
| **Ready-made services** | Browse with `kadran service list`, attach a private database with `kadran service add blog mysql`, or remove it with `kadran service remove blog mysql` and keep its data |
| **Live logs** | `kadran logs -f <app>`, `-part mysql` for a side service; container logs are capped at 3 × 10 MiB |
| **Live traffic** | The desktop's Traffic page: requests per second, errors, answer time, most opened pages and visitors' IP addresses for the last minute. Counted in the proxy's memory (about 2 µs per request, measured), never written to disk; addresses are collected only while the page shows them and up to 30 s after |
| **History** | Requests and errors per hour, and the server's CPU, memory, disk and network every 5 minutes, kept for 30 days. No addresses or pages are stored. A gap means nothing was measured (K-218) |
| **Maintenance page** | `kadran app update -maintenance blog` answers visitors with a short page (503) while the app keeps running; `-maintenance=false` ends it. `-maintenance-title`, `-maintenance-text`, `-error-title` and `-error-text` set the words; the error page appears only when the app does not answer (K-220) |
| **Health supervisor** | Restarts failed releases with backoff and works without a connected client. After a reboot the apps come back on their own (sites answer ~19 s after the kernel boots) |
| **Hang detection** | If the daemon's loops stall or its database pool runs dry, it stops pinging systemd's watchdog (`WatchdogSec=60s`); systemd restarts it and a goroutine dump lands in the journal. Measured under real systemd in CI (K-115) |
| **Scaling, env vars, volumes** | `app update -replicas/-env/-volume`. Volumes are mounted `nodev,nosuid` |
| **Pruning** | Removes old releases' containers and always keeps the rollback target |
| **Backups** | Hourly SQLite snapshots with a tested restore path. Optional [encrypted offsite copy](../../deploy/offsite/README.md) with `age` public-key encryption: the server cannot decrypt its own past backups |
| **Volume backups** *(optional)* | Nightly, encrypted before anything leaves the unit. It can read every volume but has no network and no sockets. An archive restored from R2 on another machine matched the original file for file (owner, mode, checksum) |
| **Alarms** | Heal exhausted, backup failed, proxy not reconciled, low disk, app slower than 10 s for three minutes. Edge-triggered and persisted, so a restart does not fire them again. `kadran alarms` and the journal |
| **Alarm delivery** *(optional)* | Alarms, offsite failures and core-service crashes go to [Telegram, Gmail, Discord or Slack](../../deploy/notify/README.md). The daemon still has no network and cannot read their keys. A real alarm arrived within 34 s; a killed daemon was reported in 69 s while the site answered 937 of 937 requests |
| **Security checks** | Rejected SSH sign-ins, whether fail2ban really blocks, waiting updates and listening ports, for every server. [Details](#security-checks) |
| **Heartbeat** *(optional)* | A free-tier Cloudflare Worker ([`deploy/nabiz`](../../deploy/nabiz/README.md)) tells you when the alarm sender goes silent for 15 minutes, meaning it or the whole server is down |
| **Audit log** | Hash-chained, append-only logs on both sides of the privilege boundary. `kadran audit verify` checks both |
| **Request limit** | `kadran app update -rate-limit 120 blog` lets one visitor send 120 requests a minute (30 to 100000, `0` removes it); more get a 429 answer. IPv6 visitors are counted per /64 network, visitors behind Cloudflare by their real address, and behind another CDN together (K-210). Off by default. |
| **Sleep idle apps** | `kadran app update -sleep-after 30m blog` stops the app and its side services when idle. The next visit wakes them up. Off by default. |
| **Automatic deploys** | [Watch a branch](deploying.md#automatic-deploys-from-github-or-gitlab) for new commits without a workflow or webhook. Off by default. |
| **CI deploys** | Deploy-only SSH keys scoped to named apps and a [GitHub Actions example](deploying.md#continuous-deployment) |
| **Glass desktop management** | Apps, definitions, release history, deploy/rollback, bounded log snapshots, alarms, control-database backups, every app's Postgres and Redis, and audit details, starting from a card for every saved server. English/Turkish; light and dark themes, both with a glass sidebar that shows your desktop blurred behind it and content on opaque panels. [Download for Windows](https://github.com/erkanrzgc/kadran/releases/latest/download/Kadran-Setup.exe) (from v0.19.0) or build it in `desktop/`. [Desktop guide](desktop.md) |
| **Desktop console** | A floating panel (Ctrl+`) that runs the CLI's own commands. Each command is a block with its server, duration, result and copyable output, and the console suggests commands as you type. Reads run directly, changes and dangerous commands go through the same native confirmation as the buttons, root commands stay off until you enable them, and `totp enable` shows its secret in a card that is never saved. It is not a shell |
| **Typed proxy boundary** | Rootless `kadran-proxy` accepts only bounded domain/IP/port route sets. The daemon cannot reach raw Caddy admin or request file placeholders. [Upgrade guide](quality-upgrade.md) |
| **Serialized application operations** | Same-app deploy, rollback, update, delete, prune and heal share a cancelable queue; independent apps proceed separately. Health probes must finish reading the response body |

## Alerts on Telegram, Gmail, Discord or Slack

```bash
kadran notify telegram root@your-server   # or -sudo you@your-server
kadran notify gmail root@your-server      # a Google app password, never your account password
kadran notify discord root@your-server    # an incoming webhook URL, typed at a hidden prompt
kadran notify slack root@your-server      # the same for Slack
```

Kadran sends a test message first and changes nothing on the server if it fails. Only root can read
the keys on the server; the daemon never sees them (K-185, K-190). Details:
[deploy/notify/README.md](../../deploy/notify/README.md).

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

## Ask an AI assistant

`kadran mcp` connects an AI assistant to your saved servers over MCP. The **Agents** page of the desktop app shows the command for Claude, ChatGPT, Gemini
(Antigravity), OpenCode, Ollama and LM Studio. For Claude Code it is:

```sh
claude mcp add --scope user kadran "--" kadran mcp
```

The assistant names the server it means. A server you have not set on the Agents page is closed to it. To connect only one server, name it:
`kadran mcp -s my-server`; there reading is on from the start.

The assistant can read the status, apps, logs, alarms, traffic and the list of backups. On the Agents page you can also let it deploy, roll back
and back up, and choose the apps this covers; the same page lists what it did. The choices are kept on this computer, for each server.

- It can never delete anything, restore a backup or close a port through this connection.
- The limits cover this connection only. An agent that can run commands on your computer can run `kadran` itself, or edit the file with your choices.
- The name in the list is the one the agent gives itself.

It leaves out the values of environment variables, build errors and Kadran's list of visitor addresses. Logs are
different: `app_logs` passes them on exactly as the app wrote them, so a password or an address the app prints reaches the assistant, and whoever
can write to that log can write text it will read.
