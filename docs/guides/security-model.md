# Architecture and security model

How Kadran is split into processes, what each one may do, and how that was checked. Report vulnerabilities through [SECURITY.md](../../SECURITY.md).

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
backup can generate codes; offsite backups are encrypted. [TOTP guide](totp.md),
K-155.

### Secrets are sealed with the executor's key

Environment values are sealed with [age](https://age-encryption.org) to the executor's
public key before they reach the database (v0.5.0, [K-123](../decisions.md)). The daemon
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
  backup key: without it the values cannot be recovered. With [Vynk](https://github.com/erkanrzgc/vynk)
  on your computer, `kadran vault save root@server` (or **Save to Vynk** on the Security page)
  copies the key into it without showing it; the server keeps its own copy. Otherwise
  `sudo cat` that file to copy it.
  Upgrading a server that already has values: create and save the key **before**
  `bootstrap` seals them ([v0.5.0 notes](../../CHANGELOG.md)).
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
chain in its place. That was found by measurement and fixed ([K-100, K-102](../decisions.md)).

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
original. All of it is in [`docs/decisions.md`](../decisions.md).
