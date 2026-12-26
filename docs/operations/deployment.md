# Deployment

This document is for operators who run the published container image on a single
host. Contributors use the [development environment](../development/development-environment.md) instead.

## Container image

`ghcr.io/witchcraze/party2re` is published for `linux/amd64` and `linux/arm64`:

| Tag | Content |
| :--- | :--- |
| `main` | Latest build of the `main` branch |
| `sha-<7-digit commit>` | One specific `main` or release commit |
| `1.2.3`, `1.2`, `latest` | Release tagged `v1.2.3` in Git |

The image contains only the server binary: no shell, and no database migrations.
One container serves HTTP and runs the scheduled work. Run a single instance;
several instances have not been audited ([#1574](https://github.com/witchcraze/party2re/issues/1574)).

## Docker Compose example

Save this as `compose.yaml` in an empty directory. Replace every `change-me`
before the first start: MariaDB reads its passwords only when it initializes a
new volume. The password in `PARTY2_DB_DSN` must equal `MARIADB_PASSWORD`.
[Environment variables](../development/environment-variables.md) lists the optional settings.

```yaml
services:
  app:
    image: ghcr.io/witchcraze/party2re:main
    environment:
      PARTY2_DB_DSN: party2:change-me@tcp(mariadb:3306)/party2?parseTime=true
      PARTY2_VALKEY_ADDR: valkey:6379
    depends_on:
      mariadb:
        condition: service_healthy
      valkey:
        condition: service_healthy
    ports:
      - "8080:8080"
    restart: unless-stopped

  mariadb:
    image: mariadb:12.3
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
      - ./party2re/migrations:/docker-entrypoint-initdb.d:ro
    restart: unless-stopped

  valkey:
    image: valkey/valkey:9-alpine
    command: ["valkey-server", "--save", "60", "1", "--appendonly", "yes"]
    volumes:
      - valkey-data:/data
    healthcheck:
      test: ["CMD", "valkey-cli", "ping"]
      interval: 2s
      timeout: 5s
      retries: 30
    restart: unless-stopped

volumes:
  mariadb-data:
  valkey-data:
```

Both volumes hold game state. Valkey is not a disposable cache: it also keeps
sessions and [scheduled work](../architecture/valkey-keyspace.md#scheduled-work-lifecycle).
`docker compose down -v` deletes both.

## First start

MariaDB creates the schema from `migrations/` when its volume is new. Check out
the repository at the commit the image was built from, which the image records
in a label:

```sh
docker compose pull
git clone https://github.com/witchcraze/party2re.git
git -C party2re checkout --detach "$(docker image inspect --format \
  '{{ index .Config.Labels "org.opencontainers.image.revision" }}' ghcr.io/witchcraze/party2re:main)"
docker compose up -d
curl -i http://127.0.0.1:8080/health
```

`200` means that the server is running. It connects to both stores before it
listens, but `/health` does not check them again. Logs are JSON lines:
`docker compose logs -f app`.

## Upgrade

A new image can need migrations that an existing volume does not have.
Migrations can drop tables and cannot be reversed, so returning to an older
image needs a [backup](backup-and-restore.md) taken before the upgrade.

Run this in the directory of `compose.yaml`. Use the tag from `compose.yaml` if
it is not `main`:

```sh
docker compose pull app
docker compose stop app
git -C party2re fetch --tags origin
git -C party2re checkout --detach "$(docker image inspect --format \
  '{{ index .Config.Labels "org.opencontainers.image.revision" }}' ghcr.io/witchcraze/party2re:main)"
COMPOSE_FILE="$PWD/compose.yaml" party2re/scripts/migrate.sh
docker compose up -d
```

Do not start the new image if `migrate.sh` reports an error.

## Storage growth

Measure a running stack twice, at least a day apart, and compare the results.
The script reads only totals, never row contents, keys or values:

```sh
COMPOSE_FILE="$PWD/compose.yaml" party2re/scripts/storage_usage.sh > before.tsv
COMPOSE_FILE="$PWD/compose.yaml" party2re/scripts/storage_usage.sh > after.tsv
party2re/scripts/storage_usage.sh compare before.tsv after.tsv
```

- `days_until_full` uses only the free disk space, so it includes everything else on that disk.
- MariaDB files do not shrink when rows are deleted. `sql.reusable` is space that new rows fill before the files grow.
- Row counts are estimates that MariaDB updates in the background.

To estimate another retention period or number of players, take a table's bytes
per row (`data` + `index`, divided by `rows`):

- A table that is cleaned up by age ([runs](../architecture/transient-run-state.md#individual-settlement-and-recovery),
  [news](../design/notifications.md)) stops growing, so its daily change does not show the inflow. Rows per day are `rows` divided by the retention days,
  and the space needed is rows per day × bytes per row × the new retention days.
- For a table that only grows, multiply its daily change by the number of days.
- Rows per day grow with the number of active players.

Keep more space free than this estimate. While the cleanup is stopped, each day adds
another day of rows. Valkey writes a new append-only file beside the old one, which
can reach 64 MiB or twice its last rewritten size first. A [restore](backup-and-restore.md#restore)
needs the full size of the volumes again, and each local backup its compressed size.

## Existing MariaDB and Valkey

To use servers you already run, apply `migrations/*.sql` in filename order to
the database and pass both addresses:

```sh
docker run --rm -p 8080:8080 \
  -e PARTY2_DB_DSN="party2:change-me@tcp(db-host:3306)/party2?parseTime=true" \
  -e PARTY2_VALKEY_ADDR="valkey-host:6379" \
  ghcr.io/witchcraze/party2re:main
```
