# Guild System Design

## Overview

Legacy guilds have **no levels, donation EXP or capacity scaling**. Renaming (`＠かいめい`) is commented out of the legacy dispatch (`lib/join_guild.cgi:55,63`), so it is unreachable and not reconstructed.

## Membership

### Broadcast Callouts (`よびかける`)

Letters go to every roster row in order, **including pending applicants** and the sender, under the shared [letter rules](home.md#letter-settings). A throttled or failed recipient stops the broadcast (`lib/guild.cgi:50–57`); earlier deliveries stay, and no point is awarded or activity recorded.

### Guild Master Succession

Only the current leader's role grants authority. Keep the title field's two legacy uses (`party2/lib/guild.cgi:165–177,197–247`). Exact `追放` rejects an applicant or expels a member. Exact `ギルマス` and `参加申請中` are reserved, but a title containing `ギルマス`, such as `副ギルマス`, gives succession priority in roster order (`party2/lib/system.cgi:1147–1168`).

**Approved departure:** a title holds six full-width or twelve half-width characters, as the legacy help says. The legacy check counts bytes (`party2/lib/guild.cgi:178`), which stops UTF-8 titles at four full-width characters, so no accepted title reached that priority there; in Go it applies.

Applicants count toward survival and can inherit. The pending filter in `lib/join_guild.cgi:340–347` belongs to renaming. Legacy succession leaves personal affiliation stale, unlike approval (`lib/guild.cgi:235`). Go uses membership as the sole affiliation record, so promotion activates an applicant without an approval letter and skips candidates active elsewhere.

## Decorations

**Approved departure:** a guild wallpaper needs enough gold. The legacy check looks up the typed name among keys that end in `.gif`, so it never runs and the purchase can leave negative gold (`party2/lib/join_guild.cgi:95–98,103–112`); the store's own command checks correctly (`party2/lib/store.cgi:598–611`).

**Reconstruction decision:** decorative NPC entries belong to guild display storage, separately from the player roster, because legacy `log_member.cgi` mixes players and display objects. Decorations confer no affiliation or authority and do not participate in player capacity or leadership succession.

**Legacy finding:** Heaven's gold medals and GvG medals enter the same display, so wishes can leave a tier above the promotion threshold. A later GvG victory reaching that tier clears all its medals in exchange for one medal at the next tier (`party2/lib/god.cgi:43–55`, `party2/lib/vs_guild.cgi:216–229`). Each GvG victory medal captures its award-time tier count (including wish medals in that tier) as its caption suffix, whereas Heaven wish medals use the plain tier caption (`party2/lib/vs_guild.cgi:208–229`, `party2/lib/god.cgi:43–55`). Historical decoration rows migrated from aggregate counts before ordinal tracking have no recoverable award-time count and render with the plain tier caption.

## Inactivity and point decay

- Guilds with no member activity for 20 days are disbanded. Legacy checks the age of the room's member list (`lib/join_guild.cgi:428`, `check_dead_guild`), which every request inside the guild room rewrites, so presence alone keeps a guild alive; Go therefore counts guild-room commands as well as guild mutations.
- **Decision:** the public guild list is a snapshot published with each decay, once per JST date. A failed decay is retried until that date ends, and missed dates are not made up: a failure leaves the legacy login-driven rollup due, and a late one decays once however many days passed (`party2/login.cgi:112–117`). Administrators can run an additional decay.

## Operator policy for duplicate affiliations

If historical concurrency bugs left a character with several active affiliations, an operator decides the true one and demotes or removes the others. Automatic guild deletion or confiscation of points or assets is prohibited.
