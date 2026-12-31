# Backup and restore

For the [Docker Compose example](deployment.md#docker-compose-example).
MariaDB and Valkey hold one game state together, and the server does not detect
that they belong to different times. So a backup is always both volumes, copied
while everything is stopped, and both are restored together.

## Back up

Save this as `backup.sh` beside `compose.yaml` and run it with `bash backup.sh`.
Players cannot play while it runs. If a step fails, the script starts the services
again and leaves no `SHA256SUMS`: delete that directory.

```bash
set -euo pipefail
cd "$(dirname "$0")"
umask 077
b="backup-$(date -u +%Y%m%dT%H%M%SZ)"
mkdir "$b"
cp compose.yaml "$b/"
docker inspect --format '{{ index .Config.Labels "org.opencontainers.image.revision" }}' \
  "$(docker compose ps -q app)" > "$b/revision"
docker compose ps -q | xargs docker inspect --format '{{ .Image }}' |
  xargs docker image inspect --format '{{ index .RepoDigests 0 }}' > "$b/images"

trap 'docker compose up -d' EXIT
docker compose stop -t 60 app # ends requests and scheduled work before the stores stop
docker compose stop -t 300 mariadb valkey
docker compose run --rm -T --no-deps --entrypoint tar mariadb -C /var/lib/mysql -czf - . > "$b/mariadb.tar.gz"
docker compose run --rm -T --no-deps --entrypoint tar valkey -C /data -czf - . > "$b/valkey.tar.gz"
(cd "$b" && sha256sum compose.yaml revision images mariadb.tar.gz valkey.tar.gz > SHA256SUMS.tmp && mv SHA256SUMS.tmp SHA256SUMS)
```

It does not contain `.env` or the directory `nginx` with its key; keep copies of them too.

A backup contains password hashes, session tokens, player text and the passwords in
`compose.yaml`. Encrypt it before it leaves the host, for example with a public key
whose private key is not on this host, and copy it to another machine:

```sh
tar -cf - backup-<time> | gpg --encrypt --recipient <key> > backup-<time>.tar.gpg
```

How often to back up depends on how much play you accept to lose. For example, a
daily backup loses at most a day; seven daily and four weekly copies also cover a
fault that is noticed late. Add one before each upgrade. Deleted accounts remain in
older backups until those expire, so do not keep backups longer than you need. Test a
restore from time to time: it is the only proof that the backup and the key work.

## Restore

Restore into new volumes under another project name. The original volumes stay
unchanged, so you can return to them. The disk needs space for both. Keep `-p`
where it is written: without it, Compose uses the original volumes.

1. Decrypt the backup and check it. Do not use a backup that fails here:

   ```sh
   (cd backup-<time> && sha256sum -c SHA256SUMS)
   ```

2. Use the backup's `compose.yaml`: MariaDB keeps the passwords of its volume. Set each
   `image` to its line in `images`, and check out the migrations of that server:

   ```sh
   git -C party2re checkout --detach "$(cat backup-<time>/revision)"
   ```

3. Stop the old server. Then save its project name, which you need to return to it, and the account
   changes since the backup, which [you must repeat later](#what-a-restore-cannot-recover). `down`
   frees the fixed address range for the new project. It keeps the volumes, so never add `-v`:

   ```sh
   docker compose stop
   docker compose config | sed -n 's/^name: //p' > original-project
   docker compose logs --no-log-prefix app | grep -E '"player\.(ban|delete|change_password)"' > account-changes.log
   docker compose down
   ```

4. Choose a project name that has no volumes yet, and fill its volumes:

   ```sh
   docker volume ls -q --filter name=party2-restored # must print nothing
   docker compose -p party2-restored run --rm -T --no-deps --entrypoint tar mariadb -C /var/lib/mysql -xzpf - < backup-<time>/mariadb.tar.gz
   docker compose -p party2-restored run --rm -T --no-deps --entrypoint tar valkey -C /data -xzpf - < backup-<time>/valkey.tar.gz
   ```

5. Start only the stores and compare the schema with the migrations. `diff` must print nothing:

   ```bash
   docker compose -p party2-restored up -d --wait mariadb valkey
   diff <(docker compose -p party2-restored exec -T mariadb sh -c 'exec mariadb -u"$MARIADB_USER" -p"$MARIADB_PASSWORD" -N "$MARIADB_DATABASE" -e "SELECT version FROM schema_migrations"' | sort) \
     <(basename -s .sql party2re/migrations/*.sql | sort)
   docker compose -p party2-restored exec -T valkey valkey-cli dbsize
   ```

   `dbsize` must not be `0`.

6. End every restored login. Otherwise a session or API token that was revoked after
   the backup works again. Players log in and issue tokens again:

   ```sh
   docker compose -p party2-restored exec -T valkey sh -c 'for p in "party2:session:*" "party2:player:sessions:*"; do valkey-cli --scan --pattern "$p" | xargs -r valkey-cli del; done'
   docker compose -p party2-restored exec -T mariadb sh -c 'exec mariadb -u"$MARIADB_USER" -p"$MARIADB_PASSWORD" "$MARIADB_DATABASE" -e "DELETE FROM player_api_tokens"'
   ```

7. Make the new name the default for later commands, check it, and start the server:

   ```sh
   echo COMPOSE_PROJECT_NAME=party2-restored >> .env
   docker compose config | grep -x 'name: party2-restored' && docker compose up -d
   ```

   If it prints nothing, a shell variable overrides `.env`: run `unset COMPOSE_PROJECT_NAME`,
   remove it where your shell sets it, and repeat the last line.

To return to the original volumes, restore the previous `compose.yaml` and checkout, remove
the added line from `.env`, set `COMPOSE_PROJECT_NAME` again if you removed it from your shell,
and switch the servers. Play since the restore is then lost:

```sh
docker compose -p party2-restored stop
docker compose -p party2-restored down
docker compose -p "$(cat original-project)" up -d
```

## When not to start the server

- **One store is missing, damaged or from another time.** Restore both from one backup, even
  if the other store is newer. With a mismatched Valkey the server still starts and reports `200`, but
  ended sessions can work again, sleep ends early, once-only dungeons open again and
  waiting rooms and Casino games are lost or return.
- **`sha256sum`, `diff` or a store's start fails.** Use an older backup.

## What a restore cannot recover

- Everything players did after the backup is gone, including password changes, bans and account
  deletions. The successful (`INFO`) lines of `account-changes.log` name the player IDs. Repeat the bans, and tell the
  owners of changed passwords. An operator can ban a deleted account that came back, but only its player can delete it again.
- Time does not stop for a backup. Sleep, waiting rooms and other limited states that
  ended since then are over, and overdue draws, contests and ranking updates run
  once after the start.
