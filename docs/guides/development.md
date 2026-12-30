# Development

Layout, checks and debugging. Read [CONTRIBUTING.md](../../CONTRIBUTING.md) before sending a change.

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
read `journalctl` can see them, outside the boundary [SECURITY.md](../../SECURITY.md) draws. Debug
level never changes what is written to the audit chain: wiring the two together would let
a switch flipped for troubleshooting write secrets into a permanent, hash-chained log.

</details>
