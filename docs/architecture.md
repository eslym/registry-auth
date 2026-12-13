# Architecture

This repository is the application root and contains its development guidance,
domain vocabulary, and architectural decisions. Current contracts and tests are
authoritative; the former PHP application and completed port investigation are
historical references, not prerequisites for development or compatibility.

## Decisions

- [0001: Database-backed opaque registry access tokens](adr/0001-database-backed-registry-access-tokens.md):
  compact bearers with live authority checks instead of self-contained JWTs.
- [0002: Embedded registry with one owner](adr/0002-embedded-registry-single-owner.md):
  Laravel dispatch, one process per storage namespace, and shared Caddy reload ownership.
- [0003: OPAQUE with Laravel browser authentication](adr/0003-opaque-laravel-browser-authentication.md):
  protocol verification without a second session system.
- [0004: Ordered, bounded CEL authorization](adr/0004-ordered-bounded-cel-authorization.md):
  explicit precedence, restricted delegation, and fail-closed evaluation.
- [0005: Authoritative registry storage and coordinated maintenance](adr/0005-storage-authority-coordinated-maintenance.md):
  a rebuildable SQL projection and conservative built-in garbage collection.

## Application boundaries

Caddy serves one Laravel application. Laravel routes `/v2/` to embedded
Distribution, `/api/token` to the PAT-backed token handler, and browser routes
to session-authenticated handlers. Registry and token routes remain outside
browser session/CSRF middleware; request bodies stream to Distribution.

SQLite on local persistent storage holds application state without Redis.
Registry content lives separately in Distribution's filesystem or S3 backend.
Object storage support does not imply multi-process coordination.

Web sessions, PATs, and registry access tokens are distinct credentials; use
the [glossary](../GLOSSARY.md) when naming them. Browser authentication uses
OPAQUE and Laravel sessions. Registry clients exchange PAT credentials for
short-lived opaque bearers, not account passwords or refresh tokens.

Security audit events record actors, targets, times, and outcomes for sensitive
account, policy, credential, maintenance, and content-management operations.
Actions dispatch typed events for successes, rejections, and failures. Audit
listeners run at dispatch so a failed audit insert can roll back the database
mutation. Rejections that must survive rollback are dispatched outside the
failed transaction.

Known users and groups use nullable polymorphic actor and target references.
Literal fields hold non-model identities and resources such as repository tags.
Audit history displays current emails and group names, falling back to the ID
after deletion. The upgrade converts older numeric references by event type
and preserves historical email strings because an address can be reassigned.
Audit and operational logs exclude passwords, reusable tokens, private
invitation material, and OPAQUE authentication secrets.

The frontend uses Svelte, shadcn-svelte, and the official Inertia adapter.
Server-side rendering and legacy custom-adapter compatibility are outside the
current scope.

## Working references

- [Authorization rules](authorization-rules.md): CEL variables, ordering, glob grammar, and budgets.
- [Testing](testing.md): approved boundaries, prerequisites, and verification scope.
- [Deployment and recovery](operations/deployment-and-recovery.md): configuration, persistence, backups, and recovery.
- [Registry lifecycle](operations/registry-lifecycle.md): reload ownership and upstream shutdown limits.
- [Local Caddy lifecycle patch](../caddy/README.md): the narrow integration seam and removal condition.

The [final port acceptance report](verification/ticket-22-final-acceptance.md)
records a dated verification run, not a continuously current test result.
Research under `docs/research/` preserves the reasoning behind decisions and
does not define new acceptance gates.
