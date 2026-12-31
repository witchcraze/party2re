---
name: issue-create
description: Write, split or update Party2re GitHub Issues with the repository's templates, labels and native links. Use when asked to file, draft, split or correct an Issue.
---

# Create an Issue

Read [AGENTS.md](../../../AGENTS.md) first. It holds the rules for titles, sizes and links.

1. **Search** open and closed Issues by domain and code target. Update an open one that covers the same problem instead of filing another.
2. **Set the scope.** One Issue is one goal that can be reviewed by itself. If the request holds several, split it: a parent for the common goal, and children in the order of work. Check in the code that what the Issue builds on exists.
3. **Write** with the matching file in `.github/ISSUE_TEMPLATE/`, so that a reader without this conversation can do the work: the observable problem or goal, evidence from the code, what is out of scope, and criteria that can be tested. For a changed game rule, give the present rule, the wanted rule and the reason. If a decision is missing, list the options and add `status/needs-spec`.
4. **Register**, unless only a draft was asked for. Write each body to a file first:

   ```bash
   gh issue create --title "[<Type>] <Domain>: <what>" --label <type>,size/<size> --body-file <file>
   gh issue edit <parent> --add-sub-issue <child>
   gh issue edit <issue> --add-blocked-by <blocker>
   ```

   To change an existing Issue, fetch its body again right before editing and keep what still holds.
5. **Read it back** and report the links, titles, sizes and relations.
