# Deploying GSE Terminal on a VM

<!-- Lives here rather than at /DEPLOYMENT.md, which .gitignore excludes. -->

Single Linux VM running the whole stack under Docker Compose: the Go app,
Postgres, QuestDB, Redis, and Caddy for TLS. Verified against the compose
files in this repo.

## What you need

- A VM with **4 GB RAM minimum** (2 GB QuestDB + 2 GB app; the app image
  carries a headless Chromium for the daily scrape) and ~20 GB disk.
- Docker Engine with the Compose plugin.
- A DNS A/AAAA record for your domain pointing at the VM, resolving
  **before** you start the stack — Caddy requests the certificate on boot.
- Ports 80 and 443 open. Nothing else needs to be reachable.

## First deploy

The stack lives at `/home/teckdroids/apps/gse-terminal`. The systemd units in
this directory hard-code that path, so if you clone somewhere else, edit
`WorkingDirectory`, `EnvironmentFile` and `ExecStart` in them to match before
installing.

```bash
mkdir -p /home/teckdroids/apps
git clone <repo> /home/teckdroids/apps/gse-terminal && cd /home/teckdroids/apps/gse-terminal

cp .env.example .env
```

Edit `.env`. The values that matter for a public deploy:

| Variable | Value |
|---|---|
| `APP_ENV` | `production` (the prod overlay also forces this) |
| `JWT_SECRET` | `openssl rand -hex 32` — production refuses to start under 32 chars |
| `POSTGRES_PASSWORD` | something other than the example |
| `ALLOWED_ORIGINS` | `https://your.domain` — the browser refuses the WebSocket otherwise |
| `APP_BASE_URL` | `https://your.domain` — used for links in alert emails |
| `APP_DOMAIN` | `your.domain` — drives the TLS certificate |
| `ACME_EMAIL` | where Let's Encrypt sends expiry warnings |
| `METRICS_TOKEN` | `openssl rand -hex 32`, or leave empty to disable `/metrics` |
| `GOOGLE_REDIRECT_URL` | `https://your.domain/auth/google/callback` if OAuth is on |

Then bring it up:

```bash
make vm-up          # docker compose -f docker-compose.yaml -f docker-compose.prod.yaml up -d --build
make vm-logs
```

First boot prints a generated `admin` password **once**. Save it.

Survive reboots:

```bash
sudo cp deploy/gse-terminal.service /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now gse-terminal
```

## What the production overlay changes

`docker-compose.prod.yaml` is an overlay, not a replacement — always pass
both files (the `make vm-*` targets do).

- **Caddy** terminates TLS on 80/443 and proxies to the app. Certificates
  are issued and renewed automatically; they live in the `caddy_data`
  volume, so don't delete it.
- **The app is not published on the host.** Only Caddy is reachable from
  outside. Postgres, QuestDB, and Redis stay bound to `127.0.0.1` for
  local `psql`/backup access.
- **`TRUST_PROXY=true`**, so the app reads the client address from
  `X-Forwarded-For`. Without it every request carries Caddy's address and
  all rate limiters collapse into one bucket — five failed logins would
  lock out every user. Only safe because the app isn't directly reachable.
- **`/metrics` is blocked at the proxy** and, in the app, requires
  `Authorization: Bearer $METRICS_TOKEN`. It stays off entirely when the
  token is unset. Scrape it over the private network or an SSH tunnel.
- **Container logs are capped** at 10 MB x 5 per service. The default
  json-file driver is unbounded and will otherwise fill the disk.
- **Everything restarts unless stopped.**

## Backups

`scripts/backup.sh [dest]` (or `make backup`) dumps Postgres logically and
archives the QuestDB volume between `SNAPSHOT PREPARE` and `SNAPSHOT
COMPLETE`, so the copy is consistent while the database keeps serving.
Older directories are pruned after `BACKUP_RETAIN_DAYS` (14 by default).

Nightly, at 16:30 UTC — an hour after the scrape lands:

```bash
sudo cp deploy/gse-backup.service deploy/gse-backup.timer /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now gse-backup.timer
```

Restore:

```bash
# Postgres — pg_restore can't read custom-format dumps from a pipe, so copy first
gunzip -c backups/<stamp>/postgres-gse_db.dump.gz > /tmp/pg.dump
docker cp /tmp/pg.dump gse_postgres:/tmp/pg.dump
docker exec gse_postgres pg_restore -U gse_user -d gse_db --clean /tmp/pg.dump

# QuestDB — stop the app first so nothing writes mid-restore
docker compose stop app questdb
docker run --rm -v gse-terminal_questdb_data:/data -v "$PWD/backups/<stamp>":/b \
  alpine:3.19 sh -c 'rm -rf /data/* && tar xzf /b/questdb-data.tar.gz -C /data'
docker compose start questdb app
```

## Updating

```bash
cd /home/teckdroids/apps/gse-terminal && git pull && make vm-up
```

The Go binary and UI are baked into the image, so a rebuild is required for
any code change — `restart` alone re-runs the old binary. Schema migrations
run automatically at boot.

### A Caddyfile change needs a recreate, not a reload

`deploy/Caddyfile` is bind-mounted as a **single file**, and Docker binds a
single-file mount by inode. `git pull` does not edit the file in place — it
writes a new one and renames over the old — so after a pull the container is
still holding the previous inode and cannot see the change:

```
host:      $ stat -c %i deploy/Caddyfile              # 2171473
container: $ stat -c %i /etc/caddy/Caddyfile          # 2151100  <- stale
```

The trap is that everything still reports success. `caddy validate`,
`caddy adapt` and `caddy reload` all run **inside** the container, so they
read the stale file, find it valid, and exit 0 — while changing nothing.
Nothing in the logs says otherwise; the only symptom is that the new
directive is missing from the response.

Recreate the container instead:

```bash
docker compose -f docker-compose.yaml -f docker-compose.prod.yaml \
  up -d --force-recreate caddy
```

Certificates live in the `caddy_data` volume, so this costs about a second
of downtime and does not re-request anything from Let's Encrypt.

To confirm the container actually sees the file you edited:

```bash
docker compose ... exec caddy grep -c Strict-Transport /etc/caddy/Caddyfile
```

A directive you just added reading `0` there means the mount is stale, not
that the config is wrong.

### A change to the query layer needs the derived cache flushed

Every read that goes through `cachedJSONBytes` is stored in Redis under
`gse:data:*` for six hours. The TTL is a safety net, not the freshness
mechanism — an upload or a scrape invalidates the namespace explicitly. A
**deploy does not**, because normally the data has not changed.

That assumption breaks whenever a release changes how a stored value is
*computed* rather than what is stored. The new binary is live, the query is
fixed, and the endpoint still serves the old answer from cache until the
TTL runs out. This has bitten twice: #5 (excluding zero closes from the
chart queries) appeared not to work at all, and #24 (rebuilding the OHLC
bars) would have, because the pre-deploy check that measured the problem
had itself repopulated the cache with the wrong bars.

After deploying a change to anything under `internal/repository` or to a
handler's cache key, flush the namespace:

```bash
docker compose -f docker-compose.yaml -f docker-compose.prod.yaml \
  exec -T redis redis-cli --scan --pattern 'gse:data:*'          # look first
docker compose -f docker-compose.yaml -f docker-compose.prod.yaml \
  exec -T redis sh -c "redis-cli --scan --pattern 'gse:data:*' | xargs -r redis-cli DEL"
```

Order matters: recreate the app **first**, then flush. Flushing while the
old binary is still serving lets any request in the gap refill the cache
with exactly the values you are trying to remove.

Then confirm the keys are actually gone:

```bash
docker compose ... exec -T redis redis-cli --scan --pattern 'gse:data:*'
```

Empty is the only acceptable answer. The piped `xargs` form above has been
observed to exit 0 while deleting nothing when it is nested inside
`sh -c` inside `exec -T`; if keys survive, delete them by name:

```bash
docker compose ... exec -T redis redis-cli DEL gse:data:history:MTNGH:1d
```

`gse:llm:*` is deliberately a separate namespace so a daily scrape does not
discard LLM output and burn the provider quota on the next page load. Leave
it alone unless the release changed how insights are generated.

## Operational notes

- **The daily scrape** runs at 16:30 UTC and drives a headless Chromium
  inside the app container. It needs the 2 GB limit; if the container is
  OOM-killed each afternoon, that's the cause.
- **Stale data**: when the newest session is two or more trading days old,
  every admin with browser notifications enabled gets a push, repeated daily
  until it catches up. This needs the VAPID keys set.
- **Blocked scrapes**: `"blocked":true` on a `GSE download failed` log line
  means gse.com.gh served its Cloudflare bot challenge. Retrying or
  redeploying won't help. Open the trading page in a normal browser, filter
  to the missing dates, export the CSV and upload it from the admin panel;
  re-uploading a date replaces its rows. The lasting fix is for the exchange
  to allowlist the server's address or provide a feed.
- **Health**: `/healthz` is liveness, `/readyz` checks Postgres, Redis, and
  QuestDB. Both are unauthenticated and safe to expose.
- **Data lives in Docker volumes** (`gse-terminal_postgres_data`,
  `gse-terminal_questdb_data`). Compose prefixes them with the project name,
  which defaults to the checkout's directory name — clone into a directory
  with a different name and they change with it, which is why the restore
  command above names the volume explicitly. Check with `docker volume ls`
  before restoring: `docker run -v` on a name that doesn't exist creates an
  empty volume and restores into that, leaving the live data untouched.
  `docker compose down -v` destroys them.
- **Log inspection**: `make vm-logs`. The overlay sets `LOG_FORMAT=json`
  for shipping to a collector.
