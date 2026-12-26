# Photo Contest Design

## Round lifecycle

- Postponement uses the current check time (`contest.cgi:256`) so a delayed settlement still schedules a future deadline.
- New submissions join the preparing round, so allowing settlement below quorum prevents the voting round from stalling. Hall of Fame eligibility still requires quorum (`contest.cgi:186`).

- **Decision (#4646):** past winners are kept without a limit, also after their character is deleted. Legacy stops at `$max_log`, but a round adds at most one winner in ten days.

## Prizes

See Depot for [held gold](depot.md#6-held-gold) and [medal delivery](depot.md#delivery-capacity-by-caller).

- **Legacy discrepancy** (`contest.cgi:18–24,204–218`): the unpublished medal table lists `10/6/3`. Each entrant receives one fewer because the final medal targets an undefined variable outside the voter loop.
- [Decision #1250](https://github.com/witchcraze/party2re/issues/1250) preserves the actual payouts of `9/5/2` plus one medal per voter for the winning entry. A self-voting champion receives both awards.

## Screenshots

The public feed filter counts matches across captured messages after stripping the place title, member list, speaker names and timestamps (`lib/system.cgi:165–225,1572–1596`). Filtering leaves the personal album intact. The capacity refusal omits the stray closing tag at line 176.
