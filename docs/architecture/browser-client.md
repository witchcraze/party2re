# Browser client

This document owns the browser's page structure, its HTML and CSS conventions, and
how the input box turns text into commands. The [browser contract](client-agent-api.md#browser-contract)
owns what the browser may send and when it reads.

The client does not reproduce the original's pages. It keeps what made them a place to
play in: one box that takes both talk and `＠` commands, names that can be pressed to
write a command, and one screen with the people present, the log and the wait for the
next action (`party2/lib/system.cgi` `html`, `member_html`; `html/party.js` `text_set`).
Everything else follows readability and ease of use.

## Play screen

Every scene, battles included, uses the same five regions, in this document order:

| Region | Holds |
| --- | --- |
| Band | Name, job, HP, MP and gold always; other status where it fits, otherwise in the menu |
| Place | The scene's name, its background and everyone present; in battle also HP and states, the field, the wins and the map; at a casino table also cards, moves, the pot and whose move is awaited |
| Log | Talk, command echoes and results, newest at the bottom |
| Commands | The offered command names, and the choices of the current one |
| Box | The input, the send button, the wait gauge and one status line |

- Below 48rem the regions stack and the box stays at the bottom. From 48rem the commands
  stand in a column beside the place and log. From 64rem that column and the figures grow.
- The screen fills the visible height; the log and the choices scroll inside it. Where the
  height is short (an open keyboard, a phone on its side, enlarged text), the log, the
  command names and the box stay, and the place gives way to its title and 更新.
- In a battle on a phone everyone's HP comes first: the place takes the height it needs and
  leaves the newest line and a row of commands.
- The menu in the band holds what is not play: the public pages, automatic
  refresh and access tokens. Logout and rescue stay among the commands, as in the original.
- The original prints its newest line first, directly under its box. Here the box is at the
  bottom, so the newest line is last: in both, the newest line is the one next to the box.

## Commands and the input box

The command names, their choices and the box are one control. Pressing a name writes
`＠name>` and lists its choices; typing narrows the same list. A place opens on the
command it exists for, so a shop shows its goods and the Plaza its destinations. Each
list therefore appears once, and no separate completion menu is needed.

The place's own commands are named first, and one this client does not know counts among them,
so a new command is never lost. After them two names are always in reach: the destinations, all
in one list, and what can be done anywhere, which includes logging out. A command that takes
nothing acts by its name alone. Things sold one by one and in numbers are one table to compare.
What was filled in outlives refreshes and the action wait, until its command succeeds, its
choices change or the player leaves the place.

Text is resolved in the browser, only against the commands and choices the current context
offers, and sends the same structured request as a form. The server parses no command text:
[names become IDs](client-agent-api.md#input-and-execution-boundary) only where a feature already accepts names.

| Text | Effect |
| --- | --- |
| No offered command | Speech, sent verbatim |
| `＠name` | Runs a command without inputs; otherwise lists its choices |
| `＠name>value` | Runs a command with one input |
| `＠name>value rest` | Runs a command with two inputs, such as a whisper; the first is listed or a character name, which cannot contain a space |
| `text＠ささやき>name` | The original's order, accepted where the command takes a text |
| An offered command after other text | Not sent; the status line asks for the command first |
| `＠` and anything unresolved | Not sent; the text stays, with matching candidates and a separate way to send it as speech |

So `こんにちは` sends `place_say` with that `text`, `＠いどう>武器屋` sends `scene_enter` with the
listed row's `destination`, `＠かう>ヒノキの棒` sends `shop_purchase` with that product's
`item_definition_id`, and `＠こうげき>スライムB` sends `run_operation` with the operation and that
foe's `target_id`. Inputs the server fixed are added unchanged.

- `＠` and `@`, `>` and `＞`, and both space widths are equal when resolving. A command is
  known by the name its log echo shows and by its label in either language.
- Two inputs are typed in one order everywhere: what it is about, a number, a player, then words.
  The one thing the server already settled, such as the item to sell, may still be named.
- Text that names an offered command, or is written like one as `＠name>`, is never published as
  speech by mistake: a whisper is not offered during the action wait. The original publishes a
  mistyped command, and a prototype sent a whisper to everyone this way.
- The original runs a command found inside a sentence and logs the whole sentence. One
  request cannot do both, so the sentence is held instead of being split into two.
- Choosing a listed row remembers its value until the text is edited; text added after it may still
  name a longer row. Typed text that fits
  several rows, such as two items of one name, runs nothing and asks to choose a row.
- Commands with more inputs, batches and settings open their form among the choices.
  Secrets are only typed into a form: anything typed after such a command's name is dropped at once.
- During the action wait speech is sent and a command stays in the box.

**Pressing.** A press writes the text and the send button runs it. Commands that only move
or look, such as `＠いどう` and `＠はなす`, run at once. So buying, selling and irreversible
commands always take a second press, and no confirmation dialog is added. A form's own button
is that second press. Pressing someone, also in the log, makes them the target of the command in
the box. Without one it attacks a foe, whispers to a player or talks to the place's character, and
offers what else can be done with them. An optional target is listed after its command is pressed,
which may also be sent without one; if a chosen target is gone after a refresh, the command asks
again instead of going to another. Words already written are never replaced: they become a
whisper to the player pressed. On touch screens a press on a name does not open the keyboard.

**Shared names.** Commands may share a name, as in the original, such as starting a dungeon alone
and opening a dungeon party. They stand under that one short name together, as a phone shows few
names at once, and each is told by its label there. In the box a listed target decides; where it
cannot, the choices offer each by its label. A keeper's special offer, such as the god's hidden wish, goes by its own label beside the
ordinary command. `＠しらべる` examines the place's character or a player depending on
its target, and `＠ほーむ` likewise means one's own home without a target.

One 更新 replaces the separate reload and refresh; it sends `presence_refresh` where that is
offered and only reads otherwise. Entering play is part of signing in and is
not offered while playing.

## Lists and records

The width of the region a list stands in, not of the window, decides how it is drawn: on a PC
the commands' region is as narrow as a phone. The public pages follow the same rules.

- Rows of few short values stay a table at every width.
- Rows with long words or many values become blocks where they do not fit side by side; each
  value then shows its heading.
- Only a table of a dozen values to compare, such as the Monster Book, moves sideways, in its
  own frame. Its names and headings stay and its cut edge is shaded.

The command names and a table's headings stay in sight while a list scrolls. Numbers, prices
and dates are never broken. An empty list says so in the same words everywhere.

## HTML

- One `h1` names the site, one `h2` the page or place, `h3` the parts inside it. Regions are
  landmarks or labelled `section`s.
- Whatever acts is a `button`, whatever navigates is an `a`. Facts are `dl`, comparable rows
  `table`, other repeated things lists. Related inputs share a `fieldset` with a `legend`.
- On the registration and login forms an input's conditions stand before it and its fault after it.
  The first fault takes the focus, and what was entered stays. Only what is missing or too short or
  long is judged in the browser; the server's refusal names the field for the rest.
- Classes carry appearance. IDs serve labels, scripts and tests, never styles.
- The log is the only `role="log"`, and errors of play go to the box's status line. Neither is
  rebuilt on refresh, so unchanged text is not announced again. Another place's log is not
  read out from its start.
- No `style` attributes: the page's resource policy refuses them.

## CSS

Plain CSS in cascade layers: `tokens`, `base`, `parts`, `screen`. Colours, spacing, type sizes
and borders are named once as custom properties in `tokens`; the other layers use only those
names. A `screen` rule places parts and does not restyle them. Sizes are in `rem`, so enlarged
text also moves the breakpoints. No CSS framework or web font: the parts are few, and both
would add downloads and licenses.

The look keeps the original's black ground, navy band and thin light borders, with square
corners. Yellow marks what is focused, chosen, ready to send or needs notice. There is one dark
scheme.

What matters now outweighs what only helps:

- Titles, numbers and the newest log lines are brightest, body text follows, and times, headings of
  values and explanations are softer. A log line of today shows only its time.
- One button on the screen is filled brightest: the box's, once it holds a whole command. Filled
  buttons do what a form or page is for, framed ones are ordinary commands, and softened ones, such
  as 更新 and メニュー, only help. What a player cannot get back alone is framed in red, and the
  line below the box says so before it is sent.
- One's own lines, whispers and the lines of the place's characters differ in the line drawn at
  their start. In a battle's line, damage, recovery, bad and good changes and rewards each have
  a mark and a colour; the marks are not read out, because the words say the same. A kind comes
  only from published fields, never from words, so speech worded like a battle stays plain.

## Images

An image box keeps its size whether its art has loaded, is missing or is a placeholder.
Names, HP and states are always text beside the art, never on it: they stand on a dark ground
above the figure, as the art of a pack cannot promise any contrast. Images have empty alternative
text, because that text already says what they show. Sizes are CSS pixels.

The context names images by asset ID. One list, read once a visit, gives each ID its size class
and version, and the version in an address lets the browser keep that image without asking again.
It is a version of the image, not of the pack, so a changed picture costs one download. Without
the list everything still shows, in its kind's usual size and checked on every load.

A pack may be as dark as the page or as bright as its words, so nothing relies on its colours:
every figure has a thin light rim, and whoever is aimed at is framed instead of filled, which
leaves the place in sight behind them. The top page opens on the square where play begins, and
the one being registered already stands there. It is only a view: without the list its space
stays empty.

Lists and records show the same pictures. An avatar replaces the picture where people meet: in a
place, in battle and among the players online. Rankings, records and the casino show the job or
costume instead, as the original does (`party2/legend.cgi:53`, `party2/lib/casino_highlow.cgi`
`member_html`). A room's marks stand before the words that say the same.

| Kind | Below 64rem | From 64rem | Shape |
| --- | --- | --- | --- |
| Characters, jobs, small monsters | 40 | 48 | Square, feet on the lower edge |
| People at a card table | 26 | 48 | Eight and the moves share a phone |
| Medium monsters | 60 | 72 | Square, feet on the lower edge |
| Large monsters and bosses | 80 | 96 | Square, feet on the lower edge |
| Items, houses | 32 | 32 | Square, centred |
| Marks, medals, room states | 16 | 16 | Square, centred, SVG recommended |
| Character aura | 60 | 72 | Square behind the character, aligned at the feet |
| Curse | Target size | Target size | Square, rear and front layers |
| Backgrounds | Fills the place | Fills the place | From 16:9 to 3:1, cropped to the place, most from the top, ground in the lower 40% |

The original's sizes are doubled for its 20 and 30 pixel art and capped at 80, because four
foes must stand side by side on a phone. Raster art is prepared at four times the smaller
size, and backgrounds about 1536 wide. These are production recommendations.
The [pack contract](../assets/packs.md#image-files) enforces aspect ratios.
In battle a few of each side share one row, players on the left and foes, who face them, on the
right; larger sides take a row each and keep to the same ends. Effects overlay the existing box
without moving neighbours. Battle ailments remain text, as in `party2/lib/_battle.cgi:429–440`.

## Devices and accessibility

- The client works from 320px wide and at 200% zoom without scrolling the page sideways.
- Pressable things are at least 44px in both directions, except links inside text.
- WCAG 2.2 AA is the target. Colour never carries a meaning alone.
- Input text is at least 16px, so phones do not zoom into it. The screen follows the visible
  viewport where a keyboard covers the page instead of resizing it.
- Motion is limited to the gauge and stops under `prefers-reduced-motion`.
- Enter that confirms a Japanese conversion does not send.

Browser tests check sideways overflow and target sizes on representative scenes, and a source
check keeps colours inside `tokens`. Image comparison tests are not used, because font
rendering differs between machines.

## Alternatives rejected

- **The original's page as it was**: its wide rows and single log need a mouse and a wide window.
- **Buttons and forms only**: simplest to build, but it drops the chat that the game is played through.
- **Parsing text on the server**: it would spread name lookup beyond the features that own it.
- **Tabs for log and commands on phones**: the result of a command would be out of sight when it arrives.
