# Registry application

The application is served by Caddy through the Laravel Go Caddy module. Keep
the Caddyfile focused on Laravel; registry routing is mounted by
`bootstrap.Options()` as a Laravel bare route:

```caddyfile
registry.example.com {
	laravel
}
```

Set the following application environment variables before starting Caddy:

- `DATABASE_URL=sqlite:/var/lib/registry-auth/app.sqlite`
- `APP_REGISTRY_STORAGE_PATH=/var/lib/registry-auth/registry`
- `APP_REGISTRY_HTTP_SECRET` to a stable secret of at least 32 bytes
- `APP_PUBLIC_ORIGIN=https://registry.example.com`

The SQLite file and registry content directory are separate persistence
boundaries. The storage directory must be on persistent local storage. The
filesystem and S3 Distribution drivers are linked into the binary; current
application configuration selects filesystem storage.

The `/v2` Laravel bare route normalizes the protocol's `/v2/` probe before
dispatching it to Distribution. Other registry paths are dispatched through
the same handler. Bare routes do not use Laravel's browser session or CSRF
middleware.

The running-application test uses Caddy's local TLS issuer and an HTTPS client
with certificate verification disabled because the test environment cannot
install Caddy's local CA into a system trust store. It validates the registry
API probe and route/middleware separation, not Docker/containerd authentication
or chunked upload interoperability.

Distribution v3.1.2's exported handler has `Shutdown() error`, but it does not
provide a wait/join for its upload-purge goroutine or a general storage-driver
close API. The dedicated Laravel Caddy module closes Laravel on Caddy cleanup,
but exposes no callback for closing this app-owned handler. The registry is
therefore kept as one process-wide owner across Caddy generations, and
`main` calls its shutdown API when Caddy exits. The registry's purge goroutine
observes cancellation asynchronously; the upstream API offers no join/wait
operation.
