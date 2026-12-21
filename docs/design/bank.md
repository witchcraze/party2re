# Bank System Design

## Overview

The Bank (銀行, `party2/lib/bank.cgi`) stores gold per character, not per account, with no fees or interest, and counts toward the wealth ranking. It has no player-to-player transfer; players send gold through the [Depot](depot.md#5-mailing-items-and-money-おくる). Limits, shapes and transport are owned by code and [OpenAPI](../api/openapi.json).

## Rules

- **Wallet clamp on withdrawal:** legacy adds the whole requested amount to the wallet and then returns anything above 999,999 G to savings (`bank.cgi:85–88`), so a withdrawal never fails because the wallet is full. The reply still names the requested amount (`bank.cgi:89`).
- **Deposit limit:** legacy checks the limit before the wallet, and answers with a logged refusal reply, which changes nothing but still starts the action wait (`bank.cgi:51–53`). Bank therefore returns it as a success, not a rejection.
- **Invalid amount:** a missing or out-of-range amount was a private prompt (`$mes`), so `bank_deposit` and `bank_withdraw` reject it and log nothing (`bank.cgi:47–70,77–101`).
