# Rescue & Helper Quest Design

Evidence: `party2/` at revision `ff97fc549932a146cc945d7edf71b44c868a840e`.

## Helper quests

- The `helper` town scene keeps the legacy title `手助けクエスト`; the clerk `@リッカ` is a Dragon Quest name, so the reconstruction uses `@ミモザ` (rule 00 §3).

### Lifecycle and Expiration

- **Pitfall:** `kaiketsu` (`lib/helper.cgi:92–145`) checks materials and conditions **before** the deadline, so an eligible player can still complete a target after it expires.
- Targets of stored uncompleted requests are not sold in shops, also after their deadline (`system.cgi:1424–1438`, `get_helper_item`), until no uncompleted request needs them.

### Initial supply (#1226)

**Decision (#1226):** following 「原点に合わせてね」, automatic initial supply is **zero**: no startup seeding, minimum board size, periodic top-up or read-triggered generation. The recovered container (`docker-entrypoint.sh:7–10`) creates an empty `helper_quest.cgi`, and `lib/helper.cgi:60–86,92–148` only generates replacements when resolving or renewing existing requests, so an empty board stays empty. Historical live-server seed data is unknown; any automated provisioning needs its own decision.

## Emergency rescue

**Pitfall:** legacy `refresh_player` (`rescue.cgi:53–70`) empties only the screen module `$m{lib}`; quest/room membership (`$m{quest}`) and its files survive, so rescue never ended activities. The administrator's counterpart `admin_refresh` is never dispatched (`admin.cgi:26`), so its button has no effect.

**Decision (#4607):** rescue returns a character outside the town to it and adds the [configured penalty](../development/environment-variables.md#optional-variables) to any remaining sleep; a recorded Heaven or Underworld visit ends as on an ordinary exit. In the town nothing changes. This is slightly milder than legacy, which keeps `$m{lib}` after walking to the park and charges there too. Administrator unstuck returns the character without a penalty.

**Decision (#1099):** while any feature activity remains, rescue and administrator unstuck change nothing and report it. Those activities end only through their owners' commands; rescue adds no forced exit or settlement rule. PvP claims left after live-room loss converge through [PvP-owned recovery](../architecture/transient-run-state.md#pvp-financial-publication).

**Decision (#1100):** legacy saves the emptied module and the added sleep in one `write_user`; here they span SQL and Valkey without atomicity. The committed `rescue_records` deadline is the recovery authority: failures return errors, and retries settle the same obligation, even from the town, without charging again or extending it by publication delay. Feature activity started meanwhile does not block the owed sleep; that rescue leaves the scene alone. An unconfirmed row is not enforced before the next rescue (no action restriction or background retry), so it lapses if its deadline passes first.
