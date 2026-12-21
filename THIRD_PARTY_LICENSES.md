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
| `golang.org/x/vuln/cmd/govulncheck` | v1.11.0 | Check reachable Go vulnerabilities in CI | BSD-3-Clause | https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck |
| `honnef.co/go/tools/cmd/staticcheck` | v0.8.2 | Check unused unexported production definitions (U1000) | MIT | https://pkg.go.dev/honnef.co/go/tools/cmd/staticcheck |

`deadcode` and `govulncheck` share `golang.org/x/*` dependencies (BSD-3-Clause). `staticcheck` depends on `github.com/BurntSushi/toml` (MIT) and `golang.org/x/*` (BSD-3-Clause). These tools run in tests or CI only and are not shipped with the application.

## Indirect dependencies

| Package | Version | Purpose | License | Source |
| --- | --- | --- | --- | --- |
| `filippo.io/edwards25519` | v1.2.0 | Indirect dependency of the MySQL driver | BSD-3-Clause | https://github.com/FiloSottile/edwards25519 |
| `github.com/klauspost/compress` | v1.20.5 | Optional Zstandard support in the MySQL driver | BSD-3-Clause, Apache-2.0 and MIT for bundled components | https://github.com/klauspost/compress/blob/v1.20.5/LICENSE |
| `golang.org/x/sys` | v0.51.0 | Shared indirect dependency of valkey-go and x/crypto | BSD-3-Clause | https://golang.org/x/sys |

## Browser client dependencies

| Package | Version | Purpose | License | Source |
| --- | --- | --- | --- | --- |
| `openapi-fetch` | 0.17.0 | Typed same-origin calls from the generated types | MIT | https://github.com/openapi-ts/openapi-typescript |
| `openapi-typescript` | 7.13.0 | Generate types from the published OpenAPI document | MIT | https://github.com/openapi-ts/openapi-typescript |
| `typescript` | 5.9.3 | Type-check the client; 5.x because `openapi-typescript` uses its compiler API | Apache-2.0 | https://github.com/microsoft/TypeScript |
| `esbuild` | 0.28.2 | Bundle the client | MIT | https://github.com/evanw/esbuild |
| `@playwright/test` | 1.66.1 | Browser tests | Apache-2.0 | https://github.com/microsoft/playwright |

## Distribution notices

The production image ships `/THIRD_PARTY_NOTICES.txt` with the Go license and notices for all root Go requirements, including optional compression code. It identifies the unmodified MPL-2.0 MySQL driver source by version. `valkey-go` ships an Apache NOTICE, reproduced there. `klauspost/compress` has nested licenses but no NOTICE.

The embedded JavaScript carries the shared MIT notice for `openapi-fetch` and its type-only dependency `openapi-typescript-helpers`. Only the former contributes runtime code.
