# Endgame Wishes & Limit Breaks Design (天界・裏天界)

The God system (`internal/god`, legacy `god.cgi` and `u_god.cgi`) grants one wish per audience in Heaven (`@神`, reached with item059) or the Underworld (`@神?`, reached with item262). The wish catalog, costs and effects are owned by `internal/god`; this document keeps decisions and non-obvious legacy findings. Guild display entries follow the [decoration ownership decision](guild.md#decorations).

## Visit

- Using the reins from either Home source records the realm on the character (`god_visit`, the legacy `$m{lib}`) and consumes one in the same transaction. A wish is granted in the recorded realm, and granting clears the visit in the wish's transaction. A rejected wish, or one the god refuses (legacy `$mes`: `wish_lover`, `wish_stats` while limit-broken, `wish_celestial_dragon` for a celestial dragon, an Underworld wish at tier 5), mutates nothing and the visit continues. A guild wish outside a guild is granted with no effect (`god.cgi:38,46`).
- **Decision:** reins used while a visit is recorded have no effect and are kept. Legacy cannot reach this because items are used only at Home.
- The visit is the character's place, as legacy reins set `$m{lib}` (`_data.cgi:961,2074`): while it is recorded, context shows the realm's scene whatever the saved selection says. Legacy `＠いどう`/`＠まち`/`＠ほーむ` replace `$m{lib}` (`system.cgi:266–330,416–421`), so any navigation that leaves the scene forfeits the visit. **Decision:** a granted wish returns to the saved selection instead of forcing Home (`god.cgi:176`); the reins are used at own Home, which is normally that selection.

## Heaven wishes

- `wish_refresh` subtracts 150 fatigue with no lower bound, so fatigue can go negative and absorb later fatigue; HP/MP are unchanged. The HP/MP restore near it in `god.cgi` belongs to `job_change` and is not reached. **Decision:** `wish_full_recovery` has no legacy origin and is rejected as an unknown wish (#1167).
- `wish_all_orbs` replaces the orb string, overwriting the phoenix's awakened state, so the character must pray at the [Altar of Rebirth](altar-of-rebirth.md) again before its travel wishes unlock.
- The delayed limits applied after `wish_limit_break_level` or `wish_restore_level_limit` are explained in [Progression](progression.md#celestial-overlevel-天界限界突破).
- `wish_celestial_dragon` changes to job70 through the same transition as a normal change: the departing job's SP and first-time mastery are recorded, a mastered job70's retained SP is restored, and the job history and current job move with the character. The normal change's level 20, item, guild-point and weekly-ranking effects live in `job_change.cgi`'s caller and do not apply. Unlike a normal cross-job change it keeps the limit-break flag.
- **Decision:** legacy `negau` lists and matches wishes only up to `$#prizes - 1`, so the secret `メイドを雇いたい`, kept last, is never granted although its effect is defined and the god's `＠しらべる` hint inserts that command. Go keeps it out of the wish list, offers it only through the Heaven god's `npc_inspect` ([NPC interaction](../architecture/place-log.md#npc-interaction)), and grants it on every request, as its handler has no limit.
- **Pitfall:** the legacy wish path checks job completion as exactly `$#jobs − 1` (86) mastered jobs against the flag shared with the normal 72-job check, so it practically never fires. **Decision:** the wish does not evaluate completion; the next normal departure does, using the 72-job rule.

## Underworld wishes

**Pitfall:** `u_god.cgi:81–190` copies the job-change and mastery routines from `job_change.cgi`, but no Underworld wish calls them.
