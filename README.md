# Registry application

Caddy serves Laravel Go and embedded Distribution on one HTTPS origin. Registry
routing stays inside Laravel; do not add a separate registry Caddy route:

```caddyfile
registry.example.com {
	laravel
}
```

## Configuration and startup

- `DATABASE_URL=sqlite:/var/lib/registry-auth/app.sqlite`
- `APP_PUBLIC_ORIGIN=https://registry.example.com` (HTTPS origin only)
- `APP_REGISTRY_HTTP_SECRET`: stable secret of at least 32 bytes
- `APP_REGISTRY_STORAGE=filesystem` (default) or `s3`
- Filesystem: `APP_REGISTRY_STORAGE_PATH=/var/lib/registry-auth/content`
- S3: `APP_REGISTRY_S3_BUCKET` and `APP_REGISTRY_S3_REGION`; optionally paired
  `APP_REGISTRY_S3_ACCESS_KEY` / `APP_REGISTRY_S3_SECRET_KEY`. Omit both to use
  the upstream AWS credential chain.
- S3-compatible service: optional `APP_REGISTRY_S3_ENDPOINT=https://…`;
  custom endpoints use path-style addressing. TLS verification remains enabled,
  signature v4 is enabled, and the bucket must already exist. Downloads may
  redirect to upstream presigned S3 URLs, so clients need access to that endpoint.

Both Distribution drivers are explicitly registered. Configuration is validated
during Caddy provisioning; driver-construction failures become startup errors.
SQLite must be an absolute local path outside the registry content directory.
Create the persistence parent directory, configure Laravel's `APP_KEY`, then run:

```sh
go build -o registry-app .
./registry-app laravel migrate --force
./registry-app run --config Caddyfile --adapter caddyfile
```

Forward migrations register both credential tables in `migrations.All`.
Startup requires their presence and never creates them from an HTTP handler.
Console commands do not acquire registry resources, so initial migrations and
key setup work before registry configuration is complete.

## Routing and lifecycle

`/v2/` is a Laravel bare route; `/api/token` is registered in `routes/api.go`
with its own token controller. Both are outside browser sessions and CSRF.
Laravel trims trailing slashes; the registry adapter restores the
protocol-required slash for `/v2/` and upload initiation. Bodies stream directly
to Distribution, preserving chunked PATCH uploads and resume state.

Caddy generations hold reference-counted leases on one registry owner.
Overlapping generations with identical configuration share the same handler,
storage namespace, and authorization SQL pool. Changing registry configuration
while an owner is active is rejected: restart to change it. Last-generation
cleanup drains admitted registry requests, invokes Distribution `App.Shutdown`,
closes the shared authorization/issuance SQL pool, and closes Laravel.
Upload purging is deliberately disabled, avoiding uncoordinated background
mutations until maintenance is implemented.

The dedicated Caddy Laravel v0.1.1 module is locally patched **only** to expose an
application-resource lifecycle hook and idempotent cleanup; see
`third_party/caddy-laravel/README.md`. Its options factory, directive and request
composition are retained. Laravel v0.2.0 closes its own pools on cleanup.
Distribution v3.1.2's supported `Shutdown()` cancels its context but exposes no
general storage-driver close API or goroutine join. Those upstream limits remain.

`/up` is Laravel liveness, not an S3/storage readiness guarantee. `/v2/` should
return a bearer challenge to an unauthenticated probe. Registry owner
start/stop and Laravel closure are logged; Distribution supplies protocol/error
logs. Authorization headers, PAT secrets and issued bearers are not logged.
Protect operational logs, which include repository paths and upload-state URLs.

## Verification

```sh
bun install --frozen-lockfile
bun run build
bun run types:check
bun run check
go test ./...
go test -race ./tests/feature -run 'TestRegistry|TestEmbeddedRegistry' -count=1
```

Tests use real SQLite, filesystem storage and public HTTPS:

- Chunked streaming/resume and byte-exact multi-megabyte blob roundtrip, with
  forced Caddy reload while a transfer is still open.
- Real Docker 29.10.1 login, fixture-image push, local removal, pull, and layer
  content verification (passed in this environment). No external image is needed.
  The Docker scenario reports a skip when its CLI/daemon is unavailable.
- Process build/migrate/start, repeated forced reloads with exactly one owner,
  health/challenge responses, SIGTERM cleanup/restart, failed-provision cleanup,
  unsafe filesystem/S3 setting rejection, and configured S3 driver construction.
- Opaque bearer scope/service/malformed/expiry/parent-authority and database
  failure behavior. Deterministic expiry uses Laravel's controllable clock through
  HTTPS, not sleeps. Credential fixtures exist only in tests.
- Svelte welcome rendering against the actual production Vite manifest.

The local TLS tests explicitly trust their test certificate or disable client
verification; this is not a production TLS recommendation. Direct containerd
validation remains blocked by the known socket permission denial; no bypass was
attempted. Docker's daemon uses containerd internally, but that is not a claim of
independent containerd-client validation.

HTTPS upload and blob `Location` URLs are proven for the configured public
origin. Deployment behind another reverse proxy, forwarded-header handling,
and actual redirect-following scenarios (including S3 presigned downloads) have
not been demonstrated by these tests.

S3 selection and validation are exercised at application startup, but no external
S3-compatible test environment was available: object transfers, provider
compatibility and S3 maintenance remain gates. This is an early integration
proof, not completed user/PAT management, policy, indexing, or maintenance.

Dependency contracts consulted at the pinned versions: Laravel Go's bundled
`docs/{services,database,migrations,time,testing}.md`, Caddy Laravel v0.1.1
provision/cleanup source, and Distribution v3.1.2
`registry/handlers/app.go` plus `docs/content/storage-drivers/s3.md`.
