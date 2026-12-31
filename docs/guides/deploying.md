# Deploy apps

Everything about getting an app live: from a repository, from a Docker image, from the store, and from CI.

## Deploy an app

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
([guide](domains.md#let-kadran-add-the-record-cloudflare), K-198). If a certificate still doesn't arrive,
`kadran domain check site.example.com kadran-client@your-server` checks DNS, ports 80/443,
the redirect and the certificate from your machine. Right after changing a record, add
`-wait 10m` (`kadran domain check -wait 10m site.example.com kadran-client@your-server`) to
wait until the DNS points at the server.

No domain yet? `-domain auto` gives the app a free test address made from the server's IP, such as
`blog.192-0-2-10.sslip.io`, with HTTPS (K-199). These names share one certificate limit with everyone
who uses the service, so move to your own domain for anything that matters.

A root domain also gets its `www` partner by default: `www.example.com` redirects (308, path and query kept) to `example.com`; `-no-www` turns that off and `-redirect <name>` adds more names ([guide](domains.md#www-and-other-names), K-152).

> [!TIP]
> Flags go **after the command and before positional arguments** (Go's `flag` package
> stops at the first positional one): `kadran app update -replicas 2 site host`.

**No Dockerfile in the repository?** Kadran writes one for Go, Python, Node.js, single-page and static sites on GitHub or GitLab (K-209):

```bash
kadran app create -auto-build -repo github.com/you/site -domain site.example.com site root@your-server
```

The first line of the deploy says what it found and how it starts. If the guess is wrong, set `-build-type node` or `-start "npm run serve"`; both can be
changed later with `kadran app update`, and `-no-auto-build` goes back to the repository's Dockerfile. The app must listen on the `PORT` it is given
(`-port`, 8080 by default). Values the build needs, such as `VITE_API_URL`, go in with `-build-arg` and stay readable in the image, so never put a secret there.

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

## Ready-made apps

```sh
kadran catalog monitoring                                   # what can be installed
kadran app install -domain status.example.com uptime-kuma   # installs it on the current server
```

Kadran builds each app from a pinned official image, creates the Postgres or Redis it needs, and prints the first sign-in. Apps never run as
root and get no access to Docker or the host. An app without a login of its own opens behind a password that Kadran creates; put the same
password in front of any other app with `kadran app update -protect <app>`.

A server that limits its Git sources with `--allow-repo` also has to allow `erkanrzgc/kadran`, where the recipes live.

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
  [guide](private-git.md#register-your-own-github-app).
- Upgrading from the older token-file setup (K-146) needs the `kadran-exec` drop-in cleaned
  first: remove `--git-credentials` and the old network lines (`RestrictAddressFamilies=`,
  `IPAddressDeny=`, `IPAddressAllow=`), then revoke the old token on GitHub. Private repositories
  also need `systemd-resolved`. The [guide](private-git.md#upgrading) has the
  messages.

**GitLab** works the same way with a token you create there (K-215). It is asked for with a hidden prompt and stored only on the server:

```bash
kadran gitlab connect root@your-server
kadran app create -repo gitlab.com/you/site -domain site.example.com site your-server
```

Public gitlab.com projects need no connection. The [guide](private-git.md#private-gitlab-projects) says which token to create.

## Continuous deployment

### Automatic deploys from GitHub or GitLab

Connect GitHub through `kadran-git` even for a public github.com repository. Public gitlab.com projects need no connection.
An admin can run `kadran app auto-deploy on site kadran-client@your-server` or prepare the command in **Applications**.
**Anyone who can push to the branch can run code on the server.**

Enabling records the current tip without deploying it. Kadran checks roughly once a minute and may skip intermediate pushes.
It skips commits with an existing release for this app, including failed builds. After an interruption, check the live release and deploy manually.
An automatic deploy is stopped after 45 minutes, and nothing is deployed if the repository name starts to point to another repository.
To watch a different branch, run `on` again after changing it. Use `off` even if the connection is gone.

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
What the scope does and does not protect is in [SECURITY.md](../../SECURITY.md) (K-131).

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
      KADRAN_VERSION: v0.32.0  # the release your server runs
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
