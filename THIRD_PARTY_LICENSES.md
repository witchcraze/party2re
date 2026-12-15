# Third-Party Software Licenses

See the [dependency policy](docs/development/dependency-policy.md) for review and recording requirements.

## Direct dependencies

| Package | Version | Purpose | License | Source |
| --- | --- | --- | --- | --- |
| `github.com/go-sql-driver/mysql` | v1.11.0 | MariaDB access through `database/sql` | MPL-2.0 | https://github.com/go-sql-driver/mysql |
| `github.com/valkey-io/valkey-go` | v1.0.80 | Valkey connection and operations | Apache-2.0 | https://github.com/valkey-io/valkey-go |
| `github.com/google/uuid` | v1.6.0 | Generate UUIDs for ScheduledActions | BSD-3-Clause | https://github.com/google/uuid |
| `golang.org/x/crypto` | v0.61.0 | Password hashing with bcrypt | BSD-3-Clause | https://pkg.go.dev/golang.org/x/crypto |
| `golang.org/x/text` | v0.45.0 | Unicode normalization for validation | BSD-3-Clause | https://pkg.go.dev/golang.org/x/text |

## Development tools

| Package | Version | Purpose | License | Source |
| --- | --- | --- | --- | --- |
| `golang.org/x/tools/cmd/deadcode` | v0.54.0 | Check production function reachability | BSD-3-Clause | https://pkg.go.dev/golang.org/x/tools/cmd/deadcode |
| `honnef.co/go/tools/cmd/staticcheck` | v0.8.2 | Check unused unexported production definitions (U1000) | MIT | https://pkg.go.dev/honnef.co/go/tools/cmd/staticcheck |

`deadcode` depends on `golang.org/x/mod`, `golang.org/x/sync`, and `golang.org/x/telemetry` (BSD-3-Clause). `staticcheck` depends on `github.com/BurntSushi/toml` (MIT), `github.com/google/go-cmp` (BSD-3-Clause), and `golang.org/x/*` (BSD-3-Clause). Both tools run in tests only and are not shipped with the application.

## Indirect dependencies

| Package | Version | Purpose | License | Source |
| --- | --- | --- | --- | --- |
| `filippo.io/edwards25519` | v1.2.0 | Indirect dependency of the MySQL driver | BSD-3-Clause | https://github.com/FiloSottile/edwards25519 |
| `github.com/klauspost/compress` | v1.20.5 | Optional Zstandard support in the MySQL driver | BSD-3-Clause, Apache-2.0 and MIT for bundled components | https://github.com/klauspost/compress/blob/v1.20.5/LICENSE |
| `golang.org/x/sys` | v0.51.0 | Shared indirect dependency of valkey-go and x/crypto | BSD-3-Clause | https://golang.org/x/sys |

## Browser client dependencies

Exact versions are pinned in [`web/package.json`](web/package.json) and its lockfile. Only `openapi-fetch` and its `openapi-typescript-helpers` dependency (MIT) ship in the page bundle; the others build and test it.

| Package | Version | Purpose | License | Source |
| --- | --- | --- | --- | --- |
| `openapi-fetch` | 0.17.0 | Typed same-origin calls from the generated types | MIT | https://github.com/openapi-ts/openapi-typescript |
| `openapi-typescript` | 7.13.0 | Generate types from the published OpenAPI document | MIT | https://github.com/openapi-ts/openapi-typescript |
| `typescript` | 5.9.3 | Type-check the client; 5.x because `openapi-typescript` uses its compiler API | Apache-2.0 | https://github.com/microsoft/TypeScript |
| `esbuild` | 0.28.2 | Bundle the client | MIT | https://github.com/evanw/esbuild |
| `@playwright/test` | 1.66.0 | Browser tests | Apache-2.0 | https://github.com/microsoft/playwright |

Their transitive build and test dependencies are MIT, ISC, Apache-2.0, Python-2.0 (`argparse`) and MIT OR CC0-1.0 (`type-fest`). Browsers for the tests are downloaded at test time and not distributed.

## Distribution notices

The MySQL driver is distributed under MPL-2.0. Preserve its license and
copyright notices when distributing the application. The driver is used
without source modifications.
