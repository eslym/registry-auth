# Issue tracker: GitHub

Use `gh` for issues and specs. Before the first issue creation each session,
verify `gh repo view --json nameWithOwner` returns `eslym/registry-auth`.
If it differs, confirm the destination with the user.

## Issues

- Publish: `gh issue create --title "..." --body-file -` with a heredoc.
- Fetch: `gh issue view <n> --json number,title,body,labels,comments`.
- List: `gh issue list --state open --json number,title,body,labels,comments`.
  Filter with `--label` or change `--state` as needed.
- Label: `gh issue edit <n> --add-label "..."` or `--remove-label "..."`.
- Comment: `gh issue comment <n> --body "..."`.
- Close: post the explanation separately before `gh issue close <n>` so
  it appears even if the issue was already closed.

## Relationships

Use native GitHub sub-issues and dependencies. With gh 2.94+:
- Parent: `gh issue edit <parent> --add-sub-issue <child>`.
- Blocker: `gh issue edit <child> --add-blocked-by <blocker>`.

With older gh, use `gh api --method POST` under `repos/{owner}/{repo}/issues/`:
- `<parent>/sub_issues -F sub_issue_id=<child-db-id>`
- `<child>/dependencies/blocked_by -F issue_id=<blocker-db-id>`

Get numeric database IDs with `gh api repos/{owner}/{repo}/issues/<n> --jq .id`.
If native relationships are unavailable, put `Part of #<parent>` or
`Blocked by: #<n>, #<n>` at the top of the child body.
A ticket is unblocked when all blockers are closed. For native dependencies,
check `gh api repos/{owner}/{repo}/issues/<n> --jq .issue_dependencies_summary.blocked_by`.

## Pull requests

**PRs as a request surface: no.**

Issues and PRs share numbers. For ambiguous references, try `gh pr view <n>`
before `gh issue view <n>`.

## Wayfinding

Use one `wayfinder:map` issue with Notes, Decisions-so-far and Fog.
Link children as sub-issues and label them `wayfinder:<type>` using
research, prototype, grilling or task. If sub-issues are unavailable,
maintain a task list in the map and link each child back to it.

In map order, choose the first open, unassigned child with no open blockers.
Claim it with `gh issue edit <n> --add-assignee @me` as the first write.
Comment with the answer, close the child, then add a summary and link to
Decisions-so-far.
