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
uses eight concurrent workers that keep issuing real token requests until all
twelve Caddy reloads complete, subject to a 45-second context deadline. For
each reload, the test waits without a sleep-based timing assumption until an
issuance is in flight, then records in-flight work at the reload boundary,
issuance starts and successful completions while the reload command is active,
and phase requests still in flight when it returns. Every reload must observe
at least one issuance start during the actual reload command and either a
successful completion during that command or a phase request still in flight
at return; at least one request started in each reload phase must eventually
succeed. Retries are capped, failure detail output is bounded, and workers are
cancelled and joined on every exit path. The test also checks that every
logical issuance attempted by the workers succeeds, owner start/stop and
initial reconciliation each occur exactly once, and operational logs contain
no PAT secret.

On Linux it samples the process's `/proc` descriptor count and RSS at the
start, after reloads 3/6/9/12, and at the end. Descriptor count after the first
loaded sample must not grow by more than eight; the allowance tolerates small
runtime variation while still detecting sustained descriptor growth. RSS is
reported as a trend, not judged against a fixed threshold because Go runtime
memory retention and allocator behavior are not a stable leak oracle.

One verification run on 2026-12-10 completed 485 token issuances with zero
final failures and a maximum observed issuance latency of 734 ms. All twelve
reload calls observed eight in-flight requests at their start; 34–43 issuance
attempts started and 27–40 successful issuances completed during each reload
command, with 3–8 requests from that phase still in flight at return.
Descriptor samples after reloads 3/6/9/12 were 35/36/36/37, with 35 at the
end; RSS samples were 88,420/91,624/93,260/92,812 KiB (79,520 KiB before load
and 92,820 KiB at the end). These are observations from one Linux test runner,
not capacity, latency, memory, or shutdown SLAs.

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
