# Use database-backed opaque registry access tokens

Accepted 2026-12-05. Use random 256-bit registry access tokens, storing verifiers and scope ceilings in SQLite and validating them through a custom Distribution authorization controller, rather than Distribution's built-in JWT verifier. Live account/PAT restrictions and prompt revocation already require server-side authority checks, while opaque bearers avoid PQ-signature header-size and verifier-support concerns without claiming end-to-end post-quantum security.

This deliberately trades self-contained verification for database availability and per-request lookup cost: new authorization fails closed on database failure, and positive authorization decisions are not initially cached. Issued scope never expands, and PAT pause permanently invalidates its existing derived tokens even after resume. Application protocol and Caddy lifecycle coverage remain required; optional Docker or containerd checks supplement that coverage where available, as defined in [testing](../testing.md). Validation failures are not an automatic reason to fall back to JWT.

See the [architecture](../architecture.md) and dated [token research](../research/registry-token-pqc.md).
