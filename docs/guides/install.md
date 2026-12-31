# Install and upgrade

How to install the client, prepare a server and upgrade both. For the short version see the [README](../../README.md#quick-start).

## Requirements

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
- **`systemd-resolved`** (with its stub at `127.0.0.53`) is needed for private GitHub and GitLab
  repositories only. Without it the installer warns, skips the `kadran-git` service, and public
  repositories deploy as usual. If `kadran-git` is already set up on the server, the installer
  stops instead. See the [private repositories guide](private-git.md#upgrading).
- **Cloud images that disable root login** (GCP's Debian ships `PermitRootLogin no`): use
  `bootstrap -sudo user@server`. Root SSH stays closed. Open 80/443 in the provider's
  firewall; on GCP, use a rule with a target tag so only this machine is exposed.
- **GCP: never add `kadran-client` to instance or project SSH metadata.** The guest agent
  manages the keys of every metadata user and puts them in the `docker` and
  `google-sudoers` groups: `kadran-client` would lose its forced command and gain root.
  Unrelated metadata users, an agent restart and a reboot were measured not to touch it
  (K-121).

## 1. Install the client

Linux and macOS, into `~/.local/bin`:

```bash
curl -fsSL https://raw.githubusercontent.com/erkanrzgc/kadran/main/scripts/get-kadran.sh | sh
```

With Homebrew (macOS and Linux):

```bash
brew tap erkanrzgc/kadran https://github.com/erkanrzgc/kadran
brew install erkanrzgc/kadran/kadran
```

Windows, into `%LOCALAPPDATA%\Programs\kadran`, added to your user `Path` (the [desktop setup](desktop.md) can install the same command):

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

## 2. Bootstrap the server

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
  ([K-112](../decisions.md)).

</details>

Optional hardening: limit builds to specific repositories with the executor's
`--allow-repo owner/name,…` flag (see the top of
[`deploy/systemd/kadran-exec.service`](../../deploy/systemd/kadran-exec.service)).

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
>   lifecycle rules for that prefix before migrating ([offsite guide](../../deploy/offsite/README.md)).
> - **Desktop app:** saved profiles move to the new app directory on first start, and their
>   targets become `kadran-client@…`.
