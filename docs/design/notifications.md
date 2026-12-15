# News & Player Notifications Design

`internal/notification` provides global server news broadcasts (`party2/news.cgi`) and account-scoped player notification inboxes. Validation limits, categories, pagination, persistence schema, and transport shapes are owned by `internal/notification/`, [migrations](../../migrations/), and [OpenAPI](../api/openapi.json).

## Character joining news

Character creation publishes one joining article through the injected `character.NewsPublisher`, after saving the character, initial depot and any eligible [referral delivery](player-and-character.md#210-registration-referral-delivery) in the same SQL transaction. The publisher must propagate that transaction context without independent commits or external side effects. News becomes visible when the enclosing transaction commits; save/publication failures and outer rollback leave no joining article, referral grant or partially created character.

Joining articles use category `character`, author `System`, and plain-text title/content containing the new character's name and ID, without account identity or legacy HTML. Ordinary character saves and updates do not emit joining news. This is a global feed entry; the character's own birth entry belongs to its [trajectory](player-and-character.md#214-trajectory-軌跡).
