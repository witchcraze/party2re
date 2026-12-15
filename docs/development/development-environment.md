# Development Environment

## Purpose

This document is a **Linux example** of a working development environment for
Party2 Re: required software, a clone-to-`make check` sequence, running the
server, and resetting local data. Other platforms and setups work when they meet
the [environment contract](#environment-contract); they are not documented step
by step.

See [`testing.md`](testing.md) for verification stages and
[`environment-variables.md`](environment-variables.md) for application settings.

## Required software

Install these with your distribution's standard packages or the linked official
guides. Versions are not listed here; the Go version is defined by
[`go.mod`](../../go.mod).

- [Go](https://go.dev/doc/install)
- [Docker Engine](https://docs.docker.com/engine/install/) with the
  [Compose plugin](https://docs.docker.com/compose/install/linux/) (`docker compose`)
- [git](https://git-scm.com/downloads/linux), GNU make and bash
- [Node.js](https://nodejs.org/) 22 or later with npm, only to build or test the
  browser client in [`web/`](../../web/package.json)

**When Go is used.** Changing code requires host Go: `make fmt`, `make test`,
`make check`, `make check-changed` and the pre-push hook run it (`make check`
formats code, regenerates the OpenAPI bundles and tests against the isolated
test stack). Running the application without changing code (`make up`,
`make db-migrate`, `make run`, `make test-docker`) works in containers without
host Go. Without host Go, `make check` currently stops at its first `gofmt`
call.

## Example: from clone to a passing `make check`

```sh
git clone https://github.com/witchcraze/party2re.git
cd party2re
make setup-hooks   # check formatting, vet, OpenAPI and affected tests before every push
make up            # start the development MariaDB and Valkey (compose.yaml)
make db-migrate    # apply the schema to the development database
make check         # format, analyze and run the full test suite
```

`make check` takes several minutes on its first run and ends with
`==> ALL VERIFICATION CHECKS PASSED!`. It uses its own disposable
[test stack](testing.md#4-container-roles), so it does not change the
development database.

## Running and stopping the server

Build the embedded browser client first so `/` does not return `404`, then start
the daemon in the `app` container (default port `8080`, overridable via `PORT`,
e.g. `make run PORT=8088`):

```sh
npm --prefix web ci
npm --prefix web run build
make run
```

Verify from another terminal that the daemon is listening and backing store pings
succeeded (`200 OK` with `{"status":"ok"}`):

```sh
curl -i http://127.0.0.1:8080/health
```

Stop the daemon with `Ctrl+C` (gracefully terminates HTTP connections and the
scheduled action worker), then stop containers with `make down`. `make down`
preserves the persistent development volumes (`mariadb-data`, `valkey-data`)
while also stopping the [test stack](testing.md#4-container-roles).

## Environment contract

Use this section to build your own setup, such as services installed directly on
the host. It names the files that define each value instead of repeating them.

### Runtime Dependency Contract

Both MariaDB and Valkey are mandatory runtime infrastructure dependencies for the
application daemon (`cmd/party2`). During startup, `runWithConfig` performs
timeout-bounded connectivity verification (`database.PingContext`,
`valkey.Ping`) and aborts bootstrap immediately if either backing service is
unreachable or misconfigured. In-memory adapters in domain packages are strictly
test-only fixtures and are never used as production runtime fallbacks.

- **Services**: MariaDB (or compatible MySQL) and Valkey (or compatible Redis) are mandatory at startup.
- **Development stack**: [`compose.yaml`](../../compose.yaml) defines services (`app`, `mariadb`, `valkey`), credentials and published ports. `make test-integration` in the [`Makefile`](../../Makefile) shows the matching host connection settings.
- **Test stack**: [`compose.test.yaml`](../../compose.test.yaml) defines the disposable stack used by `make check`; [`scripts/test_services.sh`](../../scripts/test_services.sh) defines its port overrides and fallback behavior.
- **Connection settings**: the application and tests read the variables in [`environment-variables.md`](environment-variables.md). DB-backed tests skip when connection variables are absent; tests requiring a dedicated database also need `PARTY2_TEST_DB_ADMIN_DSN` (see [Dedicated Database Setup](testing.md#52-dedicated-database-setup)).
- **Schema**: `migrations/*.sql` are applied in filename order and recorded in the `schema_migrations` table by [`scripts/migrate.sh`](../../scripts/migrate.sh).
- **Tooling**: Make targets that manage services or the schema call `docker compose`. A setup without Docker must apply the schema itself, then run `go test -count=1 ./...` or `go run ./cmd/party2` with the connection variables set.

## Database initialization and migration

MariaDB runs `./migrations` via `/docker-entrypoint-initdb.d` only when
`compose.yaml` initializes a brand-new `mariadb-data` volume; for existing
volumes or newly added migrations, run `make db-migrate`.

The [character name uniqueness migration](../../migrations/110_character_name_uniqueness.sql)
stops before schema changes if existing names conflict under exact comparison,
reporting duplicate names and character IDs without deleting, merging, or
renaming characters; resolve conflicts explicitly and rerun `make db-migrate`.

Stop tests and application processes using the affected environment before
resetting or stopping it (see [database ownership and isolation](testing.md#51-database-ownership-and-isolation)):

- **`make db-reset`**: drops and recreates the local Compose `party2` database from all migration files; does **not** reset Valkey.
- **`make check-clean` / `make down`**: discards accumulated test SQL rows and Valkey keys on the [test stack](testing.md#4-container-roles) (`make check` alone applies pending migrations without resetting stores).
- **`docker compose down -v`**: removes all Compose-managed named volumes, wiping both MariaDB and Valkey data. Use only when you explicitly want to discard the entire local environment:

```sh
docker compose down -v
docker compose up -d --wait mariadb valkey
```
