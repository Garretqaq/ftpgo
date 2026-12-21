# Issue tracker: GitHub

Issues and specs for this repo live as GitHub issues. Use the `gh` CLI for all operations.

## Conventions

- **Create an issue**: `gh issue create --title "..." --body "..."`. Use a heredoc for multi-line bodies.
- **Read an issue**: `gh issue view <number> --json number,title,body,labels,comments`.
- **List issues**: `gh issue list --state open --json number,title,body,labels,comments` with appropriate `--label` and `--state` filters.
- **Apply / remove labels**: `gh issue edit <number> --add-label "..."` / `gh issue edit <number> --remove-label "..."`.
- **Comment on an issue**: `gh issue comment <number> --body "..."`.
- **Close**: `gh issue close <number> --comment "..."`.
- **Make an issue a sub-issue**: use GitHub's native sub-issue support when available.

Repository: `Garretqaq/ftpgo`

## Pull requests as a triage surface

**PRs as a request surface: no.**

## Blocking

Use GitHub's native issue dependencies when available. Otherwise record `Blocked by: #<number>` in the issue body.

## When a skill says “publish to the issue tracker”

Create a GitHub issue in `Garretqaq/ftpgo`.
