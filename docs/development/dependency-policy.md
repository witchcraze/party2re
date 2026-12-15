# Dependency and License Policy

New dependencies must satisfy the [dependency and license gate](../../.agents/rules/01-development-workflow.md#6-dependency-and-license-gate) and record their rationale and license in the Issue or PR.

## License record

[`THIRD_PARTY_LICENSES.md`](../../THIRD_PARTY_LICENSES.md) is the authoritative human-readable record for software dependencies. It records every direct and indirect dependency in [`go.mod`](../../go.mod), every direct standalone analysis tool in [`tools/go.mod`](../../tools/go.mod) and every direct browser client dependency in [`web/package.json`](../../web/package.json), and must be updated in the same Issue or PR that adds or updates any of them (enforced by [`dependency_sync_lint_test.go`](../../internal/architecture/dependency_sync_lint_test.go)). Keep `README.md` linked to it rather than duplicating the inventory.

For each direct dependency, record:

- package name and exact version;
- purpose;
- repository or source URL;
- license;
- relevant copyright and distribution notices;
- relevant transitive dependency licenses when they affect distribution.

[`go.mod`](../../go.mod), [`go.sum`](../../go.sum), [`tools/go.mod`](../../tools/go.mod), `web/package.json` and `web/package-lock.json` are the authoritative machine-readable dependency and toolchain manifests. Software dependency records do not replace provenance and license records for creative assets.

## Scheduled updates

[`.github/dependabot.yml`](../../.github/dependabot.yml) schedules update PRs for Go modules, standalone analysis tools, browser client packages, GitHub Actions, and Docker base images. Update PRs use normal CI and manual review without automatic merges.

When reviewing an update PR, keep the Go version aligned across `go.mod`, `tools/go.mod`, `Dockerfile`, and `Dockerfile.dev`, and review and refresh `THIRD_PARTY_LICENSES.md` when Go module, tool or browser client package versions change (enforced by [`dependency_sync_lint_test.go`](../../internal/architecture/dependency_sync_lint_test.go)).

## Project license

Candidate project licenses are MIT, Apache-2.0, and AGPLv3, with the final choice decided once implementation dependencies settle (see [`README.md`](../../README.md#ライセンス)).

## Assets

Images are recreated rather than copied from the original Party2 implementation, with Creative Commons licenses as candidates determined per asset/source.

## No unknown provenance

Do not add code, images, fonts, or other assets when their provenance or license cannot be established.

## Dependency minimization

Dependencies are not forbidden, but each dependency should justify its maintenance and licensing cost. Do not add a dependency simply because it provides a small convenience that can reasonably be implemented without it.

## Related documents

- [Workflow rules](../../.agents/rules/01-development-workflow.md#6-dependency-and-license-gate) — mandatory dependency and license gate.
- [`THIRD_PARTY_LICENSES.md`](../../THIRD_PARTY_LICENSES.md) — current dependency and license inventory.
- [`README.md`](../../README.md#ライセンス) — project-level license candidates.
