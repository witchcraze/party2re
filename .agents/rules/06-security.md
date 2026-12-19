---
name: Security Rules
description: Rules for security-sensitive changes, authorization, credentials and dependencies.
---

# Security Rules

## 1. Security-Sensitive Changes Require Explicit Review
MUST NOT merge silently a change affecting: authentication/authorization, secret storage, input validation, injection (SQL, command, path traversal), XSS/CSRF, SSRF, deserialization, rate limiting/resource exhaustion, or logging of sensitive data.

## 2. API Authorization Boundary
HTTP authenticates; the Service/domain boundary MUST also verify that the session's `PlayerID` owns the resource before critical domain logic runs.

## 3. Mandatory Auth Helper and Common Wrapper Anti-Bypass Rule
- HTTP handlers taking `character_id` (path or body) or mutating character state MUST use `withAuthenticatedCharacter`, `authenticatePlayer` or `authenticateAdmin`.
- MUST NEVER decode `req.CharacterID` from a body without verifying `char.PlayerID == player.ID`.
- Enforced by `internal/architecture/auth_lint_test.go`.

## 4. Dependencies
Check a new dependency's known vulnerabilities before adding it (see `01-development-workflow.md` §6).

## 5. Credentials
- Passwords MUST use `bcrypt` with cost ≥ 12 (or `argon2id`). Custom SHA loops, PBKDF1, MD5, SHA-1, unsalted or fast digests are banned.
- Tokens, API keys and credentials MUST be compared in constant time (`subtle.ConstantTimeCompare`, `bcrypt.CompareHashAndPassword`).
- Tests of registration, hashing or authentication MUST use real production hashing. Other tests MAY reuse a pre-hashed template made once at production cost; MUST NOT lower the cost or add low-cost hooks to production APIs.
- Enforced by `internal/architecture/crypto_lint_test.go`.

## 6. Text Input Validation
- Gateway string parameters strip CR/LF and legacy `decode_pt` combining marks (`validation.StripLegacyText`) and reject unsafe characters (`validation.CheckText`) before decoding; REST and non-HTTP callers MUST apply `StripLegacyText` at the service boundary (except approved verbatim fields such as login messages, and approved multi-line fields — `NewsArticle.Content` and `PlayerNotification.Body` — which use `validation.ValidateMultiLine` to preserve normalized `\n` while applying the same combining-mark stripping and safety checks). Passwords are exempt from both on every route: they are compared byte for byte and never displayed or stored.
- Legacy prohibited-character sets and named-field whitespace checks MUST come from the `internal/validation` profiles and `validation.IsWhitespace`/`ContainsWhitespace` (Unicode whitespace), chosen at the service boundary so non-HTTP callers get them too. Prohibited-character sets are enforced by `internal/architecture/prohibited_chars_lint_test.go`.
- A persisted field whose whole value is a navigable link target (a URL or in-app path that clients may follow) MUST be validated at the service boundary with `validation.ValidateSafeLink` (root-relative paths and `http`/`https` URLs only); a stricter domain-specific pattern MAY replace it, but local scheme filters MUST NOT be added.
