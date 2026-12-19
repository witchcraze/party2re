# Character Progression & Level Growth Design

## Level-Up Growth & Orb Timing

- **Active-hand orb scope (`_battle.cgi:316,327,1747–1760`)**: Level-up orb modifiers (`item-152`–`item-157`) inspect only the active combat hand (`$ms{$m}{ite}`), not unequipped or ambiguous bag items.
- **Request-start Job-49 bound (`party.cgi:11–13`, `_data.cgi:145–153`, `_battle.cgi:314–330`)**: Job 49 (`たまねぎ剣士`) growth bounds (`$m{sp} * 0.02`) are evaluated once when `_data.cgi` loads after `read_user`, so every level gained in that request reuses the fractional request-start SP instead of recomputing after `lv_up` increments `$m{sp}`.
- **Extended skills omitted from level-up narration (`_battle.cgi:347–355`, `_skill.cgi:57–66`)**: Extended job skills store `'ex_<SP>'` strings that `set_action` parses, while `lv_up` compares `$skills[$i][0] eq $m{sp}` verbatim, so extended skills are never announced on level-up even when holding an extension item.

## Celestial OverLevel (天界限界突破)

**Pitfall:** the Heaven wishes only toggle `over_lv` (`god.cgi:121–130`); the actual stat and level limits are applied later by `system.cgi`'s `write_user` (`49–69,92–97`). Restoring the normal cap therefore reduces level and stats without resetting experience or SP.

**Decision (Fictional Rebirth Eliminated):** The original Party2 CGI contains no reincarnation/rebirth loop. Clicker-style `RebirthCount` and rebirth stat multipliers are excluded in favor of celestial OverLevel.
