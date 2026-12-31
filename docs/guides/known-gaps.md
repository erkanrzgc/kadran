# Known gaps

The full list of current limits. The README has the short version.

Tracked in the open rather than hidden. Each is a real limitation today.

- **Only the daemon chain is anchored, and only with offsite backups** (see
  [Audit log](security-model.md#audit-log)). The executor's chain is verified on its own.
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
  and build output is shown after completion. The desktop prepares automatic deploy changes,
  live app deletion, cleanup of old versions and restores in the console. You run the command there.
- **Some stored values are still in Turkish.** The CLI, the install output, the errors the
  server sends back, its journal lines and alarm texts are English. The desktop app is English
  by default and can switch to Turkish. Alarms and audit records saved by older versions keep
  their Turkish text, and a few stored state values (alarm severities in the database, the
  alarm sender's state file) stay Turkish because running servers depend on them (K-150,
  K-153).
- **The slow-app alarm names the app, not the page**, and an app's own 404 or 500 answer is never replaced by Kadran's error page (K-219, K-220).
- **Store updates are tried, not used.** The weekly job checks that an app opens and keeps its data; nobody signs in. The desktop list cannot say which updates are major (K-223, K-225).
- **Without a Dockerfile, only Go, Python, Node.js and static sites** in the root of a GitHub or GitLab repository without symbolic links (K-209). Everything else
  needs a Dockerfile or a public image; there are no buildpacks. [Private builds](private-git.md)
  use an archive of the exact commit, not a clone: no `.git` directory, no submodules, no
  symlinks, and Git LFS depends on the archive the site produces. Disconnecting deletes
  the token on the server but cannot revoke it on GitHub (that needs a client secret Kadran does
  not hold) or on GitLab; the guide lists the pages where you do.
- **GitLab: only projects directly under a user or a group on gitlab.com** (K-215). Projects inside subgroups and self-hosted GitLab are refused. The
  token lasts at most 365 days and Kadran cannot renew it; the date is shown only if GitLab tells it.
- **TOTP is a sign-in, not a per-action check.** With 8-hour sign-ins a session covers every admin
  call, destructive ones included; only turning TOTP off, replacing its secret, changing the
  sign-in length and deleting a live app ask for a fresh code. With 7-day sign-ins, deletes, restores, database upgrades,
  manual backups, GitHub connection changes, toggling automatic deploys and changing a watched
  branch also require a fresh code. Tokens cannot be revoked one by one: `logout` deletes the local copy, and invalidating
  all of them takes a re-enroll, a different sign-in length or `totp reset`. The desktop asks for
  codes in its console.
- **Single node.** An app runs on one server. The request limit counts single visitors, it is not protection against DDoS (K-210). The Cloudflare connection only adds missing DNS records (K-198).
- **Deleting an app or a preview leaves its images on the disk** until you run `kadran leftovers remove` (K-213). Images of old releases of an app you
  still have, and Docker's build cache, are not cleaned up,
  and neither are unnamed Docker volumes that an image created on its own for a deleted app.
- **Not measured on a live server yet:** restoring an app database or Redis (K-171, K-172). Both were tested with real
  Docker on test machines.
- **Sleeping needs a quiet address (K-204).** A new public address is scanned by bots within minutes, and every visit keeps the app awake: a short sleep time may never be reached.
- **Not measured with a real token yet:** private GitLab projects (K-215).
