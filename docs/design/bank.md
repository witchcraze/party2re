# Bank System Design

## Overview

The Bank (銀行, `party2/lib/bank.cgi`) stores gold per character, not per account, with no fees or interest, and counts toward the wealth ranking. It has no player-to-player transfer; players send gold through the [Depot](depot.md#5-mailing-items-and-money-おくる). Limits, shapes and transport are owned by code and [OpenAPI](../api/openapi.json).

## Rules

- **Wallet clamp on withdrawal:** legacy adds the whole requested amount to the wallet and then returns anything above 999,999 G to savings (`bank.cgi:85–88`), so a withdrawal never fails because the wallet is full. The reply still names the requested amount (`bank.cgi:89`).
- **Deposit limit:** legacy checks the limit before the wallet, and answers with the logged reply `これ以上お預かりできません`, which changes nothing but still starts the action wait (`bank.cgi:51–53`). Bank therefore returns it as a success, not a rejection.

## Observation and retained routes

Selecting `bank` observes savings state through the [context and recovery contract](../architecture/client-agent-api.md); NPC talk and inspection use the shared [NPC commands](../architecture/place-log.md#npc-interaction).

| Legacy action | Disposition |
| --- | --- |
| `あずける` / `ひきだす` (`bank.cgi:31–34`) | `bank_deposit` / `bank_withdraw`. A success logs `＠あずける>NG` / `＠ひきだす>NG` and the teller's reply; a missing or out-of-range amount was a private prompt (`$mes`), so it rejects and logs nothing. |
