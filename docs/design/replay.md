# Replay recording, personal archives and visibility

**Decision (#1251):** Replay follows the original's operation-driven scenes and personal archive, not universal recording or sharing of battle results. Legacy references are relative to `party2/`.

## Original content and access boundary

- **Recorded modes:** only type-1 adventures (`vs_monster`), solo or party. An adventure's own boss floor belongs to it; Dungeon, Challenge, PvP, GvG and the type-6 sealing battle have no capture or copy path.
- **No publisher:** `replay.cgi` reads a global replay anonymously, but nothing in the supplied source writes one. Manual screenshots publish to the separate screenshot log (`lib/system.cgi:165–232`); neither they nor a sharing toggle may become a public Replay source.
- **Content:** a scene holds only what its submitter's screen shows. The comment window is `_sukusho_mes`'s three rows, not the similarly named five-row `_replay_mes`. Engine turn logs and stat snapshots are not substitutes.

## Capture and display projection

Scenes are structured facts rendered by HTTP, like the [quest-room log](../architecture/place-log.md#quest-rooms). Non-obvious legacy behavior:

- A scene is recorded exactly when the operation writes the room log (`party.cgi:20–27`), so comments, whispers (without their text) and spectators' talk record one; screenshots, rejections and the last participant's exit set `$mes` and do not.
- The title and stage background are fixed before the operation (`get_header_data`); members and comments are taken after it. A field is shown only if one existed before the operation, so one the operation creates first appears in the next scene.
- The room shares one sequence of its submitters' differing views. A spectator has no color, so every fallen member is hidden from theirs.
- Every type-1 member has the leader's color, unopened chests are members, and the overlay images the renderer reads are never set.

## Ordering and byte budget

**Decision (2026-11-04):** count the persisted UTF-8 scene encoding instead of legacy HTML bytes. Capture stops only once the total is *greater than* 2,097,152, so the last scene may cross it (`lib/system.cgi:1499–1521`): there is no strict cap, eviction or age-based pruning.

An exit copies the scenes before its own to that character's only slot; an empty source keeps the previous copy. Timeout is not an exit.

## Command commit and publication failure

Legacy aborts on a file error without undoing gameplay. Instead:

- The scene and the exit's copy intent commit with the [run command](../architecture/transient-run-state.md#one-command-one-bounded-sql-transaction); failing to save them aborts it.
- Publication follows the confirmed commit and is optional to gameplay: on failure the exit stands, the previous copy stays readable and the receipt reports `pending`. Resending the same exit command, or the character's next exit, resumes only the copy. GET never publishes.
- An older copy finishing late never replaces a newer one, and an unreadable source is an error, not an empty archive.

## Read and migration target

Replacing password-in-form reads with sessions ([#3362](https://github.com/witchcraze/party2re/issues/3362)):

- Only the owner of the recipient character reads a personal archive; being a participant, spectator, guild member or holder of an ID grants nothing. Unauthorized and nonexistent details are the same not-found result.
- Only a proven global replay may be anonymous, so the recent feed stays empty. Apply visibility before pagination.
- **Decision:** historical `battle_replays` rows have no trustworthy provenance: they stay stored but unavailable unless independent archive-copy evidence establishes a recipient. Never guess one from combat headers or membership. Their stat and turn-log payloads exceed the scene contract, so no visibility flag may expose them.
