# Development

## Set up

The steps are for Linux. You need [Go](https://go.dev/doc/install) in the version of [`go.mod`](../../go.mod), [Docker Engine](https://docs.docker.com/engine/install/) 25 or later with the Compose plugin, git, make and bash. The browser client also needs [Node.js](https://nodejs.org/) 22 or later.

```sh
git clone https://github.com/witchcraze/party2re.git
cd party2re
make setup-hooks   # runs the checks below before every push
make check         # formats, analyzes, runs every test and builds the image
```

`make check` takes several minutes, more the first time, and ends with `ALL VERIFICATION CHECKS PASSED!`. It starts its own MariaDB and Valkey on ports 3307 and 6380.

To play on your own server at <http://127.0.0.1:8080>:

```sh
npm --prefix web ci
npm --prefix web run build
make run           # PORT=8088 for another port; Ctrl+C stops it
```

`make down` stops the containers. The development data stays; `make db-reset` empties its MariaDB, and `docker compose down -v` deletes everything. [Settings](environment-variables.md) can be changed in [`compose.yaml`](../../compose.yaml).

## Test a change

| When | Run |
| --- | --- |
| While working | `go test -count=1 ./<package> -run '<test>'` |
| Before a push | `make fmt`, then `make check-changed`: every package the change can affect, with the databases. The hook runs it too |
| After editing `docs/api/` | `make openapi-sync` |
| After editing `web/` or the API | `npm --prefix web run build`, then `npm --prefix web test`. Install the browser once with `npx playwright install chromium` in `web/` |
| A change to something shared | `./scripts/stress_test.sh -run '<test>' ./<package>` for heavy load |
| A change for speed | `./scripts/benchmark.sh --record` before it, `make bench` after it |

Without connection variables, tests that need a database are skipped. To run one of them alone, use the test stack that `make check-changed` leaves running:

```sh
export PARTY2_DB_DSN='party2:party2@tcp(127.0.0.1:3307)/party2?parseTime=true&readTimeout=60s&innodb_lock_wait_timeout=50'
export PARTY2_TEST_DB_ADMIN_DSN='root:root@tcp(127.0.0.1:3307)/?parseTime=true&readTimeout=60s&innodb_lock_wait_timeout=50'
export PARTY2_VALKEY_ADDR=127.0.0.1:6380
```

CI runs everything on the PR, including the browser client against the real server. A smaller machine can use `GOFLAGS=-p=2 make check`. `make check` skips a tree it has already passed; `make check-clean` starts from empty databases.

## Write a test

- Check a case once, at the lowest level that can show the fault: a rule in its package, a transaction in the service with the real database, wording and status codes over HTTP, a journey across features in `cmd/party2`, and what the player sees in `web/tests`.
- A fault gets a test that fails before the fix.
- Tests run at the same time on one database. Give rows unique names with the factories in `internal/database/testing_factories.go`. For totals, limits or resets use `database.CreateTestDatabase`, which makes a database of its own.
- Control time and chance through the clock and the random source the code takes, and wait for a state, not for a period. Allow a database test 60 seconds, since many run at once.
- For battles, choose the cases by boundaries and by the order of events: death and revival, reflection and cover, defenses that work once. Compare more than the final HP, which can hide a wrong target or a used-up defense.
- A journey test uses only the choices the server offered before, and checks that a refused command changed nothing.
- A rule about the code itself becomes a check in `internal/architecture`, with a message that tells how to fix it.

## Dependencies

- Record the reason and license in the PR, and update [THIRD_PARTY_LICENSES.md](../../THIRD_PARTY_LICENSES.md); a test compares its versions.
- MIT, BSD-3-Clause and Apache-2.0 are accepted for what is shipped, and the unmodified MySQL driver under MPL-2.0. Anything else needs a maintainer's decision in an Issue. The build stops at a license text it does not know: `go run ./scripts/notices` for Go, `npm run build` for the browser.
- Dependabot opens the updates. Keep the Go and Node.js versions the same in manifests, Dockerfiles and CI.
- Never add code, images or fonts of unknown origin.
