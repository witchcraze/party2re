# Image packs

Use [manifest.json](manifest.json) at a pinned Party2re commit to plan a pack.
It lists possible images. A pack may supply a single image.
Create original art. Do not use the original game's images, even as references.
Keep prompts, reference material and working files in the production repository.

## Choosing an image

The server looks up each [asset ID](../architecture/content-data.md#appearance-references)
in the administrator's pack order. The first match wins. The standard pack has
no special priority and can be omitted. With no match, including when no pack
is installed, use the project's fallback for that kind. An unknown ID is never
served. Only the server chooses the pack. Players share the same selection.
Pack contents never affect game rules, eligibility or random draws.

## Reading the manifest

In format 1, look up an ID in `images`. Follow its `display` and optional
`boss_display` keys into `displays`. Widths below and from 64rem are CSS pixels.
`fill` covers the scene and `target` follows the affected actor. Use the largest
recommended width and derive height from the ratio.

Use the exact, case-sensitive ID, including leading zeros and suffixes such as
`mon_919_EX_Phantom`. Names help identify the subject and may change. Never
use a name as a key. Store interiors and summoned allies have identities
separate from inventory items, even where their numbers coincide.

One species uses one image. The normal monster size follows the nearest
original size class by longer side (under 25, 25–34, or at least 35 pixels).
Only dimensions informed the classes. Prepare art for the largest use and
scale it down in ordinary encounters when the same species also serves as a
boss. Bosses always use the large box.

The list follows game uses. A missing disguise number still draws the original
substitute (`chr_038` for monsters, `chr_098` for characters) independently of
pack contents. Room status marks have images. Ailments use text. Inventory
items have no individual icons. Original item numbers identify furnishings,
summons or food. Profile aura values 1–8 use `effect_01` through `effect_08`
in profile order, zero means none. The curse uses `effect_901` in front and
`effect_902` behind. Attack animations have no image slot in this contract.

## Image files

All kinds accept PNG (`.png`), JPEG (`.jpg` or `.jpeg`) and static SVG
(`.svg`). Match the extension to the content. Backgrounds are 3:1 and
everything else is square. Choose the resolution and format for your art.
The [browser sizes](../architecture/browser-client.md#images) guide production.
Prefer transparency around characters and SVG for small marks. The checker
does not require particular pixel dimensions or transparency.

For static SVG use the SVG namespace and a four-number, space-separated
`viewBox`. Use groups and basic shapes (`path`, `circle`, `ellipse`, `rect`,
`line`, `polyline`, `polygon`). Use simple geometry, transforms, opacity,
solid named or hex colours and stroke attributes. Export text as paths and
remove editor metadata, links, styles, scripts and animation. Each file,
including `pack.json`, may be up to 16 MiB and each raster up to 16,777,216
pixels to bound decoding costs.

## Making a pack

Put a UTF-8 `pack.json` at the root of a directory. For a minimal example,
add this file as `art/mark.svg` and replace the sample attribution and record
with your own before publishing.

```xml
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="6" fill="#09c"/></svg>
```

```json
{
  "format": 1,
  "id": "river",
  "name": "River marks",
  "version": "1.0.0",
  "units": {
    "blue": {
      "methods": ["draw"],
      "tools": ["text editor"],
      "models": [],
      "creator": "Example Studio",
      "date": "2026-12-01",
      "license": "CC0-1.0",
      "credits": [],
      "sources": [],
      "record": "https://example.org/river/1.0.0/blue"
    }
  },
  "images": {
    "mark_001": {"file": "art/mark.svg", "unit": "blue"}
  }
}
```

All fields shown are required. Use unique keys and no extra fields except
`license_text`. Pack, unit and image IDs start with an ASCII letter or digit
and may also contain underscores and hyphens. Choose a stable pack ID and
a new nonempty version string per release. The integer format versions of
manifest and pack change independently for incompatible revisions.

List every supplied image under its exact ID and reference one unit.
Use relative file paths with forward slashes, no empty, dot or parent
segments, backslashes or colons. Relative symlinks in file or directory
components are allowed if resolution stays inside the pack and ends at a
regular file. Prefer ordinary files for archives that may lose symlinks.
Keep the directory unchanged during checking and use.

Group work with identical production and licensing conditions in a unit.
Split units whenever those conditions differ.

- Combine one or more methods from `draw`, `ai`, `adapt`. Name the creator,
  creation date (`YYYY-MM-DD`), at least one tool and all models. AI requires
  a model. Use empty arrays where no models, credits or sources apply.
- Give the SPDX license ID or a `LicenseRef-` name with the complete terms in
  the unit's `license_text` string. Include each required credit verbatim.
  People must verify the identifier, terms and rights to use and redistribute.
  The checker only checks that the license and any required text are present.
- For every source give a reference and its conditions, for example
  `{"ref":"blue","terms":"CC0-1.0"}`. Reference a unit ID or identify the
  material and its revision. Adaptations require at least one source.
  `record` is an HTTPS link to the detailed production record, including
  originals, prompts and references where applicable. The checker never fetches it.

## Building from pictures as they were made

A repository that collects pictures can keep them unprocessed, one per asset
ID, and leave the finishing to this command. `OUT` must not exist, and its
parent must.

```sh
go run ./scripts/assets build SOURCE OUT
```

`SOURCE` holds:

- `source.json`: the pack's `id`, `name` and `version`, the HTTPS address of
  this version's records folder with a trailing slash as `records`, and the
  folder of custom licence texts, relative to `SOURCE`, as `licenses`.
- `images/<asset ID>.<jpg, jpeg, png or svg>`: exactly one picture per ID.
- `records/*.md`: how the pictures were made. The first `json` code block of
  a record becomes a unit. It has the unit's fields except `record` and
  `license_text`, which the command fills in, and `images`, the IDs made
  that way. A `LicenseRef-X` needs `X`'s terms in `LicenseRef-X.txt`. A
  record without such a block is for readers only.

Draw a subject alone and whole, clear of every edge, on a transparent ground
or on one flat colour: magenta `#FF00FF`, or green `#00FF00` for a pink or
purple subject. The command removes the ground, stands the subject on the
lower edge of a square and scales it down to the recommended width. It cuts a
scene to 3:1, four fifths of the cut from the top, so keep what matters
between 35 and 90 percent of a 16:9 picture's height. It never enlarges a
picture and takes SVG as it is. The result has passed the check below. On any
fault it names the picture or record and writes nothing.

## Checking and releasing

In `witchcraze/party2re_image` CI, check out `witchcraze/party2re` at the
same commit used for the manifest into `party2re/` and install the Go version
from its `go.mod`. The build command also makes this check. For a directory
assembled in another way, here at `dist/river/`, run

```sh
pack="$PWD/dist/river"
cd party2re
go run ./scripts/assets check "$pack"
```

Require exit status zero before publishing the versioned directory. Unknown
IDs warn on stderr and skip only the ratio check. This lets newer packs work
with older servers. Review the images and attribution before release. The
operator or image build obtains the directory before startup.

Party2re maintainers regenerate the list from the repository root with
`go run ./scripts/assets generate` and verify it with
`go test -count=1 ./scripts/assets ./internal/assets`.
