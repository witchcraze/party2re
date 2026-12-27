# Interfaces and Component Contracts

## Application API boundary

HTTP authenticates callers, enforces character ownership and presents
client-safe responses. UI-independent application services own game rules. The
[security rules](../../.agents/rules/06-security.md#2-api-authorization-boundary)
govern service authorization. Route schemas and security requirements are in
[OpenAPI](../api/openapi.json).

- **Browser access.** CORS grants browser access to configured origins.
  Operation authorization is independent of preflight. See the
  [origin configuration](../development/environment-variables.md#optional-variables).
- **Client IP.** Use the immediate peer unless it is a configured trusted
  proxy. Only then consult forwarding headers. Walk `X-Forwarded-For` from
  right to left and use the first untrusted hop when present. The planned
  [IP registration denial](../design/admin.md#33-optional-ip-registration-denial-planned)
  shares this boundary.
- **HTTP throttling.** Registration and login are limited by client IP.
  General throttling combines an aggregate IP quota with a caller quota keyed
  by bearer-token digest or, without a token, by IP. See the
  [approved reload policy](../design/player-and-character.md#27-request-throttling-and-reload-sleep-penalty-reconciliation-approved-departure).
- **Store outages.** A request fails with `500` when its quota or the maintenance
  status cannot be read. Health, the API document and the browser client's files
  are still served, so the client can report the outage.
- **Middleware responses.** Every OpenAPI operation declares the throttling
  `429`, maintenance `503`, and optional `X-RateLimit-*` response headers its
  route can emit so generated clients see them
  ([`TestOpenAPIMiddlewareResponses`](../../internal/api/http/openapi_contract_test.go)).
- **Registration capacity.** Account registration returns `409` at capacity. See the
  [approved capacity policy](../design/player-and-character.md#28-registration-population-limit--capacity-reconciliation-1105).

The [Client / Agent Gateway](client-agent-api.md) owns interactive observation
and commands, including [normal-run commands and recovery](client-agent-api.md#normal-run-commands-and-recovery).

## ScheduledAction contract

Treat the stored action as untrusted input. Validate it when reading execution
candidates and before the worker acquires a lock. See the
[scheduled work lifecycle](valkey-keyspace.md#scheduled-work-lifecycle) and the
[feature boundary for delayed rewards](components.md#feature-modules).

## Application logging contract

Services use an injected structured logger and record each operation failure
once. Repositories propagate failures to the caller for logging. HTTP records
the cause and original error type of a 5xx response once per request with its
route pattern and status. Gateway action failures also include the registered
action name. HTTP adds no path values, query data, headers or request body to
the record. Services add a record only for business context.

Bearer lookup and revocation failures suppress any cause that could include the credential,
even in debug logs. The logger also redacts quoted values and credentials unless
[`PARTY2_LOG_LEVEL`](../development/environment-variables.md#optional-variables)
enables debug output. Keep secrets out of errors and log inputs, and supply
safe identifiers and outcome categories.

## Personal Access Tokens and dual authentication

A player holds at most one token, for an agent to use instead of the password.
Issuing it is an approved addition to the original, offered as a command only in
the player's own home: it replaces the held token and reveals the secret once,
to the caller alone. Storage keeps only the digest. Revoking is a player route
instead, because an agent can keep the character asleep, waiting or away from
home. Both require a login session, so that revoking the token ends all of the
agent's access. Other player routes accept either credential, except logout,
which ends a session. See the OpenAPI
[bearer authentication contract](../api/base.json) and
[player operations](../api/paths/player.json).
