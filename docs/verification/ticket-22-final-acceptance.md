# Ticket 22 — Final integrated acceptance evidence

**Scope:** Integrated Go application based on
`3d92f848b3d0b0e88c4de1bb21da78e867e75f19` (`go-rewrite/final-verification`,
the shared `go-rewrite/final-verification-integration` tip), plus a test-only
addition to `tests/feature/registry_test.go` proving ordered group precedence
against an already-issued bearer through `/v2/`. The full suite was rerun after
that addition. This report is documentation-only.

**Environment:** Linux amd64; Go 1.27.0; Bun 1.4.5; Docker Engine client/server
29.10.1; containerd 2.4.2; Chromium headless shell at
`/opt/chromium/chromium_headless_shell-1255/chrome-headless-shell-linux64/chrome-headless-shell`.
The feature suite uses real SQLite, filesystem storage, and local test HTTPS.

## Requirement-to-evidence matrix

The ticket asks for evidence against its seven unchecked acceptance bullets;
this section maps each one to observed test or command results, rather than
inferring coverage from earlier ticket status.

| Ticket 22 requirement | Evidence and outcome |
| --- | --- |
| Complete integrated Go/frontend suites, vet, and suitable race tests | `bun install --frozen-lockfile` succeeded; `bun run types:check` reported 0 errors/0 warnings; `bun run check` passed formatting, lint, and types; `bun run build` succeeded; final `go vet ./...` succeeded with no diagnostics; final `PLAYWRIGHT_EXECUTABLE_PATH=<installed Chromium> go test ./...` passed (`app/tests/feature` in 215.623s); the documented race suite `PLAYWRIGHT_EXECUTABLE_PATH=<installed Chromium> go test -race ./tests/feature -run 'TestRegistry|TestEmbeddedRegistry' -count=1` passed (37.685s). The initial unconfigured full Go run failed because Playwright looked for its absent cached browser, not because of an application assertion; rerunning with the installed executable passed. An initial race run without that environment setting likewise caused the browser journey to fail to launch and exercised a test failure-path buffer race; the configured race rerun passed. |
| Real-browser journeys for the named domains and comparison with intended PHP design/navigation | The full passing Go suite launches Playwright/Chromium journeys from `tests/browser/`: `ui.ts` covers enrollment, login/errors, session behavior, account administration, anonymous policy, ordered rule/glob previews, group membership/rule order and precedence, content policy isolation, audit, recovery, logout, and Inertia behaviors; `pats-ui.ts` and `pats-protocol.ts` cover PAT expiry, one-time secret display, ownership, restrictions, pause/resume, fresh OPAQUE proof, credential change, and audit; `repositories.ts` covers browsing; `enrollment-expiry.ts`, `enrollment-race.ts`, `local-recovery.ts`, `maintenance-restart.ts`, and `maintenance-reload-gc.ts` cover lifecycle and recovery journeys. The bounded delegated Svelte/PHP-reference review found no objectively broken journey and made no edits. This is browser evidence for those exercised workflows, not a pixel-perfect parity claim. |
| Login, push/pull, renewal, anonymous access, live authority, scope ceilings, invalid parent states/database failure, and prohibited password/cookie/refresh flows | The passing suite includes `TestEmbeddedRegistryIsServedByCaddyOverHTTPS`, `TestDockerRenewsExpiredPATBearerOverHTTPS`, `TestDockerCanPullAnonymouslyAfterChallengeAndRetry`, `TestAnonymousRegistryClientsReceivePolicyBoundPullAndSeparateCatalogGrants`, `TestRegistryTokenServiceDoesNotAcceptAccountPasswordsOrBrowserCookies`, `TestPausedPATRejectsIssuanceAndOldBearerAfterResume`, `TestExpiredPATCannotIssueRegistryCredentials`, `TestRecoveryInvalidatesPreviouslyIssuedRegistryBearer`, and `TestRegistryTokenExpiryUsesApplicationClockOverHTTPS`. `registry_test.go` checks `offline_token` does not produce `refresh_token` and rejects refresh grants; token tests cover malformed/service/scope and fail-closed authorization database behavior. Real Docker login/push/pull and expired-bearer renewal ran successfully. Direct `ctr` access was attempted and failed with `permission denied` on `/run/containerd/containerd.sock`; independent containerd-client validation is therefore unavailable here, not silently substituted. |
| Applicable OCI/protocol scenarios: multi-platform, catalog policy, mounts, streaming/resumable uploads, redirects/URLs, route and CSRF isolation | Passing application-boundary coverage includes `TestRegistryPushesProjectDigestTagsAndPlatformRelationships`, anonymous catalog/pull tests, `TestGarbageCollectionPreservesReachableAndConservativelyRetainedContent` and mount exercises, `TestResumableUploadCanContinueAfterProcessInterruption`, `TestCaddyReloadOverlapsGarbageCollectionDrainingAnAdmittedUpload`, and the registry streaming scenario in `registry_test.go` (open chunked PATCH, reload during transfer, resume range, final digest, byte-exact large blob read). That scenario asserts absolute upload `Location` URLs use the configured external `https://localhost:<port>/v2/` origin. Route/CSRF separation is checked by registry/token boundary tests and the browser UI; registry requests do not acquire browser cookies, and `/api/token` is distinct from the session/CSRF flow. These are selected application protocol/conformance scenarios, **not execution or certification by the upstream OCI Distribution conformance suite**; no such external suite is configured in this repository. No S3 redirects are tested because S3 backend verification was explicitly dropped. |
| Evaluator/real-authorization agreement for user/group order, globs, account/PAT intersection, anonymous discovery, and authority changes | Passing tests include `TestRepositoryGlobPolicyValidationAndPreviewShareTheLiveEvaluator`, `TestAdministratorsCanCreateGroupsOrderMembershipsAndPreviewEffectiveAccess`, `TestGroupPreviewUsesSavedUserRulesBeforeDraftGroupRules`, `TestGroupPreviewDoesNotApplyDraftRulesToUsersOutsideTheGroup`, `TestRestrictedPATsCannotExtendAccountGrantsAndRevocationIsImmediate`, and the registry request/token tests above. `TestEmbeddedRegistryIsServedByCaddyOverHTTPS` now additionally checks that a matching empty grant in the first membership denies an existing bearer and that moving the granting group to first position restores access on the next `/v2/` request. The Chromium `ui.ts` journey edits and previews nested-brace glob rules, user-first and ordered group rules, explicit empty grants, membership reorder/removal, and saved changes; registry protocol tests separately demonstrate anonymous catalog and pull separation and current denial after credential/policy changes. |
| Filesystem serving, authorized management, reconciliation, maintenance; retain supported driver/config checks | Passing evidence includes `TestAuthorizedBrowserCanRemoveTagWithoutDeletingStoredManifest`, `TestBrowserManifestDeletionUsesRegistryServiceAndRemovesItsTag`, `TestBrowserManagementUsesCurrentAuthorityAndMaintenanceAdmission`, `TestRegistryRestartRepairsProjectionAfterSQLFailure`, `TestRegistryStartupRejectsInvalidStorageSettings`, and maintenance/GC tests for retained content, storage failures, writer draining, serialization, and blocked recovery. `TestRegistryProcessReloadAndShutdown` and startup tests cover filesystem serving and configured S3 driver construction/validation. The S3 transfer/GC backend was not exercised, as explicitly excluded. |
| Caddy reloads/contention/admission, failure and interrupted GC, durable restart block, recovery/reconciliation, integrity, health, and secret-free observability | Passing tests include `TestRepeatedCaddyReloadKeepsRegistryHealthyUnderSQLiteContention`, `TestDurableMaintenanceBarrierSurvivesCaddyReloadOverlap`, `TestCaddyReloadOverlapsGarbageCollectionDrainingAnAdmittedUpload`, `TestGarbageCollectionResultFailureStaysBlockedAfterRestart`, `TestPublicFailedMaintenanceRecoverySurvivesProcessRestart`, `TestRegistryRestartRepairsProjectionAfterSQLFailure`, and the browser maintenance/restart scripts. `README.md` documents `/up` liveness and the unauthenticated `/v2/` challenge. `TestOnlyAdministratorsCanInspectSecretFreeSecurityAuditHistory`, `TestAuditHistoryDoesNotExposeEnrollmentInvitation`, and browser assertions cover secret-free audit/log-visible workflows. The process suite verifies process restart and registry owner lifecycle. |

## Scope boundaries and remaining evidence limits

- No full upstream OCI Distribution conformance run or certification is claimed.
  The table identifies the application-owned protocol scenarios exercised by
  this integrated suite. Actual redirect-following for storage-provider download
  redirects and deployment behind an additional reverse proxy/forwarded-header
  configuration remain unproven, as also noted in `README.md`.
- Direct containerd CLI use is unavailable because the containerd socket denies
  access. Docker Engine 29.10.1 was available and the real-client tests passed.
- S3 object transfer, redirects, and S3 GC are excluded by the ticket's explicit
  scope change; driver registration and supported configuration validation
  remain covered.
- Deployment HTTPS provisioning and deployed transport verification are
  operator responsibilities. HTTPS here is local test transport only.
- `bun install` reported two blocked postinstall scripts, but the frozen install
  completed and all frontend checks/build plus browser journeys passed.
- No production changes were needed. One public-protocol regression assertion was
  added because group ordering had only been compared through evaluator/preview
  seams; the live registry request boundary now proves deny and allow outcomes
  against the same ordered memberships.

## Exact verification commands

```sh
bun install --frozen-lockfile
bun run types:check
bun run check
bun run build
go vet ./...
PLAYWRIGHT_EXECUTABLE_PATH=/opt/chromium/chromium_headless_shell-1255/chrome-headless-shell-linux64/chrome-headless-shell go test ./...
PLAYWRIGHT_EXECUTABLE_PATH=/opt/chromium/chromium_headless_shell-1255/chrome-headless-shell-linux64/chrome-headless-shell go test -race ./tests/feature -run 'TestRegistry|TestEmbeddedRegistry' -count=1
```
