# Monster Book & Collection Design

## Rules

- Legacy equipment columns use values calculated when the tables load, including random rolls and some strengths based on the viewer's stats (`lib/_data.cgi:399–407,440–452,511–516`). The Home view uses the same nominal values as the shops so repeated observations show stable values.
- Monster book entries are keyed by canonical verified-icon species ID (`stagedata.SpeciesIDFromIcon(Icon)`, falling back to `SpeciesID` and then `MonsterID`), so distinct encounters sharing one verified icon count as one discovery and preserve the first capture's immutable snapshot (`party2/lib/_add_monster_book.cgi:25–29`). **Decision:** pre-GA encounter-keyed rows, duplicate snapshots, and pre-GA completion awards are not migrated or reconciled; records predating the snapshot stay empty instead of fabricating stats.
- PvP opponents never enter the monster book.

## Completion and induction

Hall-of-fame induction is mandatory; completion is marked only after induction succeeds, so a failed induction is retried on the next defeat or discovery, once and without duplicates. News is best effort and published only on the first completion. Characters who completed before this rule and lost their induction are repaired through the collection service's recovery operation, not ad hoc SQL.

Discovery and induction failures propagate out of the enclosing acquisition or battle settlement and roll it back as a whole; adding a discovery caller must keep this.

Hand items are not registered by every Go acquisition path: raffle (`party2/lib/lot.cgi:133–141`) and combat stored-tool exchange (`job50`/`job86`, matching `party2/lib/_skill.cgi:10457–10461,10505–10509`) omit `add_collection` as in legacy, and `home_collection` is read-only (unlike `collection.cgi:37`). A successful Flea Market listing (`party2/lib/free.cgi:130–131`, `syuppin`) or Player Store gold/barter listing (`party2/lib/store.cgi:175–176,276–277`, `syuppin`, owner `kokan`) still registers the items the lister is currently holding; the listed Depot item is outside this registration, and Player Store visitor purchases and trades do not trigger it.
