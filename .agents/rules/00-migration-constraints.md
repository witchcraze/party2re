---
name: Migration and Clean-Room Constraints
description: Absolute constraints for transitioning from the original Party2 implementation.
---

# Migration Constraints (Version 1.0 Temporary Phase)

This project is currently rebuilding Party2 toward Version 1.0. These are transition requirements and must not be mistaken for permanent product architecture.

## 1. Clean-room reconstruction

- Do not copy, port, translate, or mechanically rewrite legacy Perl code.
- Non-prose game data (map layouts, numeric parameters, tables) MAY be transcribed into native data formats.
- Write original dialogue, messages, descriptions and narration based on what players need to know. Do not copy or lightly reword legacy prose, including text embedded in data.
- Authors MUST read the [writing guide](../../docs/design/japanese-game-prose.md) before drafting or editing Japanese game prose and cite the relevant section in the PR with one example of how the change fits its speaker or purpose.
- Do not preserve the old implementation's architecture merely for compatibility.
- Reconstruct from the domain model, behavioral requirements and permitted game data only.
- During reconstruction, the original project's observable behavior is authoritative for game specifications. Current Go code, tests, and documentation MUST NOT be used to justify a conflicting game rule.
- When legacy behavior, the written specification, and the Go implementation differ, MUST record the legacy reference, the intended rule, and the implementation gap separately. Only an explicitly approved change may supersede the legacy behavior.

## 2. Handling Ambiguity

- **Do not invent behavior silently:** When investigating the old implementation, if the intended behavior is unclear, undocumented, or if conflicting evidence exists, do not silently guess or invent the behavior. Record the ambiguity and create an Issue, request a decision from the user, or implement a safe placeholder while raising the question.

## 3. Asset and Intellectual Property Rules

- Legacy Perl code is not reused.
- Existing Party2 images, visual assets, and sounds are not reused.
- **Copyrighted / Distinctive Names:** Asset names or job/skill names that contain distinctive proper names or other terms strongly associated with a specific game (e.g., Final Fantasy, Dragon Quest) are **not reused**. Such names must be replaced with generic terminology (e.g., replace "赤魔道士" with generic terms).

## 4. Legacy CGI `@actions` Array & Subroutine Reconciliation
To prevent unintended feature dropouts during clean-room migration:
- **Extract Action Dispatch Tables**: When analyzing legacy CGI scripts, extract all elements of `@actions`, `$actions{...}` dispatch tables, and action branches (`if ($in{action} eq '...')`).
- **1:1 Mapping Verification**: Create an explicit 1:1 reconciliation mapping table between legacy actions and proposed/implemented Go domain methods & HTTP endpoints.
- **Explicit Rationale for Omitted/Superseded Actions**: If a legacy action is intentionally omitted, superseded (e.g. replaced by modern session auth / REST conventions), or postponed, explicitly record the reason in the PR or Issue (e.g., `Superseded by session middleware`, `Postponed to Issue #<number>`).

## 5. Phase Boundary

The desired transition is:
`Reference Party2` -> `Version 1.0 reconstruction` -> `Stable OSS foundation` -> `Normal feature development`

After Version 1.0, historical implementation details should no longer drive ordinary development decisions, and this rule file may be safely removed.
