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
  by bearer-token digest or, without a token, by IP. Limiter failures skip the
  affected check and leave the route's authorization in place. See the
  [approved reload policy](../design/player-and-character.md#27-request-throttling-and-reload-sleep-penalty-reconciliation-approved-departure).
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
action name. Services add a record only for business context.

Error text stays in the log because most services have no other failure record.
Quoted values and credentials in it are redacted unless
[`PARTY2_LOG_LEVEL`](../development/environment-variables.md#optional-variables)
enables debug output, which is for development only. Redaction is a safeguard:
keep secrets out of errors and log inputs, and supply safe identifiers and
outcome categories.

## Personal Access Tokens and dual authentication

Bearer credentials with the PAT prefix go to digest lookup. Other bearer
credentials go to the session store. Both paths retain the same player ban and
ownership checks.

Creation reveals the secret once. Storage keeps only its digest, listing
exposes metadata, and revocation is owner-scoped. Operation schemas are in
[OpenAPI's player paths](../api/paths/player.json).
