---
name: kickoff
description: Take a Party2re Issue from start to a reviewed pull request, and merge it once approved. Without an Issue number, propose what to do next. Use for "kickoff 123", "start this Issue" or "what should we do next".
---

# Kickoff

Read [AGENTS.md](../../../AGENTS.md) first. It holds the rules; this is the order of work.

## 1. Choose

Without an Issue number, list candidates and wait for the user's choice:

```bash
gh issue list --search "is:open -is:blocked -label:status/needs-spec" --limit 50 --json number,title,labels
```

Propose two or three, faults first, then work that unblocks other work. Give the size and one reason for each.

## 2. Understand

- Read the Issue, its parent and its blockers. Stop if a blocker is open or a decision is missing: offer options with a recommendation.
- Look for open Issues on the same code. Include small ones that share the change; ask before the work grows noticeably.
- Read the code, its callers and its tests. If the Issue is out of date, correct it. If nothing is left to do, show why and propose to close it.

## 3. Change

- Start a branch from an up-to-date `main`. Leave the user's uncommitted work alone.
- Write the change and its tests together, then run the checks that AGENTS.md asks for.
- A fault found on the way gets its own Issue ([issue-create](../issue-create/SKILL.md)). Fix it in the same PR only if it touches the same code.
- Go through every acceptance criterion again before you commit.

## 4. Pull request

- Push, and open the PR with the repository's template.
- Tell the user what changed, what was checked and what was not, and ask for approval to merge. Approval of the plan is not approval of the merge.

## 5. After approval

```bash
gh pr checks <pr> --watch --fail-fast
gh pr merge <pr> --squash --match-head-commit <reviewed-commit> --delete-branch
git checkout main && git pull --ff-only && git fetch --prune
```

Delete the local branch. Confirm that the Issues are closed, correct open Issues that the change made misleading, and report the result.
