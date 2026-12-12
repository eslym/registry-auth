# Deployment, backup, and recovery

This is a single-process application: Laravel Go serves the browser UI, token
endpoint, and embedded Distribution registry through one Caddy application and
one public origin. Use one running application process per registry storage
namespace. Caddy reloads within that process share an owner; they do not
coordinate separate processes or hosts.

## Provision and start

Build and deploy the application binary and the production frontend assets from
the same release. Run commands from the application root so Laravel finds its
`.env`, `public`, and `storage` paths. Create the SQLite parent directory and
the filesystem content directory with access restricted to the service
account. Keep the SQLite database outside the registry content directory.

Configure secrets through the process manager's protected environment or a
root/service-account-readable `.env` file; do not check secrets into source
control. At minimum configure:

```dotenv
APP_ENV=production
APP_DEBUG=false
APP_KEY=<stable Laravel encryption key>
APP_URL=https://registry.example.com
DATABASE_URL=sqlite:/var/lib/registry-auth/app.sqlite
APP_PUBLIC_ORIGIN=https://registry.example.com
AUTH_OPAQUE_SERVER_SETUP=<stable OPAQUE server setup>
REGISTRY_HTTP_SECRET=<stable random secret, at least 32 bytes>
REGISTRY_STORAGE=filesystem
REGISTRY_STORAGE_PATH=/var/lib/registry-auth/content
REGISTRY_ACCESS_TOKEN_LIFETIME=5m
AUTH_PAT_LIFETIME=2160h
AUTH_ENROLLMENT_LIFETIME=24h
APP_WEB_SESSION_IDLE=12h
```

Generate the Laravel `APP_KEY` using the installed Laravel command before
deploying; preserve it across restarts and restores because Laravel uses it for
encryption. To initialize the OPAQUE setup, leave
`AUTH_OPAQUE_SERVER_SETUP` unset and run the command below once. Store its
output in the secret store before running the command again: changing or losing
this setup makes existing OPAQUE enrollments unusable. Generate a fresh random
`REGISTRY_HTTP_SECRET` once, store it securely, and keep it stable. It protects
Distribution's internal registry HTTP operations; do not rotate it as part of
routine restart or restore.

The public origin must be the exact externally visible HTTPS origin, without a
path suffix (for example `https://registry.example.com`). The application
validates it as HTTPS outside loopback development. Terminate/provision HTTPS
and configure the reverse proxy to preserve the intended host and external
scheme. Configure trusted proxy/header handling deliberately; do not assume an
arbitrary forwarded header is safe. Browser links, token challenges, and
registry upload/redirect URLs depend on the configured origin. The application
does not provision or verify deployment HTTPS: certificates, TLS termination,
and deployed transport verification are the operator's responsibility.

Configure Caddy with the Laravel application only; do not add a separate
registry listener or `/v2/` Caddy route:

```caddyfile
registry.example.com {
	laravel
}
```

The application routes `/v2/` to embedded Distribution outside browser
session/CSRF middleware; `/api/token` is the PAT-backed credential endpoint;
the browser UI has its own session routes. Do not expose a second
Distribution process. Caddy reloads that change registry storage configuration
while a registry owner is active are rejected; stop and restart the process to
change that configuration.

### Trusted proxies

When clients connect directly to Caddy, omit `trusted_proxies`. Behind a load
balancer, put this global block **before** the site block and replace the example
address with the actual proxy IPs or CIDRs, separated by spaces:

```caddyfile
{
	servers {
		trusted_proxies static 192.0.2.10
		trusted_proxies_strict
	}
}
```

Remove `APP_TRUSTED_PROXIES` after moving its networks to Caddy. The embedded
Laravel app uses [Caddy's client IP](https://caddyserver.com/docs/caddyfile/options#trusted-proxies),
including `client_ip_headers` overrides. Strict mode reads `X-Forwarded-For`
from right to left for proxies that append addresses.

Configure the trusted edge to **overwrite** `X-Forwarded-Proto` and
`X-Forwarded-Host` with the public scheme and host (including a nonstandard
port). Missing or multi-value headers fall back to the connection scheme or
request host. Untrusted peers and standalone `laravel serve` requests cannot
override these details with forwarding headers. Keep `APP_PUBLIC_ORIGIN` set.

### Build and start

From the application root, build the frontend assets and binary from the same
release:

```sh
bun install --frozen-lockfile
bun run build
go build -o registry-app .
./registry-app laravel key:generate --show
```

Securely add the generated key to `APP_KEY` before running the remaining
commands. Then:

```sh
./registry-app laravel opaque:key-generate
./registry-app laravel migrate --force
./registry-app laravel admin:bootstrap --email=admin@example.com
./registry-app run --config Caddyfile --adapter caddyfile
```
Save the one-time output of `opaque:key-generate` as
`AUTH_OPAQUE_SERVER_SETUP` before migration or server startup. Commands execute
against the environment and `.env` for that binary.
Migration creates application persistence; it does not import legacy data.
Bootstrap runs once against an empty installation and prints a one-time
enrollment URL. Deliver it privately to the administrator, who chooses their
credential in the browser. The invitation expires after 24 hours by default
and can only be used once. Do not retain or paste invitation URLs into logs or
tickets.

The example `APP_WEB_SESSION_IDLE=12h` is the web-session inactivity lifetime.
The default registry access-token lifetime is five minutes; clients renew by
authenticating with their PAT, not a refresh token. PAT expiry is mandatory,
defaults to 90 days, and cannot exceed one year (`AUTH_PAT_LIFETIME` sets the
default). Enrollment invitations default to 24 hours. These values are
independent: changing the session lifetime does not extend a PAT or an issued
registry access token.

## Storage and backups

Keep application state and registry content as distinct persistence sets:

* `DATABASE_URL` points to the local SQLite database. It contains account and
  OPAQUE records, web sessions, PATs and their restrictions/state/expiry,
  registry access-token verifiers, authorization policy, invitations, audit
  events, durable maintenance state, and a rebuildable browsing index.
* `REGISTRY_STORAGE_PATH` contains authoritative registry content when using
  filesystem storage. The browsing index is a projection, not a content
  backup.
* With `REGISTRY_STORAGE=s3`, configure `REGISTRY_S3_BUCKET` and
  `REGISTRY_S3_REGION`. `REGISTRY_S3_ENDPOINT` is optional and must be HTTPS;
  custom endpoints use path-style addressing. Set both
  `REGISTRY_S3_ACCESS_KEY` and `REGISTRY_S3_SECRET_KEY`, or omit both to use
  the AWS credential chain. The bucket must already exist. Redirected S3
  downloads require clients to reach the selected S3 endpoint. Driver
  registration/configuration is supported, but provider compatibility,
  transfers, and S3 garbage collection are Distribution/backend concerns and
  are not verified for every S3-compatible service.

Back up a mutually consistent set, not the SQLite file and content directory
at unrelated times. A conservative filesystem procedure is:

1. In the administrator UI, open **Maintenance** and select **Block writes**.
   Wait for the operation to complete; it drains admitted writers. Confirm
   status is blocked and ready. Reads can remain available while blocked.
2. Stop the application process cleanly (SIGTERM via the process manager) and
   wait for it to exit. This prevents new reads/writes and lets SQLite close.
3. Snapshot/copy the closed SQLite database and the entire filesystem content
   directory as one coordinated backup set. If they are on separate volumes,
   quiesce both and record the same backup identifier/time; prefer a
   storage-level coordinated snapshot. Include required ownership/permissions.
   Keep the deployment secrets and Caddy configuration in a separately
   protected backup alongside the backup-set metadata.
4. Restart the same release with the same registry configuration. Check
   `/up`, then authenticate and verify a known registry read before unblocking
   writes in **Maintenance**.

For S3, the database and object-store snapshot must likewise represent one
quiescent state. Use the provider's documented snapshot/versioning procedure
and do not claim a point-in-time consistent backup unless the provider and
operator have established that guarantee. Block writes and stop the application
before coordinating the database backup with the bucket snapshot.

To restore, stop all application processes first. Restore the database and
content from the same backup set to their configured locations, restore the
matching secrets/configuration, and start exactly one application process.
Check `/up`, inspect startup logs for successful registry ownership and
reconciliation, and verify a known repository/tag/digest before serving writes.
If the restored database says maintenance is blocked, leave it blocked until
content/storage integrity and absence of other writers are confirmed; then use
the explicit maintenance recovery procedure below. Never combine a newer
database with older or unrelated registry content and assume the index makes
that combination consistent.

## Recovery procedures

### Administrator lockout or lost account credential

From the deployed binary, against the production database and environment, run
the local break-glass command:

```sh
./registry-app laravel admin:recover --email=admin@example.com
```

It only targets an existing administrator and prints a private one-time
re-enrollment URL. This is a local operator action, not a public password-reset
route. The operation revokes all of that administrator's web sessions, pauses
all non-revoked PATs, invalidates their previously issued registry access
tokens, and replaces any outstanding enrollment invitation. Deliver the new
invitation privately. Re-enrollment establishes a fresh OPAQUE credential.
No PAT is automatically resumed.

After fresh browser authentication, the owner may explicitly resume selected
paused PATs. Resume preserves a PAT's secret but permits only fresh
registry-access-token issuance: tokens derived before the pause stay invalid.
If a PAT secret may have been exposed, do not resume it—revoke it and create a
replacement, then update the automation secret. Expired or revoked PATs cannot
be revived. Routine password changes are different from recovery: they require
the current credential and invalidate other web sessions without pausing PATs.

If the break-glass command fails, first verify that the process has the
intended `DATABASE_URL`, `APP_PUBLIC_ORIGIN`, OPAQUE setup, and correct binary.
Do not delete or replace the database to regain access; that would discard
security state and registry authorization data.

### Interrupted or failed maintenance

The maintenance UI at `/admin/maintenance` exposes the durable state. A
successful **Block writes** action drains already admitted writers before
returning. Run **Garbage collect** only while blocked and after confirming that
the deployment is the sole process using the storage namespace. Untagged
manifests are retained by default. When collection succeeds, verify status and
registry reads, then choose **Recover** to re-enable writes.

If the process is interrupted during block/GC, on restart assume writes remain
blocked. Check database and storage health, confirm no older process or
maintenance operation is still running, review logs and maintenance outcome,
and verify expected manifests/blobs from a known backup or client. Retry GC
only after those checks and while still blocked. Use **Recover** only after
you've established that storage is safe for mutation. Recovery simply clears
the write block; it does not repair missing/corrupt blobs or resume an
interrupted GC.

If an operation failed because the database could not persist the fail-closed
state, the live owner remains blocked, but a durable marker cannot be
guaranteed when every database write fails. Do not restart until database
availability is restored and the maintenance state is inspected. A restart
without a durable marker can reopen writes; treat this case as an incident,
stop traffic, restore database health, and verify/re-block before allowing
mutations.

### Failed start, reload, and shutdown

On failed startup, inspect the process manager's stderr/service log for
configuration, migration, storage-driver, SQLite-path, and Caddy provisioning
errors. Fix the cause without deleting application data. Configuration must
pass validation before the server can own registry resources. Check `/up` for
Laravel liveness; an unauthenticated `/v2/` request should receive a bearer
challenge. `/up` does not prove SQLite, filesystem, or S3 readiness. If
registry startup or database-backed authorization is unavailable, protected
registry operations fail closed.

Use the process manager to send SIGTERM for shutdown and wait for exit before
starting another process against that namespace. In-process Caddy reloads
share one owner; they do not authorize overlapping independent processes.
Application request admission and owned resources are coordinated on shutdown,
but Distribution does not expose a general background-goroutine join or
storage-driver close guarantee. Shutdown duration is therefore not uniformly
bounded across drivers and dependencies. If it hangs or is interrupted, do
not start a second owner; inspect process/backend state, stop the old process,
and restart under controlled maintenance.

Watch `/up`, process memory/open descriptors, application/Caddy startup and
shutdown messages, Distribution protocol errors, SQLite errors, and the
administrator maintenance status. Operational logs omit authorization
headers, PAT secrets, and issued registry bearers, but can include repository
paths and upload-state URLs; restrict log access and retention.

## Explicit exclusions

This deployment has no legacy PHP data/credential import, Redis requirement,
account-password registry authentication, refresh-token grant, JWT fallback,
shared-storage/multi-instance coordination, pull-through cache, or SSR. HTTPS
provisioning, certificate management, TLS termination, and deployed TLS
verification are operator responsibilities. S3 configuration support is not
a universal provider-compatibility claim.

## Verification evidence

The procedures and command names above were checked against this checkout's
registered commands, configuration, handlers, and the installed Laravel Go
v0.3.0 documentation (`docs/console.md`, `docs/configuration.md`). Runtime
process coverage is in:

* `tests/feature/registry_lifecycle_test.go`: `TestRegistryProcessReloadAndShutdown`,
  `TestPublicFailedMaintenanceRecoverySurvivesProcessRestart`,
  `TestCaddyReloadOverlapsGarbageCollectionDrainingAnAdmittedUpload`, and
  `TestRegistryStartupRejectsInvalidStorageSettings`.
* `tests/feature/account_recovery_test.go`: administrator recovery revokes
  sessions, pauses PATs, replaces invitations, and enforces fresh re-enrollment.
* `tests/feature/maintenance_test.go`: durable blocking, collection, and
  explicit recovery behavior.

These tests use isolated temporary application databases/content directories;
they do not test a production proxy or deploy/verify HTTPS. S3 backend behavior
is delegated to Distribution and is not part of this application's verification.
See [embedded registry lifecycle and reloads](registry-lifecycle.md) for
resource-ownership evidence and shutdown limitations.

On 2026-12-10, `bun install --frozen-lockfile`, `bun run build`, and
`go build -o /tmp/opencode/registry-app-ticket21 .` completed successfully.
The commands shown for key generation, migration, and bootstrap were then run
against an isolated temporary SQLite database and filesystem content directory;
the generated keys and enrollment URL stayed in private temporary files. The
following existing lifecycle, lockout, and maintenance cases passed with the
installed headless Chromium:

```sh
PLAYWRIGHT_EXECUTABLE_PATH=/opt/chromium/chromium_headless_shell-1255/chrome-headless-shell-linux64/chrome-headless-shell \
  go test ./tests/feature \
  -run 'TestRegistryProcessReloadAndShutdown|TestPublicFailedMaintenanceRecoverySurvivesProcessRestart|TestLocalAdministratorRecoveryCommandInvalidatesCredentials|TestAdministratorRecoveryInvitationEndsExistingAuthority|TestAdministratorsCanCollectGarbageWithoutReopeningWrites' \
  -count=1
```

This verifies the application process scenarios only. It does not provision or
verify production HTTPS, test an external reverse proxy, or exercise S3
transfers/GC.
