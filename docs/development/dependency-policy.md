# Dependency and License Policy

New dependencies must satisfy the [dependency and license gate](../../.agents/rules/01-development-workflow.md#6-dependency-and-license-gate) and record their rationale and license in the Issue or PR.

## License record

Update [the license record](../../THIRD_PARTY_LICENSES.md) with dependency changes. The [sync test](../../internal/architecture/dependency_sync_lint_test.go) checks versions for all root Go requirements and direct analysis tools and browser packages. Include copyright and distribution notices and any transitive licenses affecting distribution. [Creative assets](../assets/required-images.md) need separate provenance and licensing.

## Distribution review

For MIT distribution, allow MIT, BSD-3-Clause, Apache-2.0 and the unmodified MPL-2.0 MySQL driver. CI checks reviewed file contents in the [Go notice generator](../../scripts/notices/main.go) and [browser build](../../web/scripts/notices.mjs). Development-only tools are outside this check.

Run `go mod download && go run ./scripts/notices` and, in `web/`, `npm ci && npm run build`. If a check fails, inspect the upstream terms, attribution and source obligations before approving any new digest. For an exception, obtain maintainer approval in an Issue and update this policy, the checks and shipped notices together. Reject unknown terms.

## Scheduled updates

[`.github/dependabot.yml`](../../.github/dependabot.yml) schedules dependency and toolchain update PRs; updates use normal CI and manual review without automatic merges. When reviewing an update PR, keep Go and Node.js toolchain versions aligned across manifests, Dockerfiles, and CI, and refresh [`THIRD_PARTY_LICENSES.md`](../../THIRD_PARTY_LICENSES.md) for updated dependencies (enforced by [`dependency_sync_lint_test.go`](../../internal/architecture/dependency_sync_lint_test.go)).

## Project license

Candidate project licenses are MIT, Apache-2.0, and AGPLv3, with the final choice decided once implementation dependencies settle (see [`README.md`](../../README.md#ライセンス)).

## No unknown provenance

Do not add code, images, fonts, or other assets when their provenance or license cannot be established.

## Dependency minimization

Dependencies are not forbidden, but each dependency should justify its maintenance and licensing cost. Do not add a dependency simply because it provides a small convenience that can reasonably be implemented without it.
