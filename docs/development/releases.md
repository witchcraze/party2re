# Releases

A release is a commit of `main` with a tag `v1.2.3`. The
[publish workflow](../../.github/workflows/publish.yml) then builds its image, and
[deployment](../operations/deployment.md#container-image) tells operators which tag brings what.

## Version numbers

The number tells an operator what an upgrade asks of them:

| Part | Allowed changes |
| :--- | :--- |
| Patch, `1.0.1` | Fixes. No migration and no changed setting. |
| Minor, `1.1.0` | New features, migrations and new settings. Present settings, image packs and API clients keep working. |
| Major, `2.0.0` | Whatever needs the operator to act: a removed setting or API, a changed pack format, a rewritten [baseline](../../.agents/rules/05-database-and-caching.md#2-migrations). |

The largest change since the last release decides. A fix that needs a migration makes a minor version.

Only the newest version is fixed, always from `main`, so there are no release branches. Within a
major version any older version can upgrade directly, because the server applies every missing
migration. A new major version accepts the last state of the one before.

## Making a release

1. Choose a commit of `main` whose CI has passed, and read what changed since the last tag.
2. Try the image of that commit (`sha-<7 digits>`) on a copy of a database of the last release:
   it starts, and an old account can log in and play.
3. Tag and publish the notes. `--generate-notes` lists the merged pull requests; write above them
   what an operator must know: migrations that take long, new or changed settings, known problems.

   ```sh
   git tag v1.2.3 <commit> && git push origin v1.2.3
   gh release create v1.2.3 --verify-tag --generate-notes --notes "<what operators must know>"
   ```

4. When the workflow has finished, start the published image as the deployment guide describes.

A trial version is tagged `v1.2.3-rc.1` and released with `--prerelease`. It publishes only the
image `1.2.3-rc.1`: `1`, `1.2` and `latest` stay at the last release.

A tag and its image never change. A bad release is followed by a new one.
