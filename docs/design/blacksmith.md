# Blacksmith (鍛冶屋): Weapon Seals, Naming, and Dedicated Storage

The Blacksmith (`party2/lib/blacksmith.cgi`) seal catalog, validation, storage rules, and command contracts live in `internal/blacksmith` and [OpenAPI](../api/openapi.json); this document keeps decisions and non-obvious legacy findings.

## 1. Weapon Seals (こくいん)

- A weapon holds one seal. Applying another replaces it and charges the new
  seal's full crystal cost; there is no existing-seal rejection
  (`blacksmith.cgi:110–140`).
- Eligibility comes only from each seal's weapon ID list (`_data.cgi:2209–2223`):
  neither weapon type nor an existing seal adds a rejection.
- Item 257 (水晶の原石) with no seal engraved prints its failure message and is
  not consumed (`_data.cgi:2022`, `home.cgi:288–290`).

## 2. Equipment Naming (なづける)

**Decision (#2060).** Legacy shows the naming prompt for an empty name or the
Perl-false name `0` (`blacksmith.cgi:59,79,99–104`). The Gateway uses scene
observation for that prompt, so there is no reset to the catalog name.

## 3. Dedicated Weapon Storage (専用預かり所)

- Depositing clears `wea_seal` and `wea_name` on the character, matching legacy
  `write_user` cleanup after unequipping (`system.cgi:80–83`); withdrawing
  restores them.
- Withdrawal checks only the main-hand slot and does not reject a full
  inventory (`blacksmith.cgi:192–237`). Withdrawing while a weapon is held is a
  logged reply that changes nothing (`blacksmith.cgi:206–209`).
