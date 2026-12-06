# Third-Party Software Licenses

See the [dependency policy](docs/development/dependency-policy.md) for review and recording requirements.

## Direct dependencies

| Package | Version | Purpose | License | Source |
| --- | --- | --- | --- | --- |
| `github.com/go-sql-driver/mysql` | v1.11.0 | MariaDB access through `database/sql` | MPL-2.0 | https://github.com/go-sql-driver/mysql |
| `github.com/valkey-io/valkey-go` | v1.0.80 | Valkey connection and operations | Apache-2.0 | https://github.com/valkey-io/valkey-go |
| `github.com/google/uuid` | v1.6.0 | Generate UUIDs for ScheduledActions | BSD-3-Clause | https://github.com/google/uuid |
| `golang.org/x/crypto` | v0.60.0 | Password hashing with bcrypt | BSD-3-Clause | https://pkg.go.dev/golang.org/x/crypto |
| `golang.org/x/text` | v0.44.0 | Unicode normalization for validation | BSD-3-Clause | https://pkg.go.dev/golang.org/x/text |

## Development tools

| Package | Version | Purpose | License | Source |
| --- | --- | --- | --- | --- |
| `golang.org/x/tools/cmd/deadcode` | v0.53.0 | Check production function reachability | BSD-3-Clause | https://pkg.go.dev/golang.org/x/tools/cmd/deadcode |
| `honnef.co/go/tools/cmd/staticcheck` | v0.8.2 | Check unused unexported production definitions (U1000) | MIT | https://pkg.go.dev/honnef.co/go/tools/cmd/staticcheck |

`deadcode` depends on `golang.org/x/mod`, `golang.org/x/sync`, and `golang.org/x/telemetry` (BSD-3-Clause). `staticcheck` depends on `github.com/BurntSushi/toml` (MIT), `github.com/google/go-cmp` (BSD-3-Clause), and `golang.org/x/*` (BSD-3-Clause). Both tools run in tests only and are not shipped with the application.

## Indirect dependencies

| Package | Version | Purpose | License | Source |
| --- | --- | --- | --- | --- |
| `filippo.io/edwards25519` | v1.2.0 | Indirect dependency of the MySQL driver | BSD-3-Clause | https://github.com/FiloSottile/edwards25519 |
| `github.com/klauspost/compress` | v1.20.5 | Optional Zstandard support in the MySQL driver | BSD-3-Clause, Apache-2.0 and MIT for bundled components | https://github.com/klauspost/compress/blob/v1.20.5/LICENSE |
| `golang.org/x/sys` | v0.50.0 | Shared indirect dependency of valkey-go and x/crypto | BSD-3-Clause | https://golang.org/x/sys |

## Distribution notices

The MySQL driver is distributed under MPL-2.0. Preserve its license and
copyright notices when distributing the application. The driver is used
without source modifications.
