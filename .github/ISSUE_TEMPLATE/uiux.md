---
name: UI/UX
about: Report a browser screen that works but is hard to see, understand or use
title: "[UIUX] <Screen>: "
labels: ["UIUX"]
---

<!-- If something cannot be done, or shows wrong information, use the Bug template instead.
     Differences from the original's screens and matters of wording taste are not findings. -->

## Screen and environment

- **Screen and state**: <!-- e.g. battle, 4 foes and 4 allies, during the action wait -->
- **Viewport**: <!-- e.g. 360×800, touch; 1280×800, mouse -->
- **Language**: <!-- ja / en -->
- **Commit**: 
- **Browser**: 
- **Asset pack**: <!-- its name and version, or placeholders only -->

## Steps

<!-- The smallest steps that show the problem. Confirm them twice. Text alone must be enough to repeat them. -->

1. 

## Actual

<!-- What is hard, and for whom. Facts only; put guesses about the cause under Notes. -->

**Measurements**: <!-- Required: e.g. overflow in px, target size, contrast ratio, number of presses or scrolls. -->

**Screenshot**: <!-- Optional. Leave out passwords, tokens and other people's personal data. -->

## Expected

<!-- What the player should be able to see or do. Do not prescribe the implementation. -->

## Basis

<!-- Quote the broken rule of docs/architecture/browser-client.md. Without one, choose the second line and give the reason. -->

- [ ] Breaks a documented rule:
- [ ] Suggestion:

## Affected Components

- **Packages / Modules**: `web/`
- **Other screens with the same cause**: <!-- List them here instead of filing one Issue per screen. -->

## Acceptance criteria

<!-- Observable at the viewports and languages above. -->

- [ ] 

## Tests

<!-- Which browser test should cover it, or why it needs a manual check. -->

## Documentation impact

<!-- Assess under .agents/rules/02-documentation-sync.md. A suggestion that changes a rule updates its owner document in the implementation PR. -->

- [ ] None
- [ ] Update affected explanations/contracts within implementation PR — list documents below

## Relationships & Dependencies

<!-- Search open and closed Issues first. Link natively with `gh issue edit <id> --parent <id>` or `--add-blocked-by <id>`,
     and explain here only why a prerequisite is needed. Add exactly one size label. -->

## Notes

<!-- Possible causes, and what could not be checked. -->
