# Use OPAQUE with Laravel-managed browser authentication

Accepted design, recorded 2026-12-10. Use the Serenity OPAQUE client with an
interoperable Go backend for browser enrollment, login, fresh-credential
verification, and password changes. OPAQUE verifies credentials before Laravel
login; Laravel owns session persistence, logout, and inactivity expiry.
Remember-me is disabled. A parallel session store or custom absolute-expiry
layer would duplicate framework state and lifecycle behavior.

Keep stable OPAQUE server setup in protected deployment configuration rather
than a database singleton. It is part of the installation's cryptographic
identity: losing or changing it invalidates existing enrollments. Protocol
interoperability does not imply that Go and Serenity setup serialization is
interchangeable, nor that the selected stack provides end-to-end post-quantum
security.

Administrators provision one-time enrollment and recovery invitations; local
commands handle initial bootstrap and administrator lockout. There is no
public registration, password-login fallback, or public email-reset flow.
Recovery revokes web sessions and pauses PATs; owners explicitly resume them
after fresh OPAQUE authentication. Routine password changes instead revoke
other web sessions while preserving PAT access. Registry credentials remain
separate under [ADR 0001](0001-database-backed-registry-access-tokens.md).

See [deployment and recovery](../operations/deployment-and-recovery.md) for
secret handling and operational procedures.
