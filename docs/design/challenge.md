# Endurance Challenge Design

## Overview

Endurance challenges (`vs_challenge.cgi`, `challenge.cgi`, stages 0–8) are consecutive waves in a room on the shared run host. Stage catalogs, enemy scaling, entry gates and transport are owned by code, [OpenAPI](../api/openapi.json) and the [run host](../architecture/transient-run-state.md#run-host-durable-command-boundary-1325). Evidence: `party2/` at revision `ff97fc549932a146cc945d7edf71b44c868a840e`.

**Decision ([#1866](https://github.com/witchcraze/party2re/issues/1866), 2026-11-23):** waves use explicit player commands on the shared run host instead of resolving each round in one request.

## Rules

- **The treasure threshold is redrawn every wave, and only the advancing member's flag counts.** `$tresure_round` is drawn when the stage file loads, which `set_monster` does on each `すすむ`, so its range is not a fixed floor per run; the roll then reads only the advancing member's taken-treasure flag, so a member without it can still find boxes after another has opened one (`challenge/0.cgi:8`; `vs_challenge.cgi:60–64`).
- **Challenge's `$win` is the room's record.** A nonzero value sends strong kills to the PvP counter and disables capture and enemy summons (`_battle.cgi:232–241`; `_skill.cgi:9835`). Beating the room's own record changes `$win` only if the room also beats the world record (`vs_challenge.cgi:73–93`).
- **Stage 5's `$stage > 20` branch is unreachable.** `$stage` is the Challenge number, so the `じばく` table never loads (`challenge/5.cgi:24–65`).

### Known gaps

- While the room's record is zero, an enemy summon loads the same-numbered Adventure stage file (`_skill.cgi:9861`). The run host rejects that summon ([#2724](https://github.com/witchcraze/party2re/issues/2724)).

## Individual Exit

`にげる` is the shared `nigeru` (`_battle.cgi:1184–1222`). Legacy has no wipe handler: a fallen member can only leave or be revived (`_battle.cgi:640–656`), so an all-fallen room stays until each member leaves or idle cleanup runs, and every departure pays the exit fatigue and accessory bonus for the current round.

**Pitfall:** item106's bonus is `floor(round × U)` with `U` uniform in `[0,77)`; multiplying the round by an integer draw is not equivalent.
