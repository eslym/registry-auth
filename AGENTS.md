# Registry application

This Git repository is the application root. Run commands and resolve project
paths from the current checkout, including in worktrees. Development does not
require the parent workspace, the former PHP project, or the retired local tracker.

## Project guidance

- Domain changes: read [GLOSSARY.md](GLOSSARY.md), [architecture](docs/architecture.md), and relevant ADRs under `docs/adr/`. Surface proposed conflicts before changing accepted decisions.
- Application implementation and review: follow [CODING-STANDARDS.md](CODING-STANDARDS.md).
- Framework APIs: load `writing-laravel-go-apps` and the relevant subsystem skill below; consult the installed version's documentation before choosing custom infrastructure.
- Tests and verification: follow [docs/testing.md](docs/testing.md), including its approved seams, browser prerequisites, optional-client scope, and final-state checks.
- Operator procedures: use [deployment and recovery](docs/operations/deployment-and-recovery.md).

## Branches and worktrees

- Base feature branches on `go-rewrite/main`, name them `go-rewrite/<name>`, and format commits as `<tag>: <message>`. After completing an authorized merge, leave `go-rewrite/main` checked out.
- Give delegated agents their own absolute checkout path; project documents resolve within that checkout.
- Keep implementation edits in the assigned worktree. Investigate unexpected changes before attributing ownership or altering them.

## Skills

Load the relevant skill under `.agents/skills/` when working on these areas:

- `writing-laravel-go-apps` — Locating version-matched framework docs, application structure, resource handlers, action functions, and Go style.
- `database-and-models` — Models, queries, relationships, forward-only migrations, schema builder, and factories.
- `validation-and-input` — Typed request bodies (`r.Validate`), query structs (`r.Query`), `validation.For` rules, and custom rules.
- `auth-and-authorization` — Session/request authentication, `models.CurrentUser`, `auth.Ability` policies, and permission checks.
- `queues-and-workflows` — Queued jobs, durable workflows, events, listeners, and scheduled tasks.
- `testing-laravel-go-apps` — Writing feature tests, database/factory/seeder setup, faking subsystems, and testing jobs and scheduled code directly.
- `inertia-frontend` — Building Inertia v3 + Svelte + TypeScript pages, forms, shared props, and Vite Plus assets.
- `upgrading-laravel-go` — Upgrading `go.laravel.com` to the latest release and applying applicable changes from the bundled `docs/upgrade.md`.

## Agent skills

### Issue tracker

Track issues and specs in GitHub Issues for `eslym/registry-auth`. See `docs/agents/issue-tracker.md`.

### Triage labels

Use the five default triage labels. See `docs/agents/triage-labels.md`.

### Domain docs

This is a single-context repo with a root glossary and shared ADRs. See `docs/agents/domain.md`.
