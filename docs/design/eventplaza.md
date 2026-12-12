# Event Plaza Design

The Event Plaza (`internal/eventplaza`, legacy `lib/event.cgi`) is the town plaza with its traveling merchant and the crowd a king sealing attracts. Visitors are the ordinary [place members](../architecture/place-log.md#members).

## Merchant

- **The count precedes the cleanup.** `party.cgi:17–29` loads `lib/event.cgi` before `read_member`, so each request selects the merchant from the raw stored rows: expired and duplicate rows still count, the request's own refresh does not, and the merchant's own row counts for the next request. A cleaned-count rule must not silently replace this. Every command, rejected ones included, is a visit ([#2714](https://github.com/witchcraze/party2re/issues/2714)); an observation shows the merchant the next command will meet and changes nothing.
- Expired visitor rows survive a plaza nobody visits for at most a day; legacy keeps them until the next visit.
- Only a purchase into the hand registers the item collection (`event.cgi:94–101`); a [Depot delivery](depot.md#delivery-capacity-by-caller) does not.

## Sealing crowd

Decision ([#1248](https://github.com/witchcraze/party2re/issues/1248)): follow the original. The celebration is only the crowd left in the plaza; there is no toast, reward or separate banquet period. Historical `celebration_banquets` and `banquet_toasts` rows stay untouched and unread.

- **Departure:** generic names replace the original guest and prop names and images (rule 00 §3).
- The two-hour setting is decremented before use and the ordinary member window is added on top, so a guest leaves 65 to 125 minutes after the victory (`_win_vs_king.cgi:5,56–71`).
- The candidate lists repeat a name (0-based guest slots 60 and 64, prop slots 20 and 24). Repeats weight the draw, and same-name rows collapse at the next cleanup.
