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
| Major, `2.0.0` | Whatever needs the operator to act: a removed setting or API, a changed pack format, a rewritten [baseline](../../AGENTS.md#data). |

The largest change since the last release decides. A fix that needs a migration makes a minor version.

Before `1.0.0` a minor version such as `0.2.0` may bring anything, also what needs the operator to
act. A patch such as `0.1.1` keeps the promise above. The baseline stays as it is until `1.0.0`, so
every `0.x` database can be upgraded.

Only the newest version is fixed, always from `main`, so there are no release branches. Within a
major version any older version can upgrade directly, because the server applies every missing
migration. A new major version accepts the last state of the one before.

## Making a release

Work through this list from the top. The owner approves the number and the notes before step 5,
because a tag and its image never change.

1. **Choose the commit and the number.** CI and Publish have passed on that commit of `main`. This
   shows what operators will notice:

   ```sh
   git log --oneline v1.2.2..origin/main
   git diff --stat v1.2.2..origin/main -- migrations docs/development/environment-variables.md docs/api/base.json
   ```

2. **Look at the open `bug` Issues.** Each is fixed first, or named in the notes, or does not concern
   players and operators.
3. **Try the image** `sha-<7 digits>` of that commit:
   - in an empty directory with the [example](../operations/deployment.md#docker-compose-example): it
     starts with its image packs, and a new account can play;
   - on a copy of a database of the last release, [restored](../operations/backup-and-restore.md#restore)
     under another project name: it starts, and an old account can log in and play.
4. **Write the notes.** Fill in a copy of [the form](../../.github/release-notes.md): keep every heading,
   write 「なし」 where nothing applies, and put the version into the links. GitHub adds the list of
   merged pull requests below it, sorted by their labels:

   ```sh
   gh release create v1.2.3 --draft --target <commit> --title v1.2.3 --notes-file notes.md --generate-notes
   ```

5. **Publish**, after the approval. If the version starts a new `0.x` or a new major version, first
   merge a PR that sets the tag in both commands of the deployment guide to it, such as `0.2` or `2`,
   and release that commit: the image exists only some minutes later.

   ```sh
   git tag v1.2.3 <commit> && git push origin v1.2.3
   gh release edit v1.2.3 --draft=false
   ```

6. **Check what was published.** When the Publish workflow has finished, the image exists for both
   platforms, and the example starts with it:

   ```sh
   docker buildx imagetools inspect ghcr.io/witchcraze/party2re:1.2.3
   ```

7. **Close** the Issue of the release.

A trial version is tagged `v1.2.3-rc.1` and released with `--prerelease`. It publishes only the
image `1.2.3-rc.1`: `1`, `1.2` and `latest` stay at the last release.

A bad release is followed by a new one.
