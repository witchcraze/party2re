# Guild System Design

## Overview

Guilds (`guild.cgi`, `join_guild.cgi`) are social organizations ranked by Guild Points. Legacy Party2 has **no guild levels, donation EXP or capacity scaling**. Fees, name and title validation, point awards and transport are owned by code and [OpenAPI](../api/openapi.json). Renaming (`＠かいめい`) is commented out of the legacy dispatch (`lib/join_guild.cgi:55,63`), so it is unreachable and not reconstructed.

## Membership

### Broadcast Callouts (`よびかける`)

Letters go to every roster row in order, **including pending applicants** and the sender, under the shared [letter rules](home.md#letter-settings). A throttled or failed recipient stops the broadcast (`lib/guild.cgi:50–57`); earlier deliveries stay, and no point is awarded or activity recorded.

### Guild Master Succession & Dissolution News

**Decision (#993, 2026-10-04):** restore legacy pending-inclusive roster survival and succession (`delete_guild_member`, 「原典方式へ戻す（再構築方針に沿う推奨案）」) — pending rows count toward survival and can inherit leadership; the `参加申請中` filter in `lib/join_guild.cgi:340–347` belongs to renaming (`kaimei`), not succession. **Legacy pitfall & departure:** `delete_guild_member` (`lib/system.cgi:1154–1168`) updates the roster and guild master record without updating the successor's personal affiliation (`$m{guild}`), unlike approval (`lib/guild.cgi:235`). Go keeps affiliation solely in the membership relation, so a promoted applicant becomes active without an approval letter (and candidates affiliated elsewhere are skipped) rather than reproducing that inconsistency.

Dissolution news is published only if dissolution commits: member removal writes it in the same transaction so caller rollbacks undo it, while manual and inactivity disbandment publish it after commit.

## Decorations

**Reconstruction decision:** decorative NPC entries belong to guild display storage, separately from the player roster, because legacy `log_member.cgi` mixes players and display objects. Decorations confer no affiliation or authority and do not participate in player capacity or leadership succession.

**Legacy finding:** Heaven's gold medals and GvG medals enter the same display, so wishes can leave a tier above the promotion threshold. A later GvG victory reaching that tier clears all its medals in exchange for one medal at the next tier (`party2/lib/god.cgi:43–55`, `party2/lib/vs_guild.cgi:216–229`). Each GvG victory medal captures its award-time tier count (including wish medals in that tier) as its caption suffix, whereas Heaven wish medals use the plain tier caption (`party2/lib/vs_guild.cgi:208–229`, `party2/lib/god.cgi:43–55`). Historical decoration rows migrated from aggregate counts before ordinal tracking have no recoverable award-time count and render with the plain tier caption.

## Inactivity and point decay

- Guilds with no member activity for 20 days are disbanded. Legacy checks the age of the room's member list (`lib/join_guild.cgi:428`, `check_dead_guild`), which every request inside the guild room rewrites, so presence alone keeps a guild alive; Go therefore counts guild-room commands as well as guild mutations.
- **Decision:** the public guild list is a snapshot published with each decay, once per JST date. A failed decay is retried until that date ends, and missed dates are not made up: a failure leaves the legacy login-driven rollup due, and a late one decays once however many days passed (`party2/login.cgi:112–117`). Administrators can run an additional decay.

## Operator policy for duplicate affiliations

If historical concurrency bugs left a character with several active affiliations, an operator decides the true one and demotes or removes the others. Automatic guild deletion or confiscation of points or assets is prohibited.
