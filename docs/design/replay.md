# Replay recording, personal archives and visibility

**Decision (#1251):** Replay follows the original's operation-driven scenes and personal archive, not universal recording or sharing of battle results. Legacy references are relative to `party2/`.

## Original content and access boundary

- **Recorded modes:** only type-1 adventures (`vs_monster`), solo or party. An adventure's own boss floor belongs to it; Dungeon, Challenge, PvP, GvG and the type-6 sealing battle have no capture or copy path.
- **No publisher:** `replay.cgi` reads a global replay anonymously, but nothing in the supplied source writes one. Manual screenshots publish to the separate screenshot log (`lib/system.cgi:165–232`); neither they nor a sharing toggle may become a public Replay source, so Replay has no anonymous read.
- **Decision:** a session replaces the password form. Only the recipient character's owner reads the personal archive; taking part, spectating or sharing a guild grants nothing.
- **Content:** a scene holds only what its submitter's screen shows. The comment window is `_sukusho_mes`'s three rows, not the similarly named five-row `_replay_mes`. Engine turn logs and stat snapshots are not substitutes.

## Capture and display projection

Scenes are structured facts rendered by HTTP, like the [quest-room log](../architecture/place-log.md#quest-rooms). Non-obvious legacy behavior:

- A scene is recorded exactly when the operation writes a log (`party.cgi:20–27`), so comments, whispers (without their text) and spectators' talk record one; screenshots, rejections and the last participant's exit set `$mes` and do not. A round-0 `＠さそう>name` writes the quest lobby's log instead (`_skill.cgi:769–777`), so its scene's comments are the lobby's.
- The title and stage background are fixed before the operation (`get_header_data`); members and comments are taken after it. A field is shown only if one existed before the operation, so one the operation creates first appears in the next scene.
- The room shares one sequence of its submitters' differing views.
- Every type-1 member has the leader's color, unopened chests are members, and the overlay images the renderer reads are never set.
- **Decision (#3590, 2026-12-13):** waiting Adventure party lobbies stage pre-run scenes in Valkey ([keyspace](../architecture/valkey-keyspace.md)) so SQL retention never sweeps active lobbies. Start adopts them into the run's source; waiting-lobby leave commits a personal copy before deleting staging on last leave (timeout disposal discards them).

## Ordering and limits

**Decision (#4645, 2026-12-26):** limits count scenes, not bytes. A run records its first 1,000 scenes, waiting ones included, and a waiting lobby keeps only its newest 100.

- Legacy stops once the room's file exceeds 2,097,152 bytes (`lib/system.cgi:1499–1521`). That limit comes from appending to one file; 1,000 scenes is about what the file held.
- Waiting scenes use memory and are copied into the run at its start, so lobby talk must not fill either. Dropping the oldest keeps the talk nearest the start and leaves the run at least 900 scenes.
- Keeping a run's newest scenes was rejected: members who left earlier share its first scenes in their copies.

An exit copies the scenes before its own to that character's only slot. An empty source keeps the previous copy. See [retention](../architecture/transient-run-state.md#individual-settlement-and-recovery) for the lifetime of archived scenes.

## Command commit and publication failure

Legacy aborts on a file error without undoing gameplay. Instead:

- The scene and the exit's copy intent commit with the [run command](../architecture/transient-run-state.md#one-command-one-bounded-sql-transaction); failing to save them aborts it.
- Publication follows the confirmed commit and is optional to gameplay: on failure the exit stands, the previous copy stays readable and the receipt reports `pending`. Resending the same exit command, or the character's next exit, resumes only the copy. GET never publishes.
- An older copy finishing late never replaces a newer one, and an unreadable source is an error, not an empty archive.
