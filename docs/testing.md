# Testing

## Approved boundaries

These boundaries are already approved for ordinary development; reusing them
does not require a new testing-seam decision.

- HTTP feature tests through application routing, with real SQLite persistence
  and framework subsystem fakes where appropriate.
- Running-process HTTP registry requests with real filesystem content storage.
- Real-browser journeys for visible controls, navigation, forms, and errors.
- Policy-evaluator vectors and cross-language OPAQUE protocol checks.
- Process scenarios for Caddy reloads, local commands, interruption, and recovery.
- Direct job, listener, and scheduled-logic tests at their public application interfaces.

Test application grants, denials, credential lifecycle, visible state, content
integrity, and recovery. Schema layout, private helper decomposition, and
dependency internals are not application contracts. Failure injection may
simulate database/storage errors without replacing real-boundary evidence.

Concurrency tests use realistic concurrent requests and outcome-independent
safety assertions. Coordinate observable admission where needed, clean up
streams and workers on failure, and state which interleavings are not forced.
Production synchronization hooks solely for exhaustive transaction ordering are
not required.

## Prepare a checkout

Run from the repository root:

```sh
bun install --frozen-lockfile
bun run build
```

The Go feature suite includes browser tests and renders production frontend
assets. Rebuild after relevant frontend changes; absent or stale assets are
not a product assertion failure.

Install the browser expected by the pinned Playwright version, or supply
`PLAYWRIGHT_EXECUTABLE_PATH` as an environment override pointing to an actual
executable. Keep machine-specific browser paths in the runner environment,
not application tests. Browser availability is required for browser coverage;
a launch failure is not a passing or silently skipped journey.

## Verification

During implementation, run affected tests. After a fix, rerun the failed tests
and others affected by it. Before merging runtime changes, verify the final
integrated state:

```sh
bun run types:check
bun run check
bun run build
go vet ./...
go test ./...
go test -race ./tests/feature -run 'TestRegistry|TestEmbeddedRegistry|TestConfiguredTrustedProxy|TestBrowserCSRFProtection' -count=1
```

Add affected authentication, policy, or other concurrency cases to the race
selection when the change touches them. A focused selection is not a claim of
full race-suite coverage. Documentation-only changes without runtime impact
need link/content checks rather than runtime suites.

Give final verification one owner. Record the tested commit or tree, commands,
relevant environment, results, and explicit skips. Reuse passing results while
code and relevant environment remain unchanged, including an identical-tree
fast-forward. Runs against earlier snapshots do not certify subsequent edits.

Use explicit test deadlines and retain output/goroutine dumps on timeout.
Distinguish a command runner terminating a run from a test deadline or deadlock;
investigate before changing limits. Cancelled or timed-out runs are not passes.

## Required and optional evidence

Mandatory application coverage includes protocol authentication and live
authorization, browser workflows, route/CSRF isolation, external URL/proxy
handling, filesystem content management, reconciliation, maintenance, and
Caddy lifecycle behavior appropriate to the change.

Cover validation failures, unauthenticated/unauthorized requests, ownership,
and successful mutations at changed endpoints. Credential and policy changes
also need lifecycle and fail-closed regressions, including concurrency where
relevant.

Real-client checks supplement the mandatory registry protocol tests. They use
the first responsive client on `PATH`: Docker, Podman, nerdctl (containerd),
WSLC (`wslc.exe`), or Apple Container (`container`). Run with `-v -count=1` to
see which client ran. A failed login or image transfer fails the test. If no
client is available, only the optional checks skip, with reasons.

Apple Container uses HTTP on loopback for the renewal and anonymous pull
checks because the HTTPS fixture uses a temporary CA. The embedded Caddy
HTTPS checks still run; only the optional HTTPS client round trip skips.

Filesystem tests verify application-owned serving and maintenance wiring.
Startup checks verify supported filesystem/S3 driver registration and
configuration. Distribution owns S3 backend transfer, provider compatibility,
redirect-following, and GC behavior; an S3 integration environment is not an
application acceptance prerequisite.

Operators own deployment HTTPS provisioning, certificates, TLS termination,
and deployed transport verification. Local test HTTPS is useful transport,
not proof of deployed TLS. Application URL/proxy behavior and secure
credential/session handling remain required.

The [port acceptance report](verification/ticket-22-final-acceptance.md)
preserves dated evidence and exclusions, not current results or a claim of
full upstream OCI conformance.
