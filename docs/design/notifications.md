# News Design

`internal/notification` keeps the global news (`party2/news.cgi`).

- **Decision:** the action that makes news passes one finished plain-text line without HTML, which is stored as is, like a [trajectory](player-and-character.md#214-trajectory-軌跡) entry. News has no author: legacy `write_news` stores only the line and its date.
- **Decision:** news, and a letter that reports an action, are written in that action's transaction, so a failed write fails the action. The [transaction runner](../architecture/cross-domain-primitives.md#domain-events-and-commit-limitations) has no outer-commit hook, so a best-effort write would have to ignore database errors inside the transaction. Guild membership letters do not follow this yet ([#4327](https://github.com/witchcraze/party2re/issues/4327)).
- **Exception:** the unsealing news follows the opening of the sealing rooms, which runs after the unseal commits; its failure is only logged.
- **Exception:** a letter refused by the wait between consecutive letters is skipped and the action stands. Legacy `send_letter` only sets `$mes` there.
