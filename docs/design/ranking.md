# Rankings Design

## Overview

Rankings (`internal/ranking`; legacy `ranking.cgi`, `job_ranking.cgi`, `week_ranking.cgi`, `legend.cgi`) cover leaderboards, the hall of fame, the weekly job-change ranking and the public player list (`html/player_list.html`). Categories, columns, ordering, pagination and caching are owned by code and [OpenAPI](../api/openapi.json); schemas by the migrations.

## Boards and player list

**Decision (#2540): ties.** Legacy ties follow unspecified directory-read order, so Go's tie order is a native choice.

**Decision (#2801): daily JST midnight publication.** Legacy `party2/login.cgi:11,112–114` republishes the boards and the player list on login when `player_list.html` is at least one day old (`$update_cycle_day = 1`), and both pages read only those files. Go deliberately departs from the login-driven trigger by publishing once a day at **00:00 JST** via `party2:ranking:refresh` (reconciling missing or pre-boundary snapshots on startup/recovery). Public reads return only published snapshots (empty before initial publication) and never query live counters.

**Decision (#4660): held in process memory.** The server keeps each published snapshot in memory until the next publication and reads MariaDB only when it holds none. This relies on the single server process. A Valkey copy of the player list read slower than MariaDB, because decoding the list outweighs fetching it. Static files were rejected because sorting by any column would need either the whole list in the client or one file per order.

## Hall of fame

**Decision (#4646): no limit.** Legacy drops inductees beyond the newest `$max_log`. Go keeps all of them: a character enters each category once and leaves when it is deleted, so a list never outgrows the characters.

## Weekly job-change ranking

**Legacy timing.** `party2/login.cgi:14,112–120` rotates on a login when `log/week_ranking.cgi` is at least seven elapsed days old, and only when neither daily maintenance branch runs; `week_ranking.cgi` reads only that published file. There is no calendar anchor, and delayed logins or maintenance extend the period beyond seven days.

**Decision (#1252, 2026-10-11): JST Sunday midnight with one consolidated delayed rotation.** This deliberately departs from the drifting login-dependent rule; scheduling seven days after each actual rotation was considered and rejected.

- Weeks are `[Sunday 00:00 JST, next Sunday 00:00 JST)`, independent of host or player timezone.
- The effective cutoff is when the rotation takes its exclusive lock, not individual event times; writes admitted before it close in the old week. Exact event-time partitioning is not claimed.
- After downtime, all active counts are finalized once at recovery, including writes after the missed boundary. Separate results for missed weeks are never fabricated, and the next rotation is the first Sunday strictly after recovery.
- Reads return only the finalized previous-week snapshot (empty before the first rotation; #2801).

**Finding: first change uncounted.** `party2/lib/job_change.cgi:706–708` (`add_week_ranking_job_change`) registers a character's first change of the week as `name<>0<>`: no count, guild, color or icon. Each later change adds 1 and rewrites the guild, color and icon as they are after that change, so the count is one less than the changes made and the board shows values from the latest change, not from publication. Go reproduces this until Version 1.0 ([#3894](https://github.com/witchcraze/party2re/issues/3894)).

## Job popularity

**Decisions:** Past job changes cannot be reconstructed, so popularity starts at zero and accumulates only from changes after migration 097. Unlike legacy `job_ranking.cgi` (updated immediately on job change because its per-job log is small), Go publishes `job_popularity` in the same daily **00:00 JST** snapshot (`#2801`) so no public ranking endpoint exposes live reads.
