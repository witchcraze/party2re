# Casino Design

## Rooms

Idle-room removal sleeps the participants. The hour runs from each participant's persisted last gameplay save, since the legacy penalty write preserves their saved timestamp (`party2/lib/casino.cgi:178–190`, `party2/lib/sleep.cgi:19`). [Home](home.md#observation-visibility-and-navigation) owns explicit Wake. [Casino room logs](../architecture/place-log.md#casino-rooms) own speech and idle renewal.

**Approved departures:**

- A player may join a room where a participant has the same IP address, which `add_member` refuses (`party2/lib/casino.cgi:437–446`). An address does not prove identity, and the refusal would shut out households and shared networks.
- A kicked member stays at the casino. `kick` sends them to the quest place but writes their notice to the casino lobby's log (`party2/lib/_casino.cgi:165–183`); Go leaves them where the notice is.

## Game rules

- A Doppel parent win pays the pot without increasing casino wins. The legacy win write passes an unset recipient and the old counter value (`party2/lib/casino_doppel.cgi:115–140`), and `regist_you_data` ignores the empty recipient (`party2/lib/system.cgi:861–864`).
