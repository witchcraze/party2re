# Deployment

This document is for operators who run the published container image on a single
host. Contributors use the [development page](../development/README.md) instead.

## Container image

`ghcr.io/witchcraze/party2re` is published for `linux/amd64` and `linux/arm64`:

| Tag | Content |
| :--- | :--- |
| `main` | Newest build of the `main` branch, made at every merge: also changes that are in no release yet |
| `latest` | Newest release, whatever its number. A trial version does not count |
| `1` | Newest release of version 1. Before version 1 there is no tag `0` |
| `1.2` | Newest `1.2.x`: fixes only, and none once `1.3` is out. The same holds for `0.1` |
| `1.2.3` | Exactly this release |
| `1.2.3-rc.1` | A trial version before a release |
| `sha-<7-digit commit>` | One specific `main` or release commit |

Any upgrade may need work from you. The
[release notes](https://github.com/witchcraze/party2re/releases) name it; what only `main` has is
in the [merged pull requests](https://github.com/witchcraze/party2re/pulls?q=is%3Apr+is%3Amerged).
Which tag you follow, and when you upgrade, is your decision.

Only the newest release is fixed. You may skip versions within a major version, but before a
new major version, upgrade to the last release of the previous one.

The image contains only the server binary, which also creates and updates its database: no shell.
One container serves HTTP and runs the scheduled work. Run a single instance;
several instances have not been audited ([#1574](https://github.com/witchcraze/party2re/issues/1574)).

## Docker Compose example

Save this as `compose.yaml` in an empty directory. Replace every `change-me`
before the first start: MariaDB reads its passwords only when it initializes a
new volume. The password in `PARTY2_DB_DSN` must equal `MARIADB_PASSWORD`.
[Environment variables](../development/environment-variables.md) lists the optional settings.
Commented lines show a default or an optional setting. Start without changing them;
[When to change a setting](#when-to-change-a-setting) tells which one helps with what.

```yaml
x-logging: &logging
  driver: local # rotates by itself; Docker's default driver, json-file, grows without limit

# The image packs. "latest" follows new versions; a number such as 0.1.0 stays. See "Image packs".
x-pictures: &pictures ghcr.io/witchcraze/party2re-pack-dewdrop:latest # people, monsters and places
x-marks: &marks ghcr.io/witchcraze/party2re-pack-crest:latest # small marks that go with any style

services:
  # One Go process that also serves the built JavaScript and CSS; there is no Node.js service.
  app:
    image: ghcr.io/witchcraze/party2re:0.2
    environment:
      PARTY2_DB_DSN: party2:change-me@tcp(mariadb:3306)/party2?parseTime=true
      PARTY2_VALKEY_ADDR: valkey:6379
      # Only nginx may say who the client is. Never trust a whole network here: anyone
      # who connects from it could then invent an address and escape the rate limits.
      PARTY2_TRUSTED_PROXIES: 10.213.0.10
      # The image packs mounted below, the preferred one first.
      PARTY2_ASSET_PACKS: /packs/pictures,/packs/marks
      # Share pages need the public HTTPS address.
      # PARTY2_PUBLIC_BASE_URL: https://game.example
      # Connections to MariaDB. Raise it only if requests wait for a connection (Troubleshooting).
      # PARTY2_DB_MAX_OPEN_CONNS: "25"
      # Go's memory goal, GOMEMLIMIT, is unset. It would be a goal, not a limit for the container.
      # "info" is the default; "debug" is for development only.
      # PARTY2_LOG_LEVEL: info
    depends_on:
      mariadb:
        condition: service_healthy
      valkey:
        condition: service_healthy
    networks: [default, proxy]
    ports:
      # This host only: plain HTTP carries passwords. "8080:8080" would open it to everyone.
      - "127.0.0.1:8080:8080"
    volumes:
      - { type: image, source: *pictures, target: /packs/pictures }
      - { type: image, source: *marks, target: /packs/marks }
    stop_grace_period: 30s # the server finishes running requests and scheduled work for up to 20 seconds
    restart: unless-stopped # also after a reboot; the volumes keep the data
    logging: *logging

  # These two never run. They make "docker compose up -d" look for a newer pack, which a mount alone does not.
  pictures: { image: *pictures, pull_policy: always, scale: 0 }
  marks: { image: *marks, pull_policy: always, scale: 0 }

  # Optional: starts only with COMPOSE_PROFILES=https. See "HTTPS with nginx" for its settings.
  nginx:
    image: nginx:latest
    profiles: [https]
    depends_on: [app]
    networks:
      proxy:
        ipv4_address: 10.213.0.10 # the address in PARTY2_TRUSTED_PROXIES
    ports:
      # IPv4 only: Docker would show nginx every IPv6 player under one address.
      - "0.0.0.0:80:80"
      - "0.0.0.0:443:443"
    volumes:
      - ./nginx:/etc/nginx/conf.d:ro
    restart: unless-stopped
    logging: *logging

  mariadb:
    image: mariadb:12.3
    stop_grace_period: 5m # Docker kills it after 10 seconds otherwise, perhaps before everything is written
    # The image's own values. Raise the buffer pool if reads from disk are slow and memory is free.
    # Connections must cover PARTY2_DB_MAX_OPEN_CONNS and your own; each one also takes memory.
    # Leave innodb_flush_log_at_trx_commit at 1: any other value can lose play that was saved.
    # command: ["--innodb-buffer-pool-size=128M", "--max-connections=151"]
    environment:
      MARIADB_DATABASE: party2
      MARIADB_USER: party2
      MARIADB_PASSWORD: change-me
      MARIADB_ROOT_PASSWORD: change-me-too
    healthcheck:
      test: ["CMD", "healthcheck.sh", "--connect", "--innodb_initialized"]
      interval: 2s
      timeout: 5s
      retries: 30
      start_period: 120s # first initialization of a new volume
    volumes:
      - mariadb-data:/var/lib/mysql
    restart: unless-stopped
    logging: *logging

  valkey:
    image: valkey/valkey:9-alpine
    stop_grace_period: 5m # as for MariaDB
    # appendonly writes every change, by default once a second, so a crash loses about a second;
    # save adds snapshots. Rewriting either file needs free memory and disk.
    # There is no memory limit by default. If you add "--maxmemory", keep the default policy
    # noeviction: Valkey then refuses writes at the limit, while any other policy would delete
    # sessions and unfinished work.
    command: ["valkey-server", "--save", "60", "1", "--appendonly", "yes"]
    volumes:
      - valkey-data:/data
    healthcheck:
      test: ["CMD", "valkey-cli", "ping"]
      interval: 2s
      timeout: 5s
      retries: 30
    restart: unless-stopped
    logging: *logging

networks:
  proxy:
    ipam:
      config:
        - subnet: 10.213.0.0/24 # fixed, so that nginx keeps its address; if you use this range, change all three

volumes:
  mariadb-data:
  valkey-data:
```

Both volumes hold game state. Valkey is not a disposable cache: it also keeps
sessions and [scheduled work](../architecture.md#where-state-lives).
`docker compose down -v` deletes both.

## Image packs

The container image contains no art, only a plain fallback for each kind of
image, so that every pack keeps its own license and version. The example mounts
two [image packs](../assets/packs.md) that are published as images of their own:
one for people, monsters and places, and `crest` for the small marks.

Every `docker compose up -d` compares the packs with the published ones. Only when a pack
changed does it download it and replace the server's container, which takes some seconds.
To receive new images without doing anything, let the host run it every night, for example
with this line in `crontab -e`. It updates nothing but the packs:

```text
0 5 * * * cd /path/to/party2 && docker compose up -d --quiet-pull
```

- **Keep or go back to a version:** write its number instead of `latest` in the first lines of the
  example. A numbered version never changes.
- **Another style:** write another [published pack](https://github.com/witchcraze/party2re_image/releases)
  instead of `dewdrop`.
- **Several styles to choose from:** mount more styles in the same way, each with its two lines and
  its service, and add them to the end of `PARTY2_ASSET_PACKS`. The first one stays what everybody
  sees. Each player can choose another for their own screen, with `＠けしき` at home.
- **A top page that changes with the time of day:** with several styles in use, name their hours.
  Each player's own clock counts. For example, with `lantern` from 16:00 to 4:00:

  ```yaml
  PARTY2_ASSET_PACKS: /packs/pictures,/packs/marks,/packs/evening
  PARTY2_PACK_HOURS: "4:dewdrop,16:lantern"
  ```

- **No packs:** remove `PARTY2_ASSET_PACKS`, both mounts, the services `pictures` and `marks` and
  the two lines `x-pictures` and `x-marks`. Every image is then the fallback.
- **Registry not reachable:** the running server is not affected, but `docker compose up -d` stops with
  an error. `docker compose up -d --pull missing` uses the packs that are already here.
- **Without image mounts:** they need Docker Engine 28 and Docker Compose 2.35 or later. Otherwise,
  and without Docker, unpack the zip files of the releases and name their directories in
  `PARTY2_ASSET_PACKS`. With Docker, remove the same parts as for no packs, except the variable, and
  mount the directories by `- ./packs:/packs:ro`. This also serves for your own pack. Stop the server before you change the files, because it reads them only at startup.

The server never downloads a pack. Browsers fetch only the images that changed.

The public page of image credits shows how each image in use was made, its
creator, license and required credits. Each published pack also holds them in `LICENSE.txt`
and `pack.json`. Before using a pack, check that its licenses allow you to publish it.

## First start

```sh
docker compose pull
docker compose up -d
curl -i http://127.0.0.1:8080/health
```

`200` means only that the server is running. It connects to both stores before it
listens, but `/health` does not check them again. The server now answers on this host
only; players reach it through [HTTPS](#https-with-nginx).

If `app` stops while this very first start still creates the database, every later start fails
with `migration 001_baseline` and `already exists`. Nobody has played yet, so delete the unfinished
volumes and start again: `docker compose down -v`, then `docker compose up -d`. Never do this to a
server that has been played on.

## HTTPS with nginx

This adds nginx in front of the server. Another reverse proxy on the host works too, if
`PARTY2_TRUSTED_PROXIES` names the address from which it reaches `app` and it sends the client's
address in `X-Forwarded-For`.

Create the directory `nginx` beside `compose.yaml` with your certificate chain as
`fullchain.pem`, its key as `privkey.pem` (readable by root only) and this file as
`party2.conf`. Replace every `game.example`. Any issuer will do.

```nginx
upstream party2 {
    zone party2 64k;
    resolver 127.0.0.11 valid=10s; # Docker's DNS, because an upgrade can give app a new address
    server app:8080 resolve;
    # Since 1.29.7, nginx keeps connections to app open without proxy_http_version or a
    # Connection header. The server closes an idle one after 60s, so nginx must do it earlier.
    keepalive_timeout 30s;
}

server {
    listen 80;
    server_name game.example;
    return 301 https://game.example$request_uri;
}

server {
    listen 443 ssl;
    http2 on;
    server_name game.example;
    ssl_certificate /etc/nginx/conf.d/fullchain.pem;
    ssl_certificate_key /etc/nginx/conf.d/privkey.pem;
    # Browsers then refuse plain HTTP for a year, so enable it only once HTTPS works for good.
    # add_header Strict-Transport-Security "max-age=31536000" always;

    # The server takes the client's address from this header alone. It replaces what the client sent.
    proxy_set_header X-Forwarded-For $remote_addr;
    proxy_set_header Host $host;

    # nginx waits 60s for an answer (proxy_read_timeout), and the server gives up after 30s.
    # A shorter wait would report failure for commands that still take effect.
    # Do not add proxy_cache: answers belong to one player.
    location / {
        proxy_pass http://party2;
    }

    # Optional: compresses the client's files. Answers with player data stay uncompressed,
    # because their compressed size can reveal secrets.
    location /assets/ {
        proxy_pass http://party2;
        gzip on;
        gzip_vary on;
        gzip_types text/css text/javascript image/svg+xml;
    }
}
```

Test the file, then start nginx with the rest:

```sh
echo COMPOSE_PROFILES=https >> .env
docker compose run --rm --no-deps nginx nginx -t
docker compose up -d
```

Open `https://game.example` from another computer and look at `docker compose logs nginx`.
Its lines must begin with that computer's public address. If they begin with `10.213.0.1`,
Docker hides the clients, and all players share one rate limit. Requests from this host always
show that address.

After a change to the file or a renewed certificate, `docker compose exec nginx nginx -t` and
then `docker compose exec nginx nginx -s reload` apply it without ending connections. One
player uses a few connections, and nginx allows 1024 per CPU. If its log says
`worker_connections are not enough`, mount your own `/etc/nginx/nginx.conf` with a higher number.

If HTTPS fails, ask the server directly with `curl -i http://127.0.0.1:8080/health`. If that
answers, the fault is in nginx, its certificate or the firewall; `docker compose logs nginx`
names it, and `502` or `504` there means that nginx did not reach `app`. To go back to a
server without nginx, remove `COMPOSE_PROFILES=https` from `.env` and run
`docker compose --profile https rm --stop --force nginx`. The game and its data are not affected.

## Upgrade

Every image stays at the version that was downloaded, whatever its tag says: neither a
restart nor `docker compose up -d` fetches a newer one, except for the [image packs](#image-packs). Upgrade Party2 and the services
around it separately, so that you know which one caused a problem.

### Party2

```sh
docker compose pull app
docker compose up -d
```

The new server updates the database before it accepts players, which can take a while when a
table is large. It logs each step as `database.migrating`. The old server cannot run on an
updated database and refuses to start, so only a [backup](backup-and-restore.md) from before
the upgrade leads back. If a step fails, the server does not start, and the log names the step
in `database migration failed`: restore the backup, or keep the volume and report the error.

### nginx, MariaDB and Valkey

Do this regularly: it is how security fixes arrive. The minimum is:

```sh
docker compose pull mariadb valkey nginx # leave out nginx if you do not use it
docker compose up -d
```

The volumes keep the data, and the server keeps running and reconnects by itself. While a
store is replaced, for some seconds, commands fail: players reload and check the result before
they repeat one. A plain `docker compose pull` would also fetch Party2.

How much more care to take is your decision:

- **Backup.** Only a backup can undo an update that damaged the data. Save
  [`backup.sh`](backup-and-restore.md#back-up) once, then run `bash backup.sh` before an update.
- **Another series.** The tags `12.3` and `9-alpine` stay within one series. Changing the number
  can convert the data so that the old version no longer reads it, so make a backup first.
- **Official guides.** MariaDB [within a series](https://mariadb.com/docs/server/server-management/install-and-upgrade-mariadb/upgrading/platform-specific-upgrade-guides/upgrading-on-linux/upgrading-between-minor-versions-on-linux),
  [to another series](https://mariadb.com/kb/en/upgrading-between-major-mariadb-versions/) and
  [in Docker](https://mariadb.com/kb/en/mariadb-server-docker-official-image-environment-variables/) (`MARIADB_AUTO_UPGRADE`);
  [Valkey](https://valkey.io/topics/admin/), also without an interruption;
  [Docker Compose](https://docs.docker.com/reference/cli/docker/compose/up/).

## When to change a setting

The example needs no tuning in advance. When something runs short, `docker compose stats` shows
the memory and CPU of each service. Change one value, run `docker compose up -d` and compare.
Putting the old line back undoes it.

| What you see | Setting | Before you change it |
| :--- | :--- | :--- |
| Requests wait for a connection ([slow requests](#troubleshooting)) | `PARTY2_DB_MAX_OPEN_CONNS`, and `max_connections` if it is not well above | More connections do not speed up slow or blocked statements, and each one takes memory. |
| MariaDB keeps reading from disk (`Innodb_buffer_pool_reads` in `SHOW GLOBAL STATUS` grows fast) while memory is free | `innodb_buffer_pool_size` | MariaDB as a whole uses more than this. |
| The host runs out of memory | `GOMEMLIMIT` for `app`; a smaller buffer pool | Go then spends more CPU on freeing memory. `GOGC` and `GOMAXPROCS` rarely need a value. |
| Valkey could take the memory of the others | `maxmemory` | At the limit [all play stops](#troubleshooting), so leave ample room above the present use, also for rewriting its files. |
| The disk fills | [Storage growth](#storage-growth) | |

Do not trade saved play for speed: leave `innodb_flush_log_at_trx_commit`, `appendonly` and
`maxmemory-policy` as they are.

The official guides explain each value: MariaDB's
[buffer pool](https://mariadb.com/docs/server/server-usage/storage-engines/innodb/innodb-buffer-pool) and
[memory](https://mariadb.com/docs/server/ha-and-performance/mariadb-memory-allocation); Valkey's
[limit and eviction](https://valkey.io/topics/lru-cache/) and
[persistence](https://valkey.io/topics/persistence/); Go's
[memory limit](https://go.dev/doc/gc-guide).

## Monitoring

To learn of a failure before the players tell you, let a monitor of your choice request
`https://game.example/api/v1/registration` once a minute:

| Answer | Meaning |
| :--- | :--- |
| `200` | The server and both stores work, and Valkey accepts writes. |
| `429` | Not a failure: too many requests came from the address that the monitor shares. |
| `500` | A store fails. See [Troubleshooting](#troubleshooting). |
| `503` | Maintenance is on. |
| Another or none | nginx, the network or the server itself fails. |

`/health` stays at `200` while a store fails. Let neither address restart `app` by itself:
the server reconnects without that, and cannot start while a store fails.

## Troubleshooting

These commands only read and are safe on a running stack. Do not publish the log:
it can contain account names. Start with the errors of the server and the state of Valkey:

```sh
docker compose logs --no-log-prefix --since 10m app | grep '"level":"ERROR"'
docker compose exec valkey valkey-cli info persistence
docker compose exec valkey valkey-cli info memory
```

| `cause` in the log | Meaning | Action |
| :--- | :--- | :--- |
| Any, with `application.startup` | The server exited, and Compose keeps restarting it. | Fix the named setting or store. |
| `dial tcp`, `connection refused` | A store is unreachable. | Start the store. The server reconnects by itself. |
| `OOM`, `MISCONF` | Valkey refuses writes: everything players do and the scheduled work fail. Only the page itself, its images and `/health` still answer `200`. | Do not restart `app`: it cannot start until writes work. For `OOM`, raise `maxmemory` within the free memory. For `MISCONF`, `docker compose logs valkey` tells why saving failed, often a full disk. The next successful save ends it. |

Never delete Valkey keys or files in the volumes to free space. They hold sessions and
unfinished settlements. If the stores no longer match, [restore both](backup-and-restore.md#restore).
After an error during play, reload and check the result before repeating the action:
it may have been saved.

**Slow requests without errors.** Count what the database connections are doing:

```sh
docker compose exec mariadb sh -c 'mariadb -u"$MARIADB_USER" -p"$MARIADB_PASSWORD" -e "
  SELECT command, state, COUNT(*), MAX(time) FROM information_schema.processlist GROUP BY command, state"'
```

Normally almost all are `Sleep`. If as many as
[`PARTY2_DB_MAX_OPEN_CONNS`](../development/environment-variables.md) are not, requests
wait for a connection. If their `time` keeps growing, statements are blocked or
slow, and more connections do not help.

**Scheduled work and cleanup.** Count the scheduled work that is over a minute late, and
the finished runs that are past their 24 hours of retention:

```sh
docker compose exec valkey valkey-cli zcount party2:scheduled:pending -inf "$(($(date +%s) - 60))"
docker compose exec mariadb sh -c 'mariadb -u"$MARIADB_USER" -p"$MARIADB_PASSWORD" "$MARIADB_DATABASE" -e "
  SELECT COUNT(*), MIN(disposed_at) FROM runs
  WHERE state_json IS NULL AND disposed_at < UTC_TIMESTAMP() - INTERVAL 25 HOUR"'
```

Both are normally `0`; runs whose penalties have not ended stay longer. After downtime
they fall by themselves within minutes. If they do not, look for
`Failed to reconcile scheduled actions` in the log. Do not delete rows by hand:
`run_recipients` rows without a run are earnings that are still unpaid.

## Storage growth

Measure a running stack twice, at least a day apart, and compare the results.
The script reads only totals, never row contents, keys or values:

```sh
curl -fO https://raw.githubusercontent.com/witchcraze/party2re/main/scripts/storage_usage.sh
bash storage_usage.sh > before.tsv
bash storage_usage.sh > after.tsv
bash storage_usage.sh compare before.tsv after.tsv
```

- `days_until_full` uses only the free disk space, so it includes everything else on that disk.
- MariaDB files do not shrink when rows are deleted. `sql.reusable` is space that new rows fill before the files grow.
- Row counts are estimates that MariaDB updates in the background.

To estimate another retention period or number of players, take a table's bytes
per row (`data` + `index`, divided by `rows`):

- A table that is cleaned up by age (runs,
  news) stops growing, so its daily change does not show the inflow. Rows per day are `rows` divided by the retention days,
  and the space needed is rows per day × bytes per row × the new retention days.
- For a table that only grows, multiply its daily change by the number of days.
- Rows per day grow with the number of active players.

Keep more space free than this estimate. While the cleanup is stopped, each day adds
another day of rows. Valkey writes a new append-only file beside the old one, which
can reach 64 MiB or twice its last rewritten size first. A [restore](backup-and-restore.md#restore)
needs the full size of the volumes again, and each local backup its compressed size.

## Existing MariaDB and Valkey

To use servers you already run, create an empty database, whose user may create and change
tables, and pass both addresses. MariaDB must be 10.10 or later: older versions lack the collation
`utf8mb4_uca1400_ai_ci`, and the server stops at startup with `Unknown collation`.

```sh
docker run --rm -p 127.0.0.1:8080:8080 \
  -e PARTY2_DB_DSN="party2:change-me@tcp(db-host:3306)/party2?parseTime=true" \
  -e PARTY2_VALKEY_ADDR="valkey-host:6379" \
  ghcr.io/witchcraze/party2re:0.2
```
