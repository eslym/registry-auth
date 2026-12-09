# Embedded registry lifecycle and reloads

The embedded registry is owned by the application process and shares its
configured storage namespace across Caddy generations. Reloads within one
process acquire a lease on the same registry owner; only the last lease closes
it. Shutdown closes the Laravel application, stops and joins the application's
periodic browsing reconciliation worker, shuts down the projection event
server, closes the selected storage driver when it implements Go's
`io.Closer`, and closes the application's database pool.

## Upstream shutdown limits

This application uses Distribution v3.1.2's exported `registry/handlers.App`
API. Its `Shutdown` closes the wrapped registry only when that value implements
Distribution's `proxy.Closer`, then cancels the app context. It does not join
Distribution's background health-check or upload-purge goroutines. The
application disables Distribution's upload purger, but cannot claim a general
goroutine-join guarantee for the dependency or for other optional background
components. A registry or storage driver that does not implement `io.Closer`
cannot be explicitly closed by this application. Consequently shutdown has no
uniform bounded-duration guarantee across drivers and dependencies.

Application-owned request admission, reconciliation, and resource cleanup are
coordinated as described above; that is not a promise that every dependency
goroutine has exited or that every storage backend offers close semantics.
Use one application process per storage namespace: reload coordination is
in-process and does not provide shared-storage or multi-instance coordination.

## Reload and resource evidence

`tests/feature/registry_lifecycle_test.go` exercises the running application
process with filesystem storage and SQLite. The sustained contention scenario
uses eight concurrent workers to issue 480 real token requests while Caddy is
reloaded twelve times. It checks that every logical issuance succeeds
(retrying transient interrupted/5xx requests), owner start/stop and initial
reconciliation each occur exactly once, and operational logs contain no PAT
secret. On Linux it samples the process's `/proc` descriptor count and RSS at
the start, after reloads 3/6/9/12, and at the end. Descriptor count after the
first loaded sample must not grow by more than eight; the allowance tolerates
small runtime variation while still detecting sustained descriptor growth.
RSS is reported as a trend, not judged against a fixed threshold because Go
runtime memory retention and allocator behavior are not a stable leak oracle.

One verification run on 2026-12-10 completed all 480 requests across twelve
reloads with zero final failures and a maximum observed issuance latency of
1.24 seconds. Its descriptor samples were 37, 37, 31, and 29, with 28 at the
end; RSS samples were approximately 88,544, 91,680, 92,928, and 92,048 KiB
(79,152 KiB before load and 91,364 KiB at the end). These are observations
from one Linux test runner, not capacity, latency, memory, or shutdown SLAs.

The test measures token issuance and SQLite contention, not blob transfer
throughput, production traffic mixes, long-duration soak behavior, or backend
performance. Process-level owner/reconciliation assertions check application
ownership rather than process-wide goroutine counts, which can include
unrelated runtime and dependency activity. S3 transfer, closure, and GC
behavior are not verified here; those storage-driver behaviors are delegated
to Distribution and excluded from this application's verification scope.

Operators should monitor process memory, open descriptors, health endpoints,
and application logs under their own workload. After an interrupted or
unbounded shutdown, inspect backend-specific cleanup and use a controlled
process restart rather than assuming upstream background work was joined.
