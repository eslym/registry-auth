# Keep registry storage authoritative and coordinate destructive maintenance

Accepted design, recorded 2026-12-10. Distribution storage is authoritative
for registry content. SQLite browsing records are a rebuildable projection,
updated through in-process integration and repaired by automatic
reconciliation. Storage commits and SQL updates are not one transaction, so
SQL absence is not evidence that content is safe to delete. UI mutations use
authorized registry operations, not arbitrary storage deletion or index-row
removal.

Use Distribution's supported built-in garbage collector with the same backend
configuration used for serving. Before collection, durably block new mutations,
atomically account for admitted writers, drain them, and serialize maintenance
jobs across Caddy generations. Registry and UI mutations use the same barrier;
uncoordinated background mutators such as upload purging are disabled.

Retain untagged manifests by default and keep writes blocked after collection
until explicit authorized recovery. Failed or interrupted maintenance also
requires recovery; it must not automatically reopen writes. If every database
write fails, an in-memory block cannot guarantee a durable marker after restart.
This limitation requires operator intervention, not a stronger durability claim.

This favors conservative built-in collection over a custom incremental
collector. The browsing projection is not a GC reachability authority and does
not accelerate built-in GC. See [recovery procedures](../operations/deployment-and-recovery.md#interrupted-or-failed-maintenance)
and [testing scope](../testing.md) for the application/upstream boundary.
