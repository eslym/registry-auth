# Registry bearer-token size and PQ signatures

Historical research supporting [ADR 0001](../adr/0001-database-backed-registry-access-tokens.md). The decision has been accepted; the recommendations and validation gates below describe the research snapshot, not current delivery requirements. See [architecture](../architecture.md) and [testing](../testing.md) for the current contracts.

**Research snapshot:** 2026-12-05  
**Scope:** Estimate whether PQ-signed JWTs are practical in `Authorization: Bearer` for the proposed single-instance Caddy/Go embedded Distribution registry. No implementation or decision is made here.

## Summary

“A JWT with a PQC algorithm will not fit into an authorization header” is **not universally true**. ML-DSA JWS signatures alone encode to about 3.2–6.2 KiB; the JWT header, encoded claims, bearer prefix, and other HTTP headers add more. Thus small ML-DSA tokens are below Caddy’s current 16 KiB default and many proxy total-header limits, but can exceed defaults that limit one header field to about 8 KiB once claims/header overhead are included. Larger claims, certificates/JWKs in the JOSE header, or another proxy can change the outcome. SLH-DSA signatures alone encode to about 10.5–66.5 KiB: the smallest could pass some configurable limits, but common defaults reject it, while larger parameter sets are unsuitable for conservative header budgets.

For the described PAT-to-registry flow, an opaque random bearer token looked up in SQL is a simpler size fit and avoids requiring JWTs or PQ signatures on every registry request. This is a recommendation for evaluation, not a final architecture decision. It does not imply OPAQUE password authentication is post-quantum.

## JWT size estimates

JWS Compact Serialization is three base64url segments separated by two periods. Base64url has no padding; for `n` signature bytes its encoded segment is `ceil(4n/3)` characters. Therefore a signature is only one part of the header value. JWT registry claims can include issuer, subject, audience, expiration, not-before, issued-at, token ID, and an `access` array. (RFC 7515 §§2, 5, 7.1; Distribution source below.)

| Standardized signature | Raw signature bytes | Base64url signature chars | Approximate complete bearer header value |
|---|---:|---:|---:|
| ML-DSA-44 | 2,420 | 3,227 | 3.4–5.2 KiB |
| ML-DSA-65 | 3,309 | 4,412 | 4.6–6.4 KiB |
| ML-DSA-87 | 4,627 | 6,170 | 6.4–8.2 KiB |
| SLH-DSA smallest (128s) | 7,856 | 10,475 | 10.7–12.5 KiB |
| SLH-DSA largest (256f) | 49,856 | 66,475 | 66.7–68.5 KiB |

**Estimate method / uncertainty:** Total ranges add roughly 0.2–2 KiB for base64url-encoded protected header and payload, separators, and the literal `Bearer ` prefix. This is illustrative, not a measured token: compact header and short claims sit near the low end; longer repository names, many access entries, long issuer/audience/key identifiers, or `x5c` certificate chains can exceed it. Since base64url-encoded claims expand JSON bytes by about one third, estimate from actual serialized production claims before setting limits. Header field bytes also include `Authorization:` and framing in some implementations’ accounting.

NIST FIPS 204 Table 2 specifies the ML-DSA sizes; RFC 9964 §5 repeats them and standardizes JOSE identifiers `ML-DSA-44`, `ML-DSA-65`, and `ML-DSA-87` (published 2026-05-19, Proposed Standard; implementation requirement Optional). For SLH-DSA, FIPS 205 Table 2 gives 7,856–49,856-byte signature sizes. As of this snapshot, JOSE/COSE encoding is an active Internet-Draft (`draft-ietf-cose-sphincs-plus-11`, Nov 19 2026), not a published RFC. Its current status should be rechecked at implementation time.

Sources: [NIST FIPS 204](https://doi.org/10.6028/NIST.FIPS.204), [RFC 9964](https://www.rfc-editor.org/rfc/rfc9964), [NIST FIPS 205](https://doi.org/10.6028/NIST.FIPS.205), [SLH-DSA JOSE/COSE draft status](https://datatracker.ietf.org/doc/draft-ietf-cose-sphincs-plus/), [RFC 7515](https://www.rfc-editor.org/rfc/rfc7515).

## Limits are not universal

Limits differ by component and can be configured. A proxy’s limit applies before Distribution sees the request; the tightest hop is the effective ceiling. “Total request headers” and “one field” are distinct controls.

| Component/source | Documented default | Scope / significance |
|---|---:|---|
| Caddy v2.11.6+ | 16 KiB | Caddy changed from Go’s 1 MiB default; server option `max_header_size` configures it. This is a request-header parsing limit, not a per-Authorization-only quota. |
| Go `net/http` | 1 MiB | `http.Server.MaxHeaderBytes` default; counts request header keys/values and request line. Caddy overrides this default in recent releases. |
| NGINX | `large_client_header_buffers 4 8k` | A single request header field must fit in one 8 KiB buffer; number of buffers is not an 8×8 KiB allowance for one field. Total header buffering has separate behavior. |
| Apache httpd 2.4 | 8,190 bytes | `LimitRequestFieldSize` is per field; `LimitRequestFields` separately defaults to 100 fields. |
| Envoy | 60 KiB | `max_request_headers_kb` limits total request headers; some codecs impose separate per-field ceilings. |

These examples show why an ML-DSA-87 token near 6–8 KiB is below a 16 KiB Caddy limit yet close to an 8 KiB per-field limit; SLH-DSA’s smallest signature already exceeds the latter, and its larger signatures exceed a 60 KiB total limit. They do **not** establish client-side limits for every Docker/OCI client, load balancer, CDN, or deployment. No universal Authorization-header maximum was found. For this topology, check the exact pinned Caddy/Go versions, their configuration, registry build, Docker/Podman/containerd versions, and any intermediary. Raising limits has memory/DoS implications and does not solve downstream or client limits.

Sources: [Caddy options: `max_header_size`](https://caddyserver.com/docs/caddyfile/options#max_header_size), [Caddy v2.11.6 release notes](https://github.com/caddyserver/caddy/releases/tag/v2.11.6), [Go `net/http` server source](https://github.com/golang/go/blob/master/src/net/http/server.go), [NGINX core module](https://nginx.org/en/docs/http/ngx_http_core_module.html#large_client_header_buffers), [Apache core directives](https://httpd.apache.org/docs/2.4/mod/core.html#limitrequestfieldsize), [Envoy HTTP connection manager](https://www.envoyproxy.io/docs/envoy/latest/api-v3/extensions/filters/network/http_connection_manager/v3/http_connection_manager.proto).

## Distribution v3.1.2 behavior and custom authorization

The pinned v3.1.2 built-in token verifier maps exactly these signing algorithms: `EdDSA`, `HS256/384/512`, `RS256/384/512`, `ES256/384/512`, and `PS256/384/512`. Its default list contains those same algorithms. It does **not** map the RFC 9964 `ML-DSA-*` identifiers or SLH-DSA names, and the pinned go-jose dependency is part of the verification compatibility question. Merely standardizing a JOSE identifier does not make this pinned verifier support it.

Distribution v3.1.2 exposes `registry/auth.AccessController`: a registered provider is constructed by name, then its `Authorized(*http.Request, ...auth.Access)` method can grant or deny access. Distribution’s app stores and calls that controller. A custom controller can therefore authenticate a presented opaque bearer against SQL and authorize the requested resource/actions, without making Distribution’s built-in JWT token verifier mandatory. It must preserve expected registry challenge/authorization behavior and implement anonymous policy deliberately. For anonymous pulls, the controller can grant permitted pull actions without a credential while continuing to check protected operations; exact action semantics require tests against the pinned handler.

Sources: [v3.1.2 token verifier source](https://github.com/distribution/distribution/blob/v3.1.2/registry/auth/token/token.go), [v3.1.2 auth API](https://pkg.go.dev/github.com/distribution/distribution/v3/registry/auth@v3.1.2), [v3.1.2 registry handler](https://github.com/distribution/distribution/blob/v3.1.2/registry/handlers/app.go).

## Opaque-token comparison and signature/MAC distinction

A uniformly random 256-bit opaque token encoded as unpadded base64url is 43 characters; `Bearer ` makes 50 characters (excluding field name/framing). Hex encoding would be 64 token characters. A database lookup enables revocation and server-side scope/expiry decisions, at the cost of a lookup and database availability/latency on requests. Store a verifier/hash rather than reusable plaintext token material where operationally practical; use a keyed hash or well-considered lookup design so a database dump alone does not trivially disclose usable bearer credentials. Entropy, expiry, PAT-only issuance, no refresh token, and rate limits remain security decisions outside this size comparison.

JWS supports both digital signatures and MACs. With a digital signature, an issuer’s private key signs and a verifier uses a public key; with a MAC (for example HS256), issuer and verifier share the same secret, so every verifier able to validate can also mint tokens. Neither is inherently required for registry authorization: an opaque bearer is itself a credential, and SQL can supply its identity, expiry, and permissions. PQ signature agility is relevant only if the design chooses signed self-contained tokens and needs that cryptographic property. A MAC JWT is not a PQ digital signature; using an HMAC does not make a JWT “PQC”.

Sources: [RFC 7515](https://www.rfc-editor.org/rfc/rfc7515) (JWS is signed or MACed), [RFC 6750](https://www.rfc-editor.org/rfc/rfc6750) (bearer credential semantics and Authorization header), [RFC 7518](https://www.rfc-editor.org/rfc/rfc7518) (HS256 definition).

## OPAQUE / serenity-kit note

OPAQUE is a password-authenticated key-exchange protocol, not a property that automatically makes all components post-quantum. RFC 9807’s recommended configurations include Ristretto255/SHA-512 and P-256/SHA-256 with 3DH; serenity-kit documents those same default/optional curve families. These are conventional elliptic-curve suites, not ML-DSA/SLH-DSA. Treat OPAQUE selection and registry bearer-token format as separate decisions. Do not describe the serenity-kit default suite as PQ-secure without a specifically selected, analyzed PQ-capable suite and a vetted implementation.

Sources: [RFC 9807 §7](https://www.rfc-editor.org/rfc/rfc9807#section-7), [serenity-kit/opaque README](https://github.com/serenity-kit/opaque#p256-support), [serenity-kit cipher-suite source](https://github.com/serenity-kit/opaque/blob/main/src/lib.rs).

## Recommendation and validation gates

For the stated context—custom SQL-backed registry bearer, PAT-only token endpoint, no refresh tokens, anonymous policy pulls, single Caddy/Go embedded Distribution instance—**prefer evaluating an opaque 256-bit registry access token first**. It is tiny, supports immediate revocation/central policy, and avoids dependence on built-in Distribution JWT algorithms. Keep PAT distinct from the short-lived registry access token. This does not settle whether that architecture or a JWT is ultimately preferable.

Before committing:

1. Confirm the actual Distribution v3.1.2 module/dependency graph and how the custom `AccessController` is registered in the embedded binary; exercise challenge, bearer parsing, repository scopes, anonymous pulls, and denial paths.
2. Record exact Caddy and Go versions and effective `max_header_size`; test actual worst-case JWTs and opaque tokens through the client-to-Caddy-to-embedded-server path, including every production client and protocol (HTTP/1.1, HTTP/2, HTTP/3 if enabled).
3. If signed JWT remains under consideration, calculate sizes from the exact canonical claims, protected headers, key identifiers/certificate material, and actual signer output. Test the maximum realistic repository/access list, not a minimal synthetic token.
4. Treat RFC/draft status as time-sensitive. At this snapshot ML-DSA JOSE is RFC 9964; SLH-DSA JOSE is still a draft. Verify library verification support, key format, algorithm allow-list, interoperability, and production-grade PQ implementation before promising either.
5. If increasing header limits, align all layers and clients, add explicit request-size/resource protections, and assess memory pressure under concurrent worst-case requests.

**Unknowns:** No universal client or gateway header limit; no measurement of the project’s actual claim sizes or Caddy configuration; no proof here that any particular JOSE library used in a future build supports these algorithms; and no threat-model decision about whether token signatures need post-quantum security.
