# Casino Design

## Rooms

Idle-room removal sleeps the participants. The hour runs from each participant's last action, since the legacy penalty write preserves their saved timestamp (`party2/lib/casino.cgi:178–190`, `party2/lib/sleep.cgi:19`). [Home](home.md#observation-visibility-and-navigation) owns explicit Wake. [Casino room logs](../architecture/place-log.md#casino-rooms) own speech and idle renewal.

### Observation and visibility

The anonymous lobby exposes public summaries of active rooms. Room detail requires an owned character admitted explicitly through join or spectate. Those commands enforce the room password and spectator allowance. Observation does not advance play, settle wagers or renew the room lifetime.

### Scoped legacy dispatch reconciliation

The `インディアン`/`ハイロウ`/`ドッペル` dispatch entries select the game type for `casino_room_create` (`party2/lib/casino.cgi:102–104,299–333`). The [Gateway mapping](../architecture/client-agent-api.md#entry-and-continuation) covers in-room commands. In-room `すくしょ` awaits server-side capture ([#2638](https://github.com/witchcraze/party2re/issues/2638)).

## Game rules

- Card-game wagers can drive the balance below zero. Later coin credits pay down the debt (`party2/lib/_casino.cgi:262–290`, `party2/lib/casino.cgi:651–665`).
- A Doppel parent win pays the pot without increasing casino wins. The legacy win write passes an unset recipient and the old counter value (`party2/lib/casino_doppel.cgi:115–140`), and `regist_you_data` ignores the empty recipient (`party2/lib/system.cgi:861–864`).
