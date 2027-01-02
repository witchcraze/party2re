# Environment Variables

These are the settings of the server. The development stack sets them in [`compose.yaml`](../../compose.yaml).

## Required variables

| Variable | Requirement | Description | Example |
| :--- | :--- | :--- | :--- |
| `PARTY2_DB_DSN` | **Required** | MariaDB connection DSN. Startup fails when unset or invalid. Unless the DSN sets them, `timeout` is `5s`, `readTimeout` and `writeTimeout` are `10s`, and `innodb_lock_wait_timeout` is `8` seconds. The lock wait must be shorter than `readTimeout`, or startup fails: the server could still apply a change after the player sees an error. Times are kept in UTC whatever the database server's time zone is, so startup also fails when the DSN sets `time_zone` or a `loc` other than UTC. | `party2:pass@tcp(db:3306)/party2?parseTime=true` |
| `PARTY2_VALKEY_ADDR` | **Required** | Valkey address. When unset, the alias `VALKEY_ADDR` is used; without either, the daemon connects to `localhost:6379`. | `valkey:6379` |

## Optional variables

Set a value under the `environment` key of the `app` service.

Unless a row states otherwise, a limit, wait or period is a positive integer and a period is at most `2147483647` seconds. An unset or empty value uses the default; any other value uses the default and logs a warning. A changed wait or sleep does not move a deadline that is already stored.

| Variable | Description | Example |
| :--- | :--- | :--- |
| `PARTY2_DB_MAX_OPEN_CONNS` | Maximum open database connections (default `25`). Invalid values are ignored. | `50` |
| `PARTY2_DB_MAX_IDLE_CONNS` | Maximum idle database connections (default `25`). Invalid values are ignored. | `25` |
| `PARTY2_DB_CONN_MAX_LIFETIME` | Maximum database connection lifetime (default `5m`). Invalid values are ignored. | `10m` |
| `PARTY2_DB_CONN_MAX_IDLE_TIME` | Maximum database connection idle time (default `1m`). Invalid values are ignored. | `2m` |
| `PARTY2_VALKEY_PASSWORD` | Valkey AUTH password (default none). | `<valkey-password>` |
| `PARTY2_VALKEY_DB` | Valkey database number (default `0`). Invalid values are ignored. | `0` |
| `PARTY2_VALKEY_DIAL_TIMEOUT` | Valkey connection timeout (default `5s`). Invalid values are ignored. | `10s` |
| `PARTY2_ADDR` | Listen address, which takes precedence over the port. Falls back to the alias `ADDR`. | `:8080` |
| `PARTY2_PORT` | Listen port (default `8080`). Falls back to the alias `PORT`. | `8080` |
| `PARTY2_ADMIN_API_KEY` | Administrative API key. Falls back to the alias `ADMIN_API_KEY`. Without either, administrative endpoints return `403`. | `<admin-api-key>` |
| `PARTY2_CORS_ORIGINS` | Comma-separated origins granted CORS access. When unset, responses grant no cross-origin browser access. Requests that reach the server still follow the route's authorization. | `https://app.party2.game,http://localhost:3000` |
| `PARTY2_PUBLIC_BASE_URL` | Base URL of the public share pages. Unset, share pages return `404`. Startup requires an absolute HTTPS URL with an ASCII non-wildcard host without an IPv6 zone, a non-empty port in 1-65535 if one is given, and without credentials, query, fragment, whitespace, `'`, `;` or `,` when set. | `https://game.example` |
| `PARTY2_TRUSTED_PROXIES` | Comma-separated trusted reverse proxy CIDRs or IPs. When unset, `X-Forwarded-For` and `X-Real-IP` are not trusted and `RemoteAddr` identifies the client, which is safe for direct exposure. Set this behind a proxy so rate limits use the real client IP. An invalid value is a startup error. | `127.0.0.1/32,10.0.0.0/8` |
| `PARTY2_ASSET_PACKS` | Comma-separated directories of [image packs](../operations/deployment.md#image-packs), the first with the highest priority. Spaces around a directory are ignored, and its name cannot contain a comma. Unset or empty, every image is the fallback of its kind. Startup fails, naming the pack and the reason, when a directory is missing or does not follow the [pack contract](../assets/packs.md), or when two packs have the same ID. IDs unknown to the server are ignored and log a warning. | `/packs/mine,/packs/standard` |
| `PARTY2_PACK_HOURS` | Which [pack](../operations/deployment.md#image-packs) draws the top page, and the screen of players who chose to follow the hour, from which hour, as comma-separated pairs of an hour (`0`-`23`) and a pack ID. The player's own clock counts, and the last pair lasts until the first one of the next day. Images the pack lacks come from the order in `PARTY2_ASSET_PACKS`, which must include every pack named here. Unset or empty, that order serves all day. A wrong or repeated hour, or a pack not in use, is a startup error. | `4:dewdrop,9:sunflower,16:lantern,19:moonflower` |
| `PARTY2_LOG_LEVEL` | Minimum application log level (`debug`, `info`, `warn` or `error`). The default is `info`. Invalid values use `info` and log a warning. Use `debug` only in development. | `debug` |
| `PARTY2_MAX_PLAYERS` | Player account limit (default `999`). `0` or a negative value means unlimited. A non-integer value is a startup error. | `999` |
| `PARTY2_HOME_COMPANION_PHRASE_LIMIT` | Companion phrases kept per character (default `30`). The oldest phrases are removed beyond the limit. | `50` |
| `PARTY2_HOME_LETTER_LOG_LIMIT` | Letters kept in each inbox and outbox (default `30`). The oldest letters leave a box beyond the limit on its next send. | `50` |
| `PARTY2_HOME_LETTER_MAX_LENGTH` | Maximum letter body length, counted after HTML escaping (`&` counts as 5) (default `500`). Guild notices must also fit. A stored body above about 64 KiB fails. | `1000` |
| `PARTY2_HOME_LETTER_WAIT_SECONDS` | Seconds before a sender can follow their own latest letter in the same inbox (default `30`). | `5` |
| `PARTY2_HOME_SLEEP_BASE_SECONDS` | Base sleep duration in seconds before population scaling (default `300`). Unset or empty uses `300`; any other value must be a positive integer whose triple fits a Go duration, otherwise startup fails. | `120` |
| `PARTY2_RESCUE_SLEEP_SECONDS` | Seconds of sleep a rescue adds (default `600`), independent of the Home sleep base. Unset or empty uses `600`; any other value must be a positive integer up to `2147483647`, otherwise startup fails. | `60` |
| `PARTY2_ACTION_WAIT_SECONDS` | Seconds every Gateway command except rescue, wake, speech and `presence_refresh` is blocked after a successful command (default `4`). `0` lets the next command follow at once; the pace of battles and casino rooms and the wait after a kick stay. | `2` |
| `PARTY2_KICK_WAIT_SECONDS` | Action wait in seconds a kick (`きっく`) imposes on the removed member in every room and run (default `60`). | `10` |
| `PARTY2_ROOM_IDLE_SECONDS` | Seconds without activity after which a casino room, waiting quest room or run is cleaned up (default `1800`). An open room may keep its old limit until its next activity. | `120` |
| `PARTY2_ROOM_IDLE_SLEEP_SECONDS` | Seconds its members then sleep, counted from each member's last save (default `3600`). A value below the idle time leaves an inactive member no sleep. | `600` |
| `PARTY2_BATTLE_SPEED_SECONDS` | Seconds between one actor's actions in a run for さくさく, まったり and じっくり, as three positive integers separated by commas (default `3,18,25`). | `1,2,3` |
| `PARTY2_CASINO_SPEED_SECONDS` | The same for the wait after a casino room command (default `12,18,28`). | `1,2,3` |
| `PARTY2_EXILE_GUILTY_SLEEP_SECONDS` | Seconds an exiled character sleeps (default `3600`). | `60` |
| `PARTY2_EXILE_ACQUITTAL_SLEEP_SECONDS` | Seconds the applicant sleeps after an acquittal (default `432000`, 5 days). | `120` |
| `PARTY2_EXILE_CANCEL_WAIT_SECONDS` | Seconds after the last write to the exile board during which petitions cannot be withdrawn (default `10800`). | `30` |
| `PARTY2_PLACE_LOG_LIMIT` | Rows kept in each place and quest-room log, including waiting rooms and runs (default `30`). Older rows are trimmed on the next append. | `100` |
| `PARTY2_PLACE_LOG_TTL_HOURS` | Hours a place log is kept after its last append (default `168`, 7 days). Idle home, guild and room logs expire. | `72` |
| `PARTY2_PLACE_MEMBER_SECONDS` | Seconds a character stays in a place's member list after its last command (default `300`). | `600` |
| `PARTY2_INACTIVITY_DELETE_ENABLED` | Permanently deletes inactive accounts and their characters daily at 00:00 JST (default `false`). Invalid Go booleans prevent startup. The period counts from the character's last command, not from a login. | `true` |
| `PARTY2_INACTIVITY_RETENTION_DAYS` | General inactivity period in days. Beginners may expire after seven days. When enabled, startup requires a positive integer within the supported duration range. No default. Ignored when disabled. | `365` |
