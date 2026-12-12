# Registry application

Caddy serves Laravel Go and embedded Distribution on one HTTPS origin. Registry
routing stays inside Laravel; do not add a separate registry Caddy route:

```caddyfile
registry.example.com {
	laravel
}
```

## Project documentation

This Git repository is the application root; development does not require the
former PHP project or parent workspace. Start with [architecture](docs/architecture.md)
for accepted decisions, [the glossary](GLOSSARY.md) for domain vocabulary, and
[testing](docs/testing.md) for checkout prerequisites and verification scope.
Agent guidance lives in [AGENTS.md](AGENTS.md).

## Compatibility with the PHP application

This Go rewrite is a new implementation, not a drop-in upgrade or a
backward-compatible replacement for the PHP application on `main`. The PHP
source was used as a product reference; matching its features does not imply
that its stored data, credentials, configuration, or integrations can be reused.

- **No in-place data upgrade:** the Go app uses a fresh SQLite schema and
  separate Distribution content storage. There is no importer for the PHP
  database, users, groups, policies, audit history, or registry state. Back up
  and plan any data conversion separately before switching deployments.
- **Credentials do not carry over:** PHP password hashes, PAT identifiers and
  secrets, sessions, and token state are not imported or accepted. Browser users
  must enroll again with Go's OPAQUE flow; the Go server setup value is also
  serialized differently from Serenity's PHP setup value. Existing PHP
  enrollment/setup material cannot be reused.
- **Token flows differ:** registry token issuance requires a PAT, not an account
  password; registry access tokens are short-lived opaque bearers, and refresh
  tokens are not issued or accepted.
- **Deployment and integration differ:** this app embeds Distribution in the
  Laravel Go/Caddy process and uses the Go configuration documented below.
  PHP-specific environment variables, services, database configuration, routes,
  and custom Inertia adapter integrations are not a compatibility interface.
  Server-side rendering is out of scope.
- **The interface is not a visual clone:** product areas are ported, but pages
  and navigation differ from PHP; pixel-level or behavioral parity is not
  promised.

See [deployment exclusions](docs/operations/deployment-and-recovery.md#explicit-exclusions)
and the [port acceptance report](docs/verification/ticket-22-final-acceptance.md)
for detailed boundaries and dated evidence.

## Configuration and startup

- `DATABASE_URL=sqlite:/var/lib/registry-auth/app.sqlite`
- `APP_PUBLIC_ORIGIN=https://registry.example.com` (HTTPS origin only)
- `APP_TRUSTED_PROXIES=10.0.0.0/8,192.0.2.10`: comma-separated proxy IPs or
  CIDRs whose `X-Forwarded-*` headers Laravel may use for the external request
  scheme and client address. Leave empty when requests connect directly; trust
  only the proxy networks that actually reach the application. `*` is available
  for changing proxy addresses but trusts every connecting peer to describe its
  original request.
- `AUTH_ENROLLMENT_LIFETIME=24h`: one-time enrollment invitation lifetime.
- `AUTH_OPAQUE_SERVER_SETUP`: stable OPAQUE server key material; generate once with
  `./registry-app laravel opaque:key-generate` while it is unset. Store it as a secret,
  back it up with the database, and never rotate it casually: changing or losing
  it invalidates existing browser enrollments.
- `REGISTRY_HTTP_SECRET`: stable secret of at least 32 bytes
- `REGISTRY_ACCESS_TOKEN_LIFETIME=5m`: lifetime of issued opaque registry
  access tokens. Tokens are bounded by the parent PAT's expiry and must be
  renewed with the PAT; no refresh credential is issued or accepted.
- `REGISTRY_STORAGE=filesystem` (default) or `s3`
- Filesystem: `REGISTRY_STORAGE_PATH=/var/lib/registry-auth/content`
- S3: `REGISTRY_S3_BUCKET` and `REGISTRY_S3_REGION`; optionally paired
  `REGISTRY_S3_ACCESS_KEY` / `REGISTRY_S3_SECRET_KEY`. Omit both to use
  the upstream AWS credential chain.
- S3-compatible service: optional `REGISTRY_S3_ENDPOINT=https://…`;
  custom endpoints use path-style addressing. TLS verification remains enabled,
  signature v4 is enabled, and the bucket must already exist. Downloads may
  redirect to upstream presigned S3 URLs, so clients need access to that endpoint.

Both Distribution drivers are explicitly registered. Configuration is validated
during Caddy provisioning or `laravel serve`; driver-construction failures become startup errors.
SQLite must be a local file outside the registry content directory.
Relative SQLite and registry storage paths resolve against Laravel's application
base path (the project root during development). Set `APP_BASE_PATH` explicitly
when launching a deployed binary from another directory.

`go build .` produces `registry-auth`. The deployment examples use `-o registry-app`
to name the executable explicitly. Create the persistence parent directory,
configure Laravel's `APP_KEY`, then run:

```sh
go build -o registry-app .
./registry-app laravel migrate --force
./registry-app run --config Caddyfile --adapter caddyfile
```

For local development, use these settings in `.env`:

```dotenv
APP_PUBLIC_ORIGIN=http://localhost:8000
DATABASE_URL=sqlite:./storage/app/database.sqlite
REGISTRY_STORAGE_PATH=storage/app/registry
```

After configuring keys and running
migrations, use `bun run dev` or `go run . laravel serve` for HTTP alone.
An unauthenticated `GET /v2/` should return `401` with a local Bearer challenge.

Before serving traffic or bootstrapping the first administrator, generate and
persist `AUTH_OPAQUE_SERVER_SETUP` in the deployment environment or `.env`:

```sh
./registry-app laravel opaque:key-generate
```

The command prints the one-time key for the operator to store securely. It
refuses to run if a key is already configured. Keep the same value across
restarts and deployments; it is required to verify all existing browser
enrollments. Bootstrap remains a separate one-time operation:

```sh
./registry-app laravel admin:bootstrap --email=admin@example.com
```

The Go `opaqueauth.Server` follows Serenity's server operations documented in
[Add to Existing Project](https://opaque-auth.com/docs/get-started/add-to-existing-project):
`CreateSetup`, `GetPublicKey`, `CreateRegistrationResponse`, `StartLogin`, and
`FinishLogin` map to `server.createSetup`, `getPublicKey`,
`createRegistrationResponse`, `startLogin`, and `finishLogin`. `StartLogin`
returns response plus serialized server login state, which the application
protects and stores until `FinishLogin`. The setup value is serialized by Go's
`bytemare/opaque` backend; it is not byte-compatible with Serenity's documented
171-character setup string. A setup generated by the pinned Serenity 1.1.0
implementation was confirmed not to decode as Go key material. The protocol
messages are cross-language interoperable and exercised by the browser
enrollment/login test. Password-reset/recovery operations in Serenity's
examples are not part of this port.

Forward migrations register both credential tables in `migrations.All`.
Startup requires their presence and never creates them from an HTTP handler.
Console commands do not acquire registry resources, so initial migrations and
key setup work before registry configuration is complete.

## Routing and lifecycle

See [deployment, backup, and recovery](docs/operations/deployment-and-recovery.md)
for fresh setup, consistent backup/restore, lockout recovery, maintenance
recovery, and operational limits.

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
mutations during maintenance.

If a maintenance transition fails, registry writes remain blocked and an
administrator must explicitly recover after checking storage safety. The
database records this block when its fallback write succeeds; if the database
is unavailable for every write attempt, no durable block marker can be
guaranteed. In that case the running owner remains blocked, but an unrecorded
block cannot be recovered automatically after a process restart.

The [local Caddy adapter](caddy/README.md) extends Caddy Laravel v0.1.1 with an
application-resource lifecycle hook and idempotent cleanup. Its options factory, directive and request
composition are retained. Laravel closes its own pools on cleanup.
Distribution v3.1.2's supported `Shutdown()` cancels its context but exposes no
general storage-driver close API or goroutine join. Those upstream limits remain.

`/up` is Laravel liveness, not an S3/storage readiness guarantee. `/v2/` should
return a bearer challenge to an unauthenticated probe. Registry owner
start/stop and Laravel closure are logged; Distribution supplies protocol/error
logs. Authorization headers, PAT secrets and issued bearers are not logged.
Protect operational logs, which include repository paths and upload-state URLs.

## Verification

Follow [testing](docs/testing.md) for asset/browser prerequisites, verification
commands, approved boundaries, and required versus optional evidence.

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

HTTPS upload and blob `Location` URLs use the configured public origin. The
application also has an explicit trusted-proxy setting; feature coverage sends
forwarded HTTPS/client-IP headers from a trusted test peer and confirms those
headers are ignored from an untrusted peer. This verifies Laravel's app-side
forwarded-header contract, not proxy provisioning or deployed TLS. Browser
redirect journeys are exercised in the browser suite; storage-provider redirect
following (including S3 presigned downloads) is not.

S3 driver selection and configuration validation are exercised at application
startup. Object transfers, provider compatibility, redirects, and S3 GC backend
behavior belong to Distribution and are not application acceptance gates.

Account/PAT management, authorization policies, browsing/reconciliation, content
management, and maintenance are implemented. The dated
[final acceptance report](docs/verification/ticket-22-final-acceptance.md)
records the completed port's evidence and explicit exclusions; rerun relevant
checks for subsequent changes rather than treating that report as current results.

Dependency contracts consulted at the pinned versions: Laravel Go's bundled
`docs/{services,database,migrations,time,testing}.md`, Caddy Laravel v0.1.1
provision/cleanup source, and Distribution v3.1.2
`registry/handlers/app.go` plus `docs/content/storage-drivers/s3.md`.
