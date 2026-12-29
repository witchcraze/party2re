# Required Images

See the [pack contract](packs.md) for production requirements and the
[manifest](manifest.json) for image IDs. The following development
placeholders were created in this repository without legacy artwork.
Retain their references or supply aliases until replacements are in use.
The character placeholder is opaque even though its brief requests transparency.

## Placeholder inventory

### IMG-001: Player Character — Idle

- Type: Character
- File: `assets/images/placeholders/character/character-default.svg`
- Placeholder: `character-default`
- Used by: Character component
- Purpose: Main player character displayed in the default/idle state
- Description:
  - A single player character standing in an idle pose.
  - Transparent background.
  - The character should remain recognizable at the typical display size.
- Size: 128 × 128 px
- Notes:
  - No image from the original implementation was reused.
  - Use `character-default` until the final image is available.

### IMG-002: Battle — Generic Encounter

- Type: Battle
- File: `assets/images/placeholders/battle/battle-default.svg`
- Placeholder: `battle-default`
- Used by: Battle and Adventure presentation
- Purpose: Temporary illustration for a battle encounter.
- Size: 256 × 128 px
- Visual brief: Two neutral geometric combatants facing one another.
- Provenance: Created in this repository for development use; no third-party
  source or legacy asset was used.
- License status: Project-created placeholder; not a final asset.

### IMG-003: Adventure — Generic Route

- Type: Adventure
- File: `assets/images/placeholders/adventure/adventure-default.svg`
- Placeholder: `adventure-default`
- Used by: Adventure presentation
- Purpose: Temporary illustration for an adventure route (adventures resolve immediately).
- Size: 256 × 128 px
- Visual brief: Neutral mountain route beneath a moon.
- Provenance: Created in this repository for development use; no third-party
  source or legacy asset was used.
- License status: Project-created placeholder; not a final asset.

### IMG-004: Job — Generic Emblem

- Type: Job
- File: `assets/images/placeholders/job/job-default.svg`
- Placeholder: `job-default`
- Used by: Job presentation
- Purpose: Temporary icon shared by jobs until individual artwork exists.
- Size: 96 × 96 px
- Visual brief: Neutral star emblem with no character or franchise reference.
- Provenance: Created in this repository for development use; no third-party
  source or legacy asset was used.
- License status: Project-created placeholder; not a final asset.

### IMG-005: Battle — Temporary Transformation Appearances

- Status: Placeholder available; **artwork will be replaced** during future image implementation.
- Type: Character / Monster
- Files: `assets/images/placeholders/battle/forms.svg` (128×128 sheet, four 64×64 views),
  `monster-default.svg`, `frog.svg` and `snowman.svg` (64×64 each) in the same directory.
- Used by: Explicit Battle transformation appearance references; client integration remains pending.
- Purpose: Distinguish mechanical/winged forms by requesting-player gender,
  show the frog and snow forms that skills write onto a target, and provide a
  missing-monster appearance fallback. These shapes and colors are
  development aids, not approved final character designs.
- Format: SVG; transparent backgrounds.
- Provenance: Newly authored geometric drawings in this repository; no legacy
  artwork, third-party source or generated bitmap was reused.
- License status: Project-created placeholders, not final assets.
- Replacement contract: Saved `Icon` values are appearance identity references,
  not resolved display URLs. Preserve the `mechanical-m`, `mechanical-f`,
  `winged-m`, `winged-f` fragments, the three snow-form fragments `1`–`3` and
  existing references, or provide resolver
  aliases when replacing the art. Changing an illustration must not change
  job79's appearance-dependent callback or invalidate saved runs.

### IMG-006: Job — Temporary Gender-Specific Appearances

- Status: Placeholder available; **artwork will be replaced** during future image implementation.
- Type: Character
- Files: `assets/images/placeholders/job/appearance.svg` (128×64 sheet, two 64×64 views).
- Used by: Home item 058 appearance (`job_8_m` / `job_8_f`; legacy `job/8_<sex>.gif`).
- Purpose: Distinguish the male and female job-08 appearance
  until individual job art exists; IMG-004 stays the gender-neutral job emblem.
- Format: SVG; transparent background.
- Provenance: Newly authored geometric drawing in this repository; no legacy
  artwork, third-party source or generated bitmap was reused.
- License status: Project-created placeholder, not a final asset.

### IMG-007: Guild medals

The SVGs in `assets/images/placeholders/guild/` are original project-created placeholders. Preserve their stored icon references or provide aliases in the replacement asset resolver.
