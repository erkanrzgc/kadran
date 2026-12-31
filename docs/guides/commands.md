# Commands

Every command of the `kadran` CLI, app databases, app Redis and the saved server list. `kadran <command> -h` shows the flags.

## Commands

| Command | What it does |
|---|---|
| `status` | Server and daemon status |
| `app create\|update\|list\|show\|delete` | Manage app definitions (`delete -live` for an app that is live: it needs TOTP and a new code) |
| `app auto-deploy on\|off <app> [target]` | Watch or stop watching the app’s GitHub or GitLab branch. `app show <app>` reports the last attempt. |
| `deploy <app>` | Build a commit and switch traffic to it; `-commit <sha>` pins one |
| `rollback <app>` | Switch traffic back to the previous release |
| `logs [-f] [-part name] <app>` | Stream the output of the live release, or of one of its side services |
| `prune [-dry-run] <app>\|-all` | Remove old releases' containers |
| `alarms` | List active failure conditions |
| `backup create\|list` | Snapshots of Kadran's own database |
| `backup restore <backup> root@server` | Put one back: apps, settings, history and two-step sign-in go back to that time ([details](operations.md)). App data is not touched |
| `app backup\|backups\|restore\|upgrade <app>` | Back up or restore app and side-service disks and managed databases, or upgrade a store app. Backups stop the app. Enable nightly backups with `app update -daily-backup <app>` (03:00–05:00 UTC) |
| `app update -previews '<pattern>' <app>` | Give the three newest matching branches their own address (`-previews off` removes them). They use the app's start command, so keep passwords out of it |
| `app files <app> [/folder]` | List a folder of the live release, or download a file with `-get /path` (read-only, at most 5 MB) |
| `app update -maintenance <app>` | Show visitors a maintenance page while the app keeps running; `-maintenance=false` ends it |
| `app update -pre-deploy\|-post-deploy '<command>' <app>` | Run a command with the new image before it takes over, or once it is live |
| `db create\|status\|backup\|backups\|restore\|upgrade\|delete <app>` | Give an app its own Postgres database ([details](#app-databases)) |
| `redis create\|status\|backup\|backups\|restore\|upgrade\|delete <app>` | Give an app its own Redis server ([details](#app-redis)) |
| `domain check <domain>` | Diagnose a missing certificate from your machine |
| `cloudflare connect\|status\|disconnect` | Let Kadran add missing DNS records at Cloudflare; the token stays on this computer |
| `gitlab connect\|disconnect root@server`, `gitlab status` | Let the server read the private GitLab projects you choose ([guide](private-git.md#private-gitlab-projects)) |
| `audit list\|verify` | Read and verify both audit chains |
| `bootstrap root@server` | Install or upgrade the server |
| `app delete -live -services <app>` | Remove a live app with its database, Redis and side services. The data stays; a last backup is taken first unless you add `-skip-backup` |
| `leftovers list\|remove root@server` | Show or delete for good the data, backups and images that deleted apps and previews left (`remove <app>` or `remove -all`) |
| `uninstall -keep-data\|-delete-data root@server` | Remove Kadran and its apps from the server ([details](operations.md)) |
| `key add\|list\|remove root@server` | Manage deploy-only keys for CI |
| `login [-recovery]` | Sign in with a TOTP code (or a recovery code) when TOTP is on |
| `session policy <ssh\|7d\|8h>` | Choose how long a sign-in lasts on a server ([guide](totp.md#choose-how-long-a-sign-in-lasts)) |
| `logout` | Delete the saved session on this machine |
| `totp status\|enable\|disable` | Manage two-step sign-in ([guide](totp.md)) |
| `totp reset root@server` | Turn TOTP off through root when the phone and recovery codes are lost |
| `vault save [-sudo] root@server` | Copy the server's vault key into [Vynk](https://github.com/erkanrzgc/vynk) on this computer, without showing it ([why](security-model.md)) |
| `server add\|list\|rm\|rename` | Manage the saved server list, shared with the desktop app |

Targets: empty means the local socket; `user@host[:port]` or `host` means SSH, with
`kadran-client` as the default user. Exit codes: `0` success · `1` error · `2` usage ·
`3` **audit chain broken**. `alarms` also exits `1` while alarms are active.

### App databases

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
  [volume backup](../../deploy/offsite/README.md#volume-backup--app-data-k-111) to copy them off the server.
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

### App Redis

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
  disk; the [volume backup](../../deploy/offsite/README.md#volume-backup--app-data-k-111) copies them off the server.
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

### Saved servers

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
