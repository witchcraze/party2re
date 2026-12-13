# Exile Vote Board (荒らし追放騎士団)

Player-run petitions put a character to **sleep** without deleting or banning anyone (`party2/lib/exile.cgi`). Original quirks are kept on purpose pending [#1972](https://github.com/witchcraze/party2re/issues/1972); constants, validation limits, news output and OpenAPI schemas live in `internal/exile` and [OpenAPI](../api/openapi.json).

## Legacy findings and intentional departures

- **Board-wide withdrawal lock (`exile.cgi:29,140-141`):** measures the 3-hour window from the last write to the whole board, not per petition.
- **Off-by-one petition cap (`exile.cgi:26,97`):** counts each existing row before checking the limit of 3, so a 4th petition is admitted and once any applicant holds 4, nobody can file.
- **Broad opposition withdrawal (`exile.cgi:139-150`):** `exile_oppose` withdraws every open petition filed by the actor regardless of `target_name` before matching votes, and refuses the whole command during the withdrawal lock.
- **Verdict sleep replacement (`system.cgi:861`):** replaces any remaining sleep, even a longer one.
- **Unreproduced legacy code:** commented-out guilty sanctions (`exile.cgi:174-177`: account deletion, host blacklists, guild removal) and callerless `@追放騎士` petitions / `@` exemption (`system.cgi:1027`) are omitted.
- **Identity & unmatched votes (departures):** ballots and petitions store IDs plus snapshot names with exact-name target matching (refusing rename while involved) instead of `violator.cgi`'s substring matching; unmatched votes return `EXILE_PETITION_NOT_FOUND` rather than listing petitions.

## Sleep projection and active work

- **Cross-store boundary:** verdicts commit deadlines to `exile_sentences`, then under the board lock project unexpired deadlines to Valkey (`SetLockUntil`), set `characters.pending_wake = true` (including elapsed deadlines, never before sleep is published), and delete the sentence row. **Residual risk:** if Valkey fails or the process stops after a verdict, the sentence starts late at the next board command with its original deadline and replaces any intervening sleep.
- **Decision (#3497):** verdicts never cancel or force-settle active runs, lobbies or casino rooms (`exile.cgi:172,192`). Matching `party.cgi:14` and `sleep.cgi:30-38`, sleep preempts a single live activity ([activity contract](../architecture/client-agent-api.md#approved-navigation-and-progressive-observation-contract)), blocking continuations and ordinary leaves until sleep elapses and `home_wake` restores vitality even inside a surviving run.
