# Ticket 22 — Final integrated acceptance evidence

**Scope:** Integrated Go application based on
`3d92f848b3d0b0e88c4de1bb21da78e867e75f19` (`go-rewrite/final-verification`,
the shared `go-rewrite/final-verification-integration` tip), plus this review
follow-up: configurable trusted proxy networks, HTTP feature assertions for
trusted/untrusted forwarded headers and route/CSRF isolation, and the earlier
live `/v2/` membership-order assertion. No TLS provisioning or storage-provider
behavior is added to scope.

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
| Complete integrated Go/frontend suites, vet, and suitable race tests | `bun install --frozen-lockfile` succeeded; final `bun run types:check` reported 0 errors/0 warnings; `bun run check` passed formatting, lint, and types; `bun run build` succeeded; `go vet ./...` succeeded with no diagnostics; final `PLAYWRIGHT_EXECUTABLE_PATH=<installed Chromium> go test ./...` passed (`app/tests/feature` in 219.359s); final race suite `PLAYWRIGHT_EXECUTABLE_PATH=<installed Chromium> go test -race ./tests/feature -run 'TestRegistry|TestEmbeddedRegistry|TestConfiguredTrustedProxy|TestBrowserCSRFProtection' -count=1` passed (41.481s). The initial unconfigured full Go run failed because Playwright looked for its absent cached browser, not because of an application assertion; rerunning with the installed executable passed. An initial race run without that environment setting likewise caused the browser journey to fail to launch and exercised a test failure-path buffer race; the configured race rerun passed. |
| Real-browser journeys for the named domains and comparison with intended PHP design/navigation | The passing Playwright suite exercises `ui.ts` for enrollment, login/errors, session behavior, account/group administration, authorization editing/previews, recovery, logout, and Inertia behaviors; `pats-ui.ts` / `pats-protocol.ts` for PAT lifecycle; `repositories.ts` for browsing; and the lifecycle/maintenance scripts. In `ui.ts`, the ordinary-account password journey is explicit at lines 310–323: a wrong current password shows “Unable to change your password.”; the valid current OPAQUE credential shows “Password changed.”; the same browser remains on `/dashboard` as Ordinary User. `maintenance-restart.ts` lines 27–74 drives the actual Chromium maintenance controls: “Block changes,” visible failed/blocked state, upload denial `503`, blocked state after process restart, “Allow changes,” GC, and explicit recovery. A source-level comparison inspected `resources/js/layouts/AppLayout.svelte` and `resources/js/pages/Dashboard.svelte` against `php/resources/js/layouts/dashboard.svelte` and `php/resources/js/pages/dashboard/index.svelte`: both use a centered frame, Registry branding, top navigation, theme support, and account/group administration; Go adds links for repositories, PATs, password, maintenance, anonymous access, and audit. The dashboard content differs (Go greeting/email versus PHP user/group count cards). This is source inspection plus exercised browser flows, not screenshots, pixel parity, or visual equivalence. |
| Login, push/pull, renewal, anonymous access, live authority, scope ceilings, invalid parent states/database failure, and prohibited password/cookie/refresh flows | The passing suite includes `TestEmbeddedRegistryIsServedByCaddyOverHTTPS`, `TestDockerRenewsExpiredPATBearerOverHTTPS`, `TestDockerCanPullAnonymouslyAfterChallengeAndRetry`, `TestAnonymousRegistryClientsReceivePolicyBoundPullAndSeparateCatalogGrants`, `TestRegistryTokenServiceDoesNotAcceptAccountPasswordsOrBrowserCookies`, `TestPausedPATRejectsIssuanceAndOldBearerAfterResume`, `TestExpiredPATCannotIssueRegistryCredentials`, `TestRecoveryInvalidatesPreviouslyIssuedRegistryBearer`, and `TestRegistryTokenExpiryUsesApplicationClockOverHTTPS`. `registry_test.go` checks `offline_token` does not produce `refresh_token` and rejects refresh grants; token tests cover malformed/service/scope and fail-closed authorization database behavior. Real Docker login/push/pull and expired-bearer renewal ran successfully. Direct `ctr` access was attempted and failed with `permission denied` on `/run/containerd/containerd.sock`; independent containerd-client validation is therefore unavailable here, not silently substituted. |
| Applicable OCI/protocol scenarios: multi-platform, catalog policy, mounts, streaming/resumable uploads, redirects/URLs, route and CSRF isolation | Selected application-boundary cases include `TestRegistryPushesProjectDigestTagsAndPlatformRelationships`, anonymous catalog/pull tests, mount exercises, `TestResumableUploadCanContinueAfterProcessInterruption`, `TestCaddyReloadOverlapsGarbageCollectionDrainingAnAdmittedUpload`, and the chunked/reload/resume/large-blob scenario in `TestEmbeddedRegistryIsServedByCaddyOverHTTPS`. The latter asserts the absolute upload `Location` uses the configured public `https://localhost:<port>/v2/` origin, then follows it with PATCH and resumes the upload. Browser redirects are exercised by `ui.ts` enrollment to login, login to dashboard, and the successful password-change journey. `TestBrowserCSRFProtectionDoesNotApplyToRegistryOrTokenRoutes` obtains browser session and XSRF cookies, verifies a cross-site invalid-token POST to `/login/begin` is rejected with `X-CSRF-Error: token-mismatch`, then verifies `/v2/` and `/api/token` requests with those same cookies and invalid token are not CSRF-rejected; the standalone feature app has no registry lease, so `/v2/` returns its expected `503`, while `/api/token` returns its app validation `400`. `TestConfiguredTrustedProxyForwardsExternalRequestDetails` sends `X-Forwarded-For` and `X-Forwarded-Proto` from configured and unconfigured peer IPs and asserts trusted forwarding is used only for the trusted peer. These are selected app-owned scenarios, **not a full OCI conformance run or certification**. No storage-provider redirect-following (including S3) is claimed. |
| Evaluator/real-authorization agreement for user/group order, globs, account/PAT intersection, anonymous discovery, and authority changes | Passing tests include `TestRepositoryGlobPolicyValidationAndPreviewShareTheLiveEvaluator`, `TestAdministratorsCanCreateGroupsOrderMembershipsAndPreviewEffectiveAccess`, `TestGroupPreviewUsesSavedUserRulesBeforeDraftGroupRules`, `TestGroupPreviewDoesNotApplyDraftRulesToUsersOutsideTheGroup`, `TestRestrictedPATsCannotExtendAccountGrantsAndRevocationIsImmediate`, and the registry request/token tests above. `TestEmbeddedRegistryIsServedByCaddyOverHTTPS` now additionally checks that a matching empty grant in the first membership denies an existing bearer and that moving the granting group to first position restores access on the next `/v2/` request. The Chromium `ui.ts` journey edits and previews nested-brace glob rules, user-first and ordered group rules, explicit empty grants, membership reorder/removal, and saved changes; registry protocol tests separately demonstrate anonymous catalog and pull separation and current denial after credential/policy changes. |
| Filesystem serving, authorized management, reconciliation, maintenance; retain supported driver/config checks | Passing evidence includes `TestAuthorizedBrowserCanRemoveTagWithoutDeletingStoredManifest`, `TestBrowserManifestDeletionUsesRegistryServiceAndRemovesItsTag`, `TestBrowserManagementUsesCurrentAuthorityAndMaintenanceAdmission`, `TestRegistryRestartRepairsProjectionAfterSQLFailure`, `TestRegistryStartupRejectsInvalidStorageSettings`, and maintenance/GC tests for retained content, storage failures, writer draining, serialization, and blocked recovery. `TestRegistryProcessReloadAndShutdown` and startup tests cover filesystem serving and configured S3 driver construction/validation. The S3 transfer/GC backend was not exercised, as explicitly excluded. |
| Caddy reloads/contention/admission, failure and interrupted GC, durable restart block, recovery/reconciliation, integrity, health, and secret-free observability | Passing tests include `TestRepeatedCaddyReloadKeepsRegistryHealthyUnderSQLiteContention`, `TestDurableMaintenanceBarrierSurvivesCaddyReloadOverlap`, `TestCaddyReloadOverlapsGarbageCollectionDrainingAnAdmittedUpload`, `TestGarbageCollectionResultFailureStaysBlockedAfterRestart`, `TestPublicFailedMaintenanceRecoverySurvivesProcessRestart`, `TestRegistryRestartRepairsProjectionAfterSQLFailure`, and the named browser maintenance journey above. `README.md` documents `/up` liveness and the unauthenticated `/v2/` challenge. `TestOnlyAdministratorsCanInspectSecretFreeSecurityAuditHistory`, `TestAuditHistoryDoesNotExposeEnrollmentInvitation`, and browser assertions cover secret-free audit/log-visible workflows. The process suite verifies process restart and registry owner lifecycle. |

## Scope boundaries and remaining evidence limits

- No full upstream OCI Distribution conformance run or certification is claimed.
  The table identifies selected application-owned protocol scenarios. Storage
  provider redirect-following is not covered.
- `APP_TRUSTED_PROXIES` configures the Laravel proxy trust list from explicit
  IPs/CIDRs; the feature test verifies trusted and untrusted forwarded scheme/IP
  behavior at the HTTP boundary. This is not deployment proxy provisioning or
  deployed HTTPS verification. `APP_PUBLIC_ORIGIN` remains the configured
  canonical origin used for registry challenges, upload URLs, and Laravel's
  `APP_URL` configuration.
- Direct containerd CLI use is unavailable because the containerd socket denies
  access. Docker Engine 29.10.1 was available and the real-client tests passed.
- S3 object transfer, redirects, and S3 GC are excluded by the ticket's explicit
  scope change; driver registration and supported configuration validation
  remain covered.
- Deployment HTTPS provisioning and deployed transport verification are
  operator responsibilities. HTTPS here is local test transport only.
- `bun install` reported two blocked postinstall scripts, but the frozen install
  completed and all frontend checks/build plus browser journeys passed.
- Review follow-up added app-configurable trusted proxy networks and two public
  HTTP feature tests for forwarded-header trust and route/CSRF isolation. The
  earlier public-protocol membership-order regression assertion was added
  because group ordering had only been compared through evaluator/preview seams;
  the live registry boundary proves deny and allow outcomes for one bearer.
- The repeated explicit group-membership writes in
  `tests/feature/registry_test.go` remain inline: their sequence is the setup
  being asserted (deny, reorder to allow, then independent live reductions).
  Extracting a fixture wrapper would obscure that ordering rather than clarify
  shared behavior.

## Exact verification commands

```sh
bun install --frozen-lockfile
bun run types:check
bun run check
bun run build
go vet ./...
PLAYWRIGHT_EXECUTABLE_PATH=/opt/chromium/chromium_headless_shell-1255/chrome-headless-shell-linux64/chrome-headless-shell go test ./...
go test ./tests/feature -run '^(TestConfiguredTrustedProxyForwardsExternalRequestDetails|TestBrowserCSRFProtectionDoesNotApplyToRegistryOrTokenRoutes)$' -count=1
PLAYWRIGHT_EXECUTABLE_PATH=/opt/chromium/chromium_headless_shell-1255/chrome-headless-shell-linux64/chrome-headless-shell go test -race ./tests/feature -run 'TestRegistry|TestEmbeddedRegistry|TestConfiguredTrustedProxy|TestBrowserCSRFProtection' -count=1
```
