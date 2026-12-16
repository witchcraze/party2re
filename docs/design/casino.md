# Casino Design

## Rooms

Idle-room removal sleeps the participants. The hour runs from each participant's persisted last gameplay save, since the legacy penalty write preserves their saved timestamp (`party2/lib/casino.cgi:178–190`, `party2/lib/sleep.cgi:19`). [Home](home.md#observation-visibility-and-navigation) owns explicit Wake. [Casino room logs](../architecture/place-log.md#casino-rooms) own speech and idle renewal.

## Game rules

- Card-game wagers can drive the balance below zero. Later coin credits pay down the debt (`party2/lib/_casino.cgi:262–290`, `party2/lib/casino.cgi:651–665`).
- A Doppel parent win pays the pot without increasing casino wins. The legacy win write passes an unset recipient and the old counter value (`party2/lib/casino_doppel.cgi:115–140`), and `regist_you_data` ignores the empty recipient (`party2/lib/system.cgi:861–864`).
